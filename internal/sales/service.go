// Package sales — ثبت فروش، پیش‌نویس سند، برگشت از فروش و اثرات اتمیک آن
//
// چرخه عمر سند (MODULE_CONTRACTS §8): draft → posted → reversed.
// پیش‌نویس هیچ اثر انبار، بهای تمام‌شده یا حسابداری ندارد؛ تمام اثرات
// در لحظه قطعی‌سازی و در یک تراکنش اتمیک اعمال می‌شوند.
package sales

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/audit"
	"github.com/d3l4var/baaravar/internal/cash"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/idempotency"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/tax"
)

// Item قلم فاکتور فروش
type Item struct {
	ProductID string
	// ProductUnitID واحد انتخابی سطر؛ خالی = واحد پایه
	ProductUnitID string
	Quantity      int64 // مقدار در واحد انتخابی
	UnitPrice     int64 // قیمت یک واحد انتخابی (ریال)
	LineDiscount  int64 // تخفیف سطر (ریال)
	// Tax مالیات سطر (ریال). صفر = محاسبه خودکار از نرخ تنظیمات.
	Tax int64
}

// SaleRequest درخواست ثبت یا پیش‌نویس فروش
type SaleRequest struct {
	CustomerID     string // برای فروش نسیه الزامی است
	FinancialDate  string // ISO-8601 میلادی
	Items          []Item
	PaidTotal      int64  // مبلغ دریافتی هم‌زمان با فروش
	CashAccountID  string // حساب نقد/کارت‌خوان/بانک دریافت وجه
	Notes          string
	IdempotencyKey string // اختیاری؛ پیش‌فرض از شناسه سند ساخته می‌شود
	// InvoiceDiscountTotal تخفیف کل فاکتور (ریال) که به نسبت خالص اقلام
	// پس از تخفیف سطری توزیع می‌شود و پیش از مالیات اعمال می‌گردد.
	InvoiceDiscountTotal int64
}

// Result نتیجه ثبت فروش
type Result struct {
	SaleID      string `json:"saleId"`
	DocumentNo  string `json:"documentNo"`
	EventID     string `json:"eventId"`
	Subtotal    int64  `json:"subtotal"`
	Discount    int64  `json:"discount"`
	Total       int64  `json:"total"`
	Paid        int64  `json:"paid"`
	Due         int64  `json:"due"`
	Cost        int64  `json:"cost"`
	Provisional bool   `json:"provisional"`
}

// ReturnItem قلم برگشت از فروش
type ReturnItem struct {
	SaleItemID    string
	Quantity      int64
	QualityStatus string // sellable | defective | unsellable
}

// ReturnRequest درخواست برگشت از فروش
type ReturnRequest struct {
	SaleID        string
	FinancialDate string
	CashAccountID string // حساب بازپرداخت فروش نقدی؛ برای اسناد قدیمی بدون کانال ذخیره‌شده
	Items         []ReturnItem
	Notes         string
	// IdempotencyKey کلید ایدمپوتنسی درخواست (API الزامی می‌کند).
	IdempotencyKey string
}

// returnHashItem شکل پایدار قلم برگشت برای هش محتوا.
type returnHashItem struct {
	SaleItemID    string `json:"saleItemId"`
	Quantity      int64  `json:"quantity"`
	QualityStatus string `json:"qualityStatus"`
}

// returnHash محتوای پایدار درخواست برگشت از فروش.
type returnHash struct {
	SaleID        string           `json:"saleId"`
	FinancialDate string           `json:"financialDate"`
	CashAccountID string           `json:"cashAccountId"`
	Notes         string           `json:"notes"`
	Items         []returnHashItem `json:"items"`
}

// ReturnResult نتیجه برگشت
type ReturnResult struct {
	ReturnID      string `json:"returnId"`
	DocumentNo    string `json:"documentNo"`
	ReturnTotal   int64  `json:"returnTotal"`
	RecoveredCost int64  `json:"recoveredCost"`
}

// Service سرویس فروش
type Service struct {
	db   *sql.DB
	inv  *inventory.Service
	cost *costing.Engine
	acc  *accounting.Engine
}

// New ایجاد سرویس فروش
func New(db *sql.DB) *Service {
	return &Service{
		db:   db,
		inv:  inventory.New(),
		cost: costing.NewWithProvider(db, products.NewCostMethodProvider(db)),
		acc:  accounting.New(db),
	}
}

type saleItemRow struct {
	id           string
	productID    string
	productUnit  string
	quantity     int64
	quantityBase int64
	returnedBase int64
	unitPrice    int64
	lineDiscount int64
	lineTax      int64
	lineTotal    int64
	costAmount   int64
	returned     int64
}

type saleTotals struct {
	subtotal int64
	discount int64
	total    int64
	due      int64
}

func (r SaleRequest) validate() (saleTotals, error) {
	if len(r.Items) == 0 {
		return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed, "فاکتور فروش بدون قلم مجاز نیست")
	}
	if r.FinancialDate == "" {
		return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}
	if r.InvoiceDiscountTotal < 0 {
		return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed, "تخفیف کل فاکتور نمی‌تواند منفی باشد")
	}
	var t saleTotals
	weights := make([]int64, 0, len(r.Items))
	for i, it := range r.Items {
		if it.ProductID == "" {
			return saleTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"شناسه کالا در قلم فاکتور الزامی است", fmt.Sprintf("قلم %d", i+1))
		}
		if it.Quantity <= 0 {
			return saleTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"مقدار قلم فروش باید مثبت باشد", fmt.Sprintf("قلم %d", i+1))
		}
		if it.UnitPrice < 0 || it.LineDiscount < 0 || it.Tax < 0 {
			return saleTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"قیمت و تخفیف نمی‌توانند منفی باشند", fmt.Sprintf("قلم %d", i+1))
		}
		// قیمت صفر به‌طور خاموش درآمد را حذف می‌کند در حالی که بهای تمام‌شده
		// و موجودی کاهش می‌یابد. اقلام رایگان باید با تخفیف کامل ثبت شوند تا
		// در گزارش تخفیف فروش دیده شوند.
		if it.UnitPrice <= 0 {
			return saleTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"قیمت واحد باید بزرگ‌تر از صفر باشد؛ برای قلم رایگان از تخفیف کامل استفاده کنید",
				fmt.Sprintf("قلم %d", i+1))
		}
		lineAmount, err := money.MulInt64(it.Quantity, it.UnitPrice)
		if err != nil {
			return saleTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"مبلغ سطر از محدوده مجاز بیشتر است", fmt.Sprintf("قلم %d", i+1))
		}
		if lineAmount-it.LineDiscount < 0 {
			return saleTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"تخفیف سطر از مبلغ سطر بیشتر است", fmt.Sprintf("قلم %d", i+1))
		}
		t.subtotal, err = money.AddInt64(t.subtotal, lineAmount)
		if err != nil {
			return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع مبلغ فاکتور از محدوده مجاز بیشتر است")
		}
		t.discount, err = money.AddInt64(t.discount, it.LineDiscount)
		if err != nil {
			return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع تخفیف فاکتور از محدوده مجاز بیشتر است")
		}
		weights = append(weights, lineAmount-it.LineDiscount)
	}
	var weightSum int64
	for _, weight := range weights {
		var err error
		weightSum, err = money.AddInt64(weightSum, weight)
		if err != nil {
			return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع خالص اقلام از محدوده مجاز بیشتر است")
		}
	}
	if r.InvoiceDiscountTotal > weightSum || (weightSum == 0 && r.InvoiceDiscountTotal != 0) {
		return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"تخفیف کل فاکتور نمی‌تواند از جمع خالص اقلام پس از تخفیف سطری بیشتر باشد")
	}
	if r.InvoiceDiscountTotal > 0 {
		var err error
		t.discount, err = money.AddInt64(t.discount, r.InvoiceDiscountTotal)
		if err != nil {
			return saleTotals{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع تخفیف فاکتور از محدوده مجاز بیشتر است")
		}
	}
	// مالیات خودکار در این مرحله (بدون دسترسی به تنظیمات) قابل محاسبه نیست؛
	// کنترل «پرداخت > مبلغ» و «نسیه نیازمند مشتری» در recomputeDraft انجام
	// می‌شود که جمع نهایی با مالیات را می‌داند.
	t.total = t.subtotal - t.discount
	if r.PaidTotal < 0 {
		return saleTotals{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مبلغ پرداختی نامعتبر است", fmt.Sprintf("پرداخت: %d", r.PaidTotal))
	}
	t.due = t.total - r.PaidTotal
	// Customer requirement is a posting rule, not a draft rule. A cashier
	// must be able to save an incomplete draft and select/create the customer
	// before final posting.
	return t, nil
}

// DetailItem یک قلم سند فروش
type DetailItem struct {
	SaleItemID   string `json:"saleItemId"`
	ProductID    string `json:"productId"`
	ProductName  string `json:"productName"`
	SKU          string `json:"sku"`
	UnitName     string `json:"unitName"`
	Quantity     int64  `json:"quantity"`
	UnitPrice    int64  `json:"unitPrice"`
	LineDiscount int64  `json:"lineDiscount"`
	LineTotal    int64  `json:"lineTotal"`
	ReturnedQty  int64  `json:"returnedQuantity"`
	CostAmount   int64  `json:"costAmount"`
	CostStatus   string `json:"costStatus"`
}

// Detail سند فروش را با اقلامش برمی‌گرداند.
func (s *Service) Detail(ctx context.Context, saleID string) (ListItem, []DetailItem, error) {
	var head ListItem
	err := s.db.QueryRowContext(ctx,
		`SELECT s.id, s.document_no, s.financial_date, COALESCE(c.name, ''),
		        s.total, s.paid_total, s.due_total, s.document_status
		   FROM sales s LEFT JOIN contacts c ON c.id = s.customer_id
		  WHERE s.id = ?`, saleID).
		Scan(&head.SaleID, &head.DocumentNo, &head.FinancialDate, &head.CustomerName,
			&head.Total, &head.Paid, &head.Due, &head.Status)
	if err == sql.ErrNoRows {
		return ListItem{}, nil, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
			"سند فروش یافت نشد", saleID)
	}
	if err != nil {
		return ListItem{}, nil, fmt.Errorf("cannot load sale: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, product_id, product_name_snapshot, product_sku_snapshot, unit_name_snapshot,
		        quantity, unit_price, line_discount, line_total, returned_quantity,
		        COALESCE(cost_amount, 0), cost_status
		   FROM sale_items WHERE sale_id = ? ORDER BY line_order`, saleID)
	if err != nil {
		return ListItem{}, nil, fmt.Errorf("cannot load sale items: %w", err)
	}
	defer rows.Close()

	items := []DetailItem{}
	for rows.Next() {
		var it DetailItem
		if err := rows.Scan(&it.SaleItemID, &it.ProductID, &it.ProductName, &it.SKU, &it.UnitName,
			&it.Quantity, &it.UnitPrice, &it.LineDiscount, &it.LineTotal,
			&it.ReturnedQty, &it.CostAmount, &it.CostStatus); err != nil {
			return ListItem{}, nil, fmt.Errorf("cannot scan sale item: %w", err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return ListItem{}, nil, err
	}
	return head, items, nil
}

// ListItem یک سند فروش در فهرست
type ListItem struct {
	SaleID        string `json:"saleId"`
	DocumentNo    string `json:"documentNo"`
	FinancialDate string `json:"financialDate"`
	CustomerName  string `json:"customerName,omitempty"`
	Total         int64  `json:"total"`
	Paid          int64  `json:"paid"`
	Due           int64  `json:"due"`
	Status        string `json:"status"`
}

// List اسناد فروش را با فیلتر بازه تاریخ و جست‌وجوی متن برمی‌گرداند.
// به‌صورت پیش‌فرض فقط اسناد قطعی؛ با includeDrafts پیش‌نویس‌ها هم می‌آیند.
func (s *Service) List(ctx context.Context, from, to, search string, includeDrafts bool, limit int) ([]ListItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT s.id, s.document_no, s.financial_date, COALESCE(c.name, ''),
	                 s.total, s.paid_total, s.due_total, s.document_status
	            FROM sales s
	            LEFT JOIN contacts c ON c.id = s.customer_id
	           WHERE s.financial_date >= ? AND s.financial_date <= ?`
	args := []any{from, to}
	if !includeDrafts {
		query += ` AND s.document_status = 'posted'`
	}
	if search != "" {
		query += ` AND (s.document_no LIKE ? OR COALESCE(c.name, '') LIKE ?)`
		like := "%" + search + "%"
		args = append(args, like, like)
	}
	query += ` ORDER BY s.financial_date DESC, s.document_no DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot list sales: %w", err)
	}
	defer rows.Close()

	out := []ListItem{}
	for rows.Next() {
		var it ListItem
		if err := rows.Scan(&it.SaleID, &it.DocumentNo, &it.FinancialDate, &it.CustomerName,
			&it.Total, &it.Paid, &it.Due, &it.Status); err != nil {
			return nil, fmt.Errorf("cannot scan sale: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Post فروش را در یک تراکنش ثبت و قطعی می‌کند (پیش‌نویس + قطعی‌سازی).
func (s *Service) Post(ctx context.Context, req SaleRequest) (Result, error) {
	totals, err := req.validate()
	if err != nil {
		return Result{}, err
	}
	key := req.IdempotencyKey
	var result Result
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		saleID, docNo, err := s.createDraftTx(ctx, tx, req, totals)
		if err != nil {
			return err
		}
		if key == "" {
			key = "sale.posted:" + saleID
		}
		result, err = s.postDraftTx(ctx, tx, saleID, key)
		if err != nil {
			return err
		}
		if result.DocumentNo == "" {
			result.DocumentNo = docNo
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// CreateDraft پیش‌نویس فاکتور فروش را ذخیره می‌کند (بدون هیچ اثر مالی).
func (s *Service) CreateDraft(ctx context.Context, req SaleRequest) (string, string, error) {
	totals, err := req.validate()
	if err != nil {
		return "", "", err
	}
	var saleID, docNo string
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		saleID, docNo, err = s.createDraftTx(ctx, tx, req, totals)
		return err
	})
	if err != nil {
		return "", "", err
	}
	return saleID, docNo, nil
}

// PostDraft پیش‌نویس را قطعی می‌کند و اثرات انبار/بهای تمام‌شده/حسابداری را اعمال می‌کند.
func (s *Service) PostDraft(ctx context.Context, saleID string) (Result, error) {
	var result Result
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = s.postDraftTx(ctx, tx, saleID, "sale.posted:"+saleID)
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// AddItem یک قلم به پیش‌نویس اضافه می‌کند و مبالغ را بازمحاسبه می‌کند.
func (s *Service) AddItem(ctx context.Context, saleID string, item Item) error {
	if item.Quantity <= 0 || item.UnitPrice < 0 || item.LineDiscount < 0 || item.Tax < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "مقادیر قلم نامعتبر است")
	}
	lineGross, err := money.MulInt64(item.Quantity, item.UnitPrice)
	if err != nil {
		return err
	}
	if lineGross-item.LineDiscount < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "تخفیف سطر از مبلغ سطر بیشتر است")
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireDraft(ctx, tx, saleID); err != nil {
			return err
		}
		name, sku, _, _, err := s.productSnapshot(ctx, tx, item.ProductID)
		if err != nil {
			return err
		}
		unit, err := s.resolveUnit(ctx, tx, item.ProductID, item.ProductUnitID, item.Quantity)
		if err != nil {
			return err
		}
		var order int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(line_order), 0) + 1 FROM sale_items WHERE sale_id = ?`, saleID).
			Scan(&order); err != nil {
			return fmt.Errorf("cannot compute line order: %w", err)
		}
		taxCfg, err := tax.Load(ctx, tx)
		if err != nil {
			return err
		}
		taxRateBP := int64(0)
		if taxCfg.Enabled {
			taxRateBP = taxCfg.RateBP
		}
		// مبلغ مالیات صریح در tax_input نگه داشته می‌شود و recomputeDraft
		// مالیات نهایی را پس از توزیع تخفیف کل فاکتور محاسبه می‌کند.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sale_items
			 (id, sale_id, line_order, product_id, product_unit_id, product_name_snapshot,
			  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
			  line_discount, invoice_discount_allocated, tax_input, tax_rate_bp, line_tax, line_total, cost_amount, cost_status, returned_quantity, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 0, 0, NULL, 'pending', 0, ?)`,
			ids.New("si"), saleID, order, item.ProductID, unit.UnitRowID, name, sku, unit.UnitName,
			item.Quantity, unit.QuantityInBase, item.UnitPrice, item.LineDiscount, item.Tax, taxRateBP,
			time.Now().UTC().UnixMilli(),
		); err != nil {
			return fmt.Errorf("cannot insert sale item: %w", err)
		}
		return s.recomputeDraft(ctx, tx, saleID)
	})
}

// RemoveItem یک قلم را از پیش‌نویس حذف می‌کند و مبالغ را بازمحاسبه می‌کند.
func (s *Service) RemoveItem(ctx context.Context, saleID, saleItemID string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := requireDraft(ctx, tx, saleID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`DELETE FROM sale_items WHERE id = ? AND sale_id = ?`, saleItemID, saleID)
		if err != nil {
			return fmt.Errorf("cannot delete sale item: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("cannot read affected rows: %w", err)
		}
		if n == 0 {
			return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
				"قلم فاکتور یافت نشد", saleItemID)
		}
		return s.recomputeDraft(ctx, tx, saleID)
	})
}

// recomputeDraft مبالغ پیش‌نویس را از اقلام بازمحاسبه می‌کند.
func (s *Service) recomputeDraft(ctx context.Context, tx *sql.Tx, saleID string) error {
	var invoiceDiscount int64
	if err := tx.QueryRowContext(ctx,
		`SELECT invoice_discount_total FROM sales WHERE id = ?`, saleID,
	).Scan(&invoiceDiscount); err != nil {
		return fmt.Errorf("cannot read invoice discount: %w", err)
	}

	type draftLine struct {
		id                                            string
		qty, price, lineDiscount, taxInput, taxRateBP int64
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, quantity, unit_price, line_discount, tax_input, tax_rate_bp
		   FROM sale_items WHERE sale_id = ? ORDER BY line_order`, saleID)
	if err != nil {
		return fmt.Errorf("cannot read draft items: %w", err)
	}
	var lines []draftLine
	var weights []int64
	var subtotal, lineDiscountTotal int64
	for rows.Next() {
		var line draftLine
		if err := rows.Scan(
			&line.id, &line.qty, &line.price, &line.lineDiscount, &line.taxInput, &line.taxRateBP,
		); err != nil {
			rows.Close()
			return fmt.Errorf("cannot scan draft item: %w", err)
		}
		gross, err := money.MulInt64(line.qty, line.price)
		if err != nil {
			rows.Close()
			return err
		}
		if gross < line.lineDiscount {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"تخفیف سطر از مبلغ سطر بیشتر است")
		}
		net := gross - line.lineDiscount
		subtotal, err = money.AddInt64(subtotal, gross)
		if err != nil {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع مبلغ اقلام از محدوده مجاز بیشتر است")
		}
		lineDiscountTotal, err = money.AddInt64(lineDiscountTotal, line.lineDiscount)
		if err != nil {
			rows.Close()
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع تخفیف سطری از محدوده مجاز بیشتر است")
		}
		lines = append(lines, line)
		weights = append(weights, net)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(lines) == 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"پیش‌نویس بدون قلم قابل نگهداری نیست؛ آن را حذف کنید")
	}

	allocations, err := money.AllocateProportionally(invoiceDiscount, weights)
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"تخفیف کل فاکتور از جمع خالص اقلام بیشتر است")
	}
	var taxTotal int64
	for i, line := range lines {
		gross, err := money.MulInt64(line.qty, line.price)
		if err != nil {
			return err
		}
		net := gross - line.lineDiscount
		taxable := net - allocations[i]
		var lineTax int64
		if line.taxInput > 0 {
			lineTax, err = money.AdjustExplicitTax(line.taxInput, net, allocations[i], invoiceDiscount > 0)
		} else {
			lineTax, err = tax.LineTax(0, taxable, tax.Config{
				Enabled: line.taxRateBP > 0,
				RateBP:  line.taxRateBP,
			})
		}
		if err != nil {
			return err
		}
		lineTotal, addErr := money.AddInt64(taxable, lineTax)
		if addErr != nil {
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"مبلغ نهایی سطر از محدوده مجاز بیشتر است")
		}
		taxTotal, err = money.AddInt64(taxTotal, lineTax)
		if err != nil {
			return domainerrors.New(domainerrors.CodeValidationFailed,
				"جمع مالیات از محدوده مجاز بیشتر است")
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE sale_items
			    SET invoice_discount_allocated = ?, line_tax = ?, line_total = ?
			  WHERE id = ?`,
			allocations[i], lineTax, lineTotal, line.id,
		); err != nil {
			return fmt.Errorf("cannot update allocated sale item: %w", err)
		}
	}

	discount, err := money.AddInt64(lineDiscountTotal, invoiceDiscount)
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"جمع تخفیف فاکتور از محدوده مجاز بیشتر است")
	}
	netSubtotal, err := money.Money(subtotal).Sub(money.Money(discount))
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ خالص فاکتور از محدوده مجاز خارج است")
	}
	totalValue, err := netSubtotal.Add(money.Money(taxTotal))
	if err != nil {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"مبلغ فاکتور از محدوده مجاز خارج است")
	}
	total := int64(totalValue)

	var paid int64
	if err := tx.QueryRowContext(ctx, `SELECT paid_total FROM sales WHERE id = ?`, saleID).Scan(&paid); err != nil {
		return fmt.Errorf("cannot read draft: %w", err)
	}
	// پرداخت بیش از مبلغ فاکتور مجاز است اگر مشتری مشخص باشد: مبلغ اضافه
	// صرف تسویهٔ بدهی‌های قبلی همان مشتری می‌شود (در زمان قطعی‌سازی).
	if paid > total {
		var customer sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT customer_id FROM sales WHERE id = ?`, saleID).
			Scan(&customer); err != nil {
			return fmt.Errorf("cannot read sale customer: %w", err)
		}
		if !customer.Valid || customer.String == "" {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"پرداخت بیش از مبلغ فاکتور نیازمند انتخاب مشتری است",
				fmt.Sprintf("پرداخت: %d، مبلغ: %d", paid, total))
		}
	}
	due := total - paid
	if due < 0 {
		due = 0
	}
	// نیازمند بودن مشتری برای فروش نسیه یک قاعدهٔ «قطعی‌سازی» است، نه پیش‌نویس؛
	// صندوق‌دار باید بتواند پیش‌نویس ناقص را ذخیره کند و مشتری را پیش از قطعی
	// کردن انتخاب/ایجاد کند (postDraftTx همین را کنترل می‌کند).
	paymentStatus := "unpaid"
	switch {
	case due == 0:
		paymentStatus = "paid"
	case paid > 0:
		paymentStatus = "partial"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE sales
		    SET subtotal = ?, discount_total = ?, tax_total = ?, total = ?, due_total = ?,
		        payment_status = ?, updated_at = ?
		  WHERE id = ?`,
		subtotal, discount, taxTotal, total, due, paymentStatus, time.Now().UTC().UnixMilli(), saleID); err != nil {
		return fmt.Errorf("cannot update draft totals: %w", err)
	}
	return nil
}

// requireDraft اطمینان می‌دهد سند در وضعیت پیش‌نویس است.
func requireDraft(ctx context.Context, tx *sql.Tx, saleID string) error {
	var status string
	if err := tx.QueryRowContext(ctx,
		`SELECT document_status FROM sales WHERE id = ?`, saleID).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "فاکتور یافت نشد", saleID)
		}
		return fmt.Errorf("cannot load sale: %w", err)
	}
	if status != "draft" {
		return domainerrors.NewWithDetail(domainerrors.CodePostedDocImmutable,
			"ویرایش فقط برای پیش‌نویس مجاز است", status)
	}
	return nil
}

// DeleteDraft پیش‌نویس را حذف می‌کند. سند قطعی هرگز حذف نمی‌شود.
func (s *Service) DeleteDraft(ctx context.Context, saleID string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRowContext(ctx,
			`SELECT document_status FROM sales WHERE id = ?`, saleID).Scan(&status); err != nil {
			if err == sql.ErrNoRows {
				return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "فاکتور یافت نشد", saleID)
			}
			return fmt.Errorf("cannot load sale: %w", err)
		}
		if status != "draft" {
			return domainerrors.NewWithDetail(domainerrors.CodePostedDocImmutable,
				"فقط پیش‌نویس قابل حذف است", status)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sale_items WHERE sale_id = ?`, saleID); err != nil {
			return fmt.Errorf("cannot delete draft items: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sales WHERE id = ?`, saleID); err != nil {
			return fmt.Errorf("cannot delete draft: %w", err)
		}
		return nil
	})
}

func (s *Service) createDraftTx(ctx context.Context, tx *sql.Tx, req SaleRequest, totals saleTotals) (string, string, error) {
	period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
	if err != nil {
		return "", "", err
	}
	cashAccountID := ""
	if req.PaidTotal > 0 {
		cashAccountID = req.CashAccountID
		if cashAccountID == "" {
			cashAccountID = "cash-main"
		}
		if _, err := cash.New(s.db).AccountCodeTx(ctx, tx, cashAccountID); err != nil {
			return "", "", err
		}
	}
	requestHash := saleDraftRequestHash(req, cashAccountID)
	if req.IdempotencyKey != "" {
		var existingID, existingDocNo, existingHash string
		err := tx.QueryRowContext(ctx,
			`SELECT id, document_no, COALESCE(create_request_hash, '') FROM sales WHERE create_idempotency_key = ?`,
			req.IdempotencyKey).Scan(&existingID, &existingDocNo, &existingHash)
		if err == nil {
			if existingHash != requestHash {
				return "", "", domainerrors.New(domainerrors.CodeConflict,
					"کلید تکرار درخواست فروش با محتوای متفاوت استفاده شده است")
			}
			return existingID, existingDocNo, nil
		}
		if err != sql.ErrNoRows {
			return "", "", fmt.Errorf("cannot resolve sale draft idempotency key: %w", err)
		}
	}
	docNo, err := audit.NextDocumentNo(ctx, tx, "sale", period.ID, "S-"+yearOf(req.FinancialDate), 6)
	if err != nil {
		return "", "", err
	}
	saleID := ids.New("sale")
	now := time.Now().UTC().UnixMilli()
	paymentStatus := "unpaid"
	switch {
	case totals.due == 0:
		paymentStatus = "paid"
	case req.PaidTotal > 0:
		paymentStatus = "partial"
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sales
		 (id, document_no, business_event_id, customer_id, financial_date, fiscal_period_id,
		  subtotal, discount_total, invoice_discount_total, tax_total, total, paid_total, due_total, cash_account_id,
		  create_idempotency_key, create_request_hash, document_status, payment_status,
		  revenue_status, notes, created_at, updated_at)
		 VALUES (?, ?, NULL, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, 'draft', ?, 'pending', ?, ?, ?)`,
		saleID, docNo, nullString(req.CustomerID), req.FinancialDate, period.ID,
		totals.subtotal, totals.discount, req.InvoiceDiscountTotal, totals.total, req.PaidTotal, totals.due,
		nullString(cashAccountID), nullString(req.IdempotencyKey), requestHash,
		paymentStatus, nullString(req.Notes), now, now,
	); err != nil {
		return "", "", fmt.Errorf("cannot insert sale draft: %w", err)
	}

	taxCfg, err := tax.Load(ctx, tx)
	if err != nil {
		return "", "", err
	}
	taxRateBP := int64(0)
	if taxCfg.Enabled {
		taxRateBP = taxCfg.RateBP
	}
	for i, it := range req.Items {
		name, sku, _, _, err := s.productSnapshot(ctx, tx, it.ProductID)
		if err != nil {
			return "", "", err
		}
		unit, err := s.resolveUnit(ctx, tx, it.ProductID, it.ProductUnitID, it.Quantity)
		if err != nil {
			return "", "", err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sale_items
			 (id, sale_id, line_order, product_id, product_unit_id, product_name_snapshot,
			  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
			  line_discount, invoice_discount_allocated, tax_input, tax_rate_bp, line_tax, line_total, cost_amount, cost_status, returned_quantity, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 0, 0, NULL, 'pending', 0, ?)`,
			ids.New("si"), saleID, i+1, it.ProductID, unit.UnitRowID, name, sku, unit.UnitName,
			it.Quantity, unit.QuantityInBase, it.UnitPrice, it.LineDiscount, it.Tax, taxRateBP, now,
		); err != nil {
			return "", "", fmt.Errorf("cannot insert sale item: %w", err)
		}
	}
	// بازمحاسبه جمع‌ها پس از درج اقلام تا مالیات خودکار در سرجمع بیاید.
	if err := s.recomputeDraft(ctx, tx, saleID); err != nil {
		return "", "", err
	}
	return saleID, docNo, nil
}

func saleDraftRequestHash(req SaleRequest, cashAccountID string) string {
	parts := []string{req.CustomerID, req.FinancialDate, fmt.Sprint(req.PaidTotal), cashAccountID, req.Notes,
		fmt.Sprint(req.InvoiceDiscountTotal)}
	for _, item := range req.Items {
		parts = append(parts, item.ProductID, item.ProductUnitID,
			fmt.Sprint(item.Quantity), fmt.Sprint(item.UnitPrice),
			fmt.Sprint(item.LineDiscount), fmt.Sprint(item.Tax))
	}
	return events.HashContent(parts...)
}

func (s *Service) postDraftTx(ctx context.Context, tx *sql.Tx, saleID, idempotencyKey string) (Result, error) {
	var (
		docNo         string
		customerID    sql.NullString
		date          string
		periodID      string
		subtotal      int64
		discount      int64
		taxTotal      int64
		total         int64
		paid          int64
		due           int64
		cashAccountID sql.NullString
		status        string
	)
	err := tx.QueryRowContext(ctx,
		`SELECT document_no, customer_id, financial_date, fiscal_period_id, subtotal, discount_total,
		        tax_total, total, paid_total, due_total, cash_account_id, document_status
		   FROM sales WHERE id = ?`, saleID).
		Scan(&docNo, &customerID, &date, &periodID, &subtotal, &discount, &taxTotal, &total, &paid, &due, &cashAccountID, &status)
	if err == sql.ErrNoRows {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "فاکتور یافت نشد", saleID)
	}
	if err != nil {
		return Result{}, fmt.Errorf("cannot load sale: %w", err)
	}
	if status != "draft" {
		if status == "posted" {
			var eventID string
			var existingCost int64
			var provisional int
			if err := tx.QueryRowContext(ctx,
				`SELECT COALESCE(business_event_id, ''),
				        COALESCE((SELECT SUM(cost_amount) FROM sale_items WHERE sale_id = sales.id), 0),
				        EXISTS(SELECT 1 FROM sale_items WHERE sale_id = sales.id AND cost_status = 'provisional')
				   FROM sales WHERE id = ?`, saleID,
			).Scan(&eventID, &existingCost, &provisional); err != nil {
				return Result{}, fmt.Errorf("cannot load previously posted sale result: %w", err)
			}
			return Result{
				SaleID: saleID, DocumentNo: docNo, EventID: eventID,
				Subtotal: subtotal, Discount: discount, Total: total,
				Paid: paid, Due: due, Cost: existingCost, Provisional: provisional != 0,
			}, nil
		}
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این فاکتور قبلاً قطعی شده است", status)
	}

	if due > 0 && (!customerID.Valid || customerID.String == "") {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"فروش نسیه بدون مشتری مجاز نیست")
	}

	period, err := fiscal.RequireOpen(ctx, tx, date)
	if err != nil {
		return Result{}, err
	}
	if period.ID != periodID {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"دوره مالی سند با تاریخ مالی هم‌خوانی ندارد", periodID)
	}

	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypeSalePosted,
		SourceDocumentID: saleID,
		SourceDocType:    "sale",
		OccurredAt:       time.Now().UTC(),
		FinancialDate:    date,
		FiscalPeriodID:   period.ID,
		IdempotencyKey:   idempotencyKey,
		ContentHash:      events.HashContent(saleID, fmt.Sprint(total)),
	})
	if err != nil {
		return Result{}, err
	}
	if ev.Replayed {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این فروش قبلاً ثبت شده است", saleID)
	}

	items, err := s.loadItems(ctx, tx, saleID)
	if err != nil {
		return Result{}, err
	}
	if len(items) == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "فاکتور بدون قلم قابل قطعی‌سازی نیست")
	}

	stockLines := make([]inventory.Line, 0, len(items))
	var totalCost int64
	provisional := false
	for _, it := range items {
		costRes, err := s.cost.Issue(ctx, tx, costing.IssueRequest{
			EventID:            ev.EventID,
			ProductID:          it.productID,
			LocationID:         costing.LocationMain,
			FinancialDate:      date,
			Quantity:           it.quantityBase,
			SourceDocumentID:   saleID,
			SourceDocumentType: "sale",
			SaleItemID:         it.id,
		})
		if err != nil {
			return Result{}, err
		}
		// اگر بهای تمام‌شده صفر و موقت باشد یعنی هیچ مبنای بهایی (خرید قبلی)
		// وجود ندارد؛ خطای موتور ثبت در این حالت گیج‌کننده است.
		if costRes.Amount == 0 && costRes.Provisional {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"بهای تمام‌شده این کالا نامشخص است؛ ابتدا خرید یا موجودی اولیه ثبت کنید",
				it.productID)
		}
		totalCost, err = money.AddInt64(totalCost, costRes.Amount)
		if err != nil {
			return Result{}, err
		}
		if costRes.Provisional {
			provisional = true
		}
		costStatus := "valued"
		if costRes.Provisional {
			costStatus = "provisional"
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE sale_items SET cost_amount = ?, cost_status = ? WHERE id = ?`,
			costRes.Amount, costStatus, it.id); err != nil {
			return Result{}, fmt.Errorf("cannot update sale item cost: %w", err)
		}
		stockLines = append(stockLines, inventory.Line{
			ProductID:     it.productID,
			LocationID:    inventoryLocationMain,
			QuantityDelta: -it.quantityBase,
		})
	}

	if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
		EventID:            ev.EventID,
		DocumentType:       "sale_issue",
		FinancialDate:      date,
		SourceDocumentID:   saleID,
		SourceDocumentType: "sale",
	}, stockLines); err != nil {
		return Result{}, err
	}

	// ثبت حرکت زیرسیستم صندوق در همان تراکنش فروش؛ سند دفتر کل فروش
	// جداگانه ثبت می‌شود و این مسیر نباید سند درآمد/دریافت دوم بسازد.
	cashAccountIDValue := cashAccountID.String
	applied := paid
	if applied > total {
		applied = total
	}
	excess := paid - applied
	var cashMovement cash.DocumentMovementResult
	if applied > 0 {
		if cashAccountIDValue == "" {
			cashAccountIDValue = "cash-main"
		}
		cashMovement, err = cash.New(s.db).RecordDocumentMovementTx(ctx, tx, cash.DocumentMovementRequest{
			CashAccountID: cashAccountIDValue, EventID: ev.EventID,
			ContactID: customerID.String, Amount: applied, FinancialDate: date,
			PeriodID: period.ID, Description: "دریافت فاکتور فروش " + docNo, IsReceipt: true,
		})
		if err != nil {
			return Result{}, err
		}
	}

	// فروش نقدی/کارت‌خوان/بانکی یا فروش اعتباری با کانال دریافت مستقل.
	saleEventType := "sale.posted"
	if due > 0 {
		saleEventType = "sale.credit_posted"
	}
	saleOverride := map[string]string{}
	if due == 0 && cashMovement.AccountCode != "" {
		saleOverride["1101"] = cashMovement.AccountCode
	}
	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:       ev.EventID,
		EventType:     saleEventType,
		FinancialDate: date,
		PeriodID:      period.ID,
		Description:   "فروش " + docNo,
		Amounts: accounting.Amounts{
			Subtotal: subtotal, Discount: discount, Tax: taxTotal,
			Total: total, Amount: total,
		},
		Override:           saleOverride,
		SourceDocumentID:   saleID,
		SourceDocumentType: "sale",
	}); err != nil {
		return Result{}, err
	}
	if due > 0 && applied > 0 {
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "sale.cash_received",
			FinancialDate:      date,
			PeriodID:           period.ID,
			Description:        "دریافت هم‌زمان با فروش " + docNo,
			Amounts:            accounting.Amounts{Amount: applied},
			Override:           map[string]string{"1101": cashMovement.AccountCode},
			SourceDocumentID:   saleID,
			SourceDocumentType: "sale",
		}); err != nil {
			return Result{}, err
		}
	}
	if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
		EventID:            ev.EventID,
		EventType:          "sale.cost_posted",
		FinancialDate:      date,
		PeriodID:           period.ID,
		Description:        "بهای کالای فروش‌رفته " + docNo,
		Amounts:            accounting.Amounts{Cost: totalCost},
		SourceDocumentID:   saleID,
		SourceDocumentType: "sale",
	}); err != nil {
		return Result{}, err
	}

	// فروش نسیه: ایجاد مطالبه برای مشتری
	if due > 0 {
		receivableID := ids.New("recv")
		now := time.Now().UTC().UnixMilli()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO receivables
			 (id, contact_id, source_document_id, source_document_type, business_event_id,
			  original_amount, allocated_amount, balance, status, created_at)
			 VALUES (?, ?, ?, 'sale', ?, ?, ?, ?, ?, ?)`,
			receivableID, customerID.String, saleID, ev.EventID,
			total, applied, due, receivableStatus(due, applied), now,
		); err != nil {
			return Result{}, fmt.Errorf("cannot insert receivable: %w", err)
		}
		if applied > 0 {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO receivable_allocations
				 (id, cash_transaction_id, receivable_id, allocated_amount, allocation_date, created_at)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				ids.New("ra"), cashMovement.TransactionID, receivableID, applied, date, now,
			); err != nil {
				return Result{}, fmt.Errorf("cannot allocate same-sale receipt: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO cash_transaction_allocations
				 (id, cash_transaction_id, target_document_id, target_document_type, allocated_amount, created_at)
				 VALUES (?, ?, ?, 'receivable', ?, ?)`,
				ids.New("cta"), cashMovement.TransactionID, saleID, applied, now,
			); err != nil {
				return Result{}, fmt.Errorf("cannot link same-sale receipt allocation: %w", err)
			}
		}
	}

	// مازاد دریافتی: تسویهٔ بدهی‌های قبلی همان مشتری (قدیمی‌ترین اول)
	if excess > 0 {
		if !customerID.Valid || customerID.String == "" {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"پرداخت بیش از مبلغ فاکتور نیازمند مشتری است")
		}
		if err := s.settlePriorDebtTx(ctx, tx, customerID.String, date, period.ID, cashAccountIDValue, excess); err != nil {
			return Result{}, err
		}
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`UPDATE sales
		    SET business_event_id = ?, document_status = 'posted', revenue_status = 'recognized',
		        posted_at = ?, updated_at = ?
		  WHERE id = ?`,
		ev.EventID, now, now, saleID,
	); err != nil {
		return Result{}, fmt.Errorf("cannot post sale: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "post", EntityType: "sale", EntityID: saleID,
		Reason: "فاکتور فروش " + docNo,
	}); err != nil {
		return Result{}, err
	}

	return Result{
		SaleID: saleID, DocumentNo: docNo, EventID: ev.EventID,
		Subtotal: subtotal, Discount: discount, Total: total,
		Paid: paid, Due: due, Cost: totalCost, Provisional: provisional,
	}, nil
}

// settlePriorDebtTx مبلغ اضافهٔ دریافتی را به قدیمی‌ترین مطالبات باز مشتری
// تخصیص می‌دهد و سند دریافت را در همان تراکنش فروش ثبت می‌کند. اگر مبلغ از
// مجموع بدهی بیشتر باشد، باقی‌مانده به‌صورت پیش‌دریافت مشتری می‌ماند.
func (s *Service) settlePriorDebtTx(ctx context.Context, tx *sql.Tx, customerID, date, periodID, cashAccountID string, amount int64) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, balance FROM receivables
		  WHERE contact_id = ? AND balance > 0 AND status IN ('open', 'partial')
		  ORDER BY created_at`, customerID)
	if err != nil {
		return fmt.Errorf("cannot list open receivables: %w", err)
	}
	type openRecv struct {
		id      string
		balance int64
	}
	var open []openRecv
	for rows.Next() {
		var r openRecv
		if err := rows.Scan(&r.id, &r.balance); err != nil {
			rows.Close()
			return fmt.Errorf("cannot scan receivable: %w", err)
		}
		open = append(open, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	allocs := []cash.Allocation{}
	remaining := amount
	for _, r := range open {
		if remaining <= 0 {
			break
		}
		take := r.balance
		if take > remaining {
			take = remaining
		}
		allocs = append(allocs, cash.Allocation{ReceivableID: r.id, Amount: take})
		remaining -= take
	}

	if _, err := cash.New(s.db).ReceiveTx(ctx, tx, cash.Request{
		CashAccountID: cashAccountID,
		ContactID:     customerID,
		Amount:        amount,
		FinancialDate: date,
		Description:   "تسویه بدهی قبلی همراه فروش",
		Allocations:   allocs,
	}); err != nil {
		return err
	}
	return nil
}

// Return برگشت (کلی یا جزئی) از فروش را ثبت می‌کند.
// محدودیت: مجموع برگشت هر قلم نباید از مقدار اصلی بیشتر شود (REV-007).
func (s *Service) Return(ctx context.Context, req ReturnRequest) (ReturnResult, error) {
	if len(req.Items) == 0 {
		return ReturnResult{}, domainerrors.New(domainerrors.CodeValidationFailed, "برگشت بدون قلم مجاز نیست")
	}
	if req.FinancialDate == "" {
		return ReturnResult{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}

	returnID := ids.New("sret")
	var result ReturnResult
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		// ایدمپوتنسی درخواست: بازپخش نتیجهٔ ثبت‌شده پیش از هر اثر مالی/انباری.
		opKey := ""
		if strings.TrimSpace(req.IdempotencyKey) != "" {
			hashItems := make([]returnHashItem, 0, len(req.Items))
			for _, it := range req.Items {
				hashItems = append(hashItems, returnHashItem{
					SaleItemID: it.SaleItemID, Quantity: it.Quantity, QualityStatus: it.QualityStatus,
				})
			}
			hash, err := idempotency.Hash(returnHash{
				SaleID: req.SaleID, FinancialDate: req.FinancialDate,
				CashAccountID: req.CashAccountID, Notes: req.Notes, Items: hashItems,
			})
			if err != nil {
				return err
			}
			opKey = idempotency.Key("sale.returned", req.IdempotencyKey)
			var replay ReturnResult
			found, err := idempotency.Replay(ctx, tx, opKey, hash, &replay)
			if err != nil {
				return err
			}
			if found {
				result = replay
				return nil
			}
			if err := idempotency.Begin(ctx, tx, opKey, hash); err != nil {
				return err
			}
		}

		period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
		if err != nil {
			return err
		}

		var saleStatus string
		var saleCustomer sql.NullString
		var saleCashAccount sql.NullString
		var salePaidTotal, saleTotal int64
		if err := tx.QueryRowContext(ctx,
			`SELECT document_status, customer_id, cash_account_id, paid_total, total FROM sales WHERE id = ?`, req.SaleID).
			Scan(&saleStatus, &saleCustomer, &saleCashAccount, &salePaidTotal, &saleTotal); err != nil {
			if err == sql.ErrNoRows {
				return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "فاکتور فروش یافت نشد", req.SaleID)
			}
			return fmt.Errorf("cannot load sale: %w", err)
		}
		if saleStatus != "posted" {
			return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"برگشت فقط برای فاکتور قطعی مجاز است", saleStatus)
		}

		items, err := s.loadItems(ctx, tx, req.SaleID)
		if err != nil {
			return err
		}
		byID := make(map[string]saleItemRow, len(items))
		for _, it := range items {
			byID[it.id] = it
		}

		docNo, err := audit.NextDocumentNo(ctx, tx, "return", period.ID, "SR-"+yearOf(req.FinancialDate), 6)
		if err != nil {
			return err
		}
		ev, err := events.Record(ctx, tx, events.BusinessEvent{
			EventType:        events.EventTypeSaleReversed,
			SourceDocumentID: returnID,
			SourceDocType:    "sale",
			OccurredAt:       time.Now().UTC(),
			FinancialDate:    req.FinancialDate,
			FiscalPeriodID:   period.ID,
			IdempotencyKey:   "sale.returned:" + returnID,
			ContentHash:      events.HashContent(returnID, req.SaleID, fmt.Sprint(len(req.Items))),
		})
		if err != nil {
			return err
		}

		now := time.Now().UTC().UnixMilli()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sales_returns
			 (id, business_event_id, original_sale_id, document_no, financial_date, fiscal_period_id,
			  return_total, document_status, notes, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, 0, 'posted', ?, ?)`,
			returnID, ev.EventID, req.SaleID, docNo, req.FinancialDate, period.ID,
			nullString(req.Notes), now,
		); err != nil {
			return fmt.Errorf("cannot insert sales return: %w", err)
		}

		// Validate the aggregate requested quantity per original sale line before
		// processing individual quality-status rows. Without this first pass,
		// duplicate SaleItemID entries each compare against the same stale
		// orig.returned value and can exceed the sold quantity.
		requestedBySaleItem := make(map[string]int64, len(req.Items))
		for _, ri := range req.Items {
			if _, ok := byID[ri.SaleItemID]; !ok {
				return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
					"قلم فاکتور اصلی یافت نشد", ri.SaleItemID)
			}
			if ri.Quantity <= 0 {
				return domainerrors.New(domainerrors.CodeValidationFailed, "مقدار برگشت باید مثبت باشد")
			}
			total, addErr := money.AddInt64(requestedBySaleItem[ri.SaleItemID], ri.Quantity)
			if addErr != nil {
				return domainerrors.New(domainerrors.CodeValidationFailed, "مجموع مقدار برگشت از محدوده مجاز بیشتر است")
			}
			requestedBySaleItem[ri.SaleItemID] = total
		}
		for saleItemID, requested := range requestedBySaleItem {
			orig := byID[saleItemID]
			totalReturned, addErr := money.AddInt64(orig.returned, requested)
			if addErr != nil || totalReturned > orig.quantity {
				return domainerrors.ErrReturnExceedsOriginal(orig.id, orig.quantity, totalReturned)
			}
			baseNumerator, mulErr := money.MulInt64(orig.quantityBase, requested)
			if mulErr != nil {
				return mulErr
			}
			if orig.quantity <= 0 || baseNumerator%orig.quantity != 0 {
				return domainerrors.New(domainerrors.CodeValidationFailed,
					"مقدار برگشت به واحد پایه قابل تبدیل دقیق نیست")
			}
			requestedBase := baseNumerator / orig.quantity
			totalReturnedBase, addErr := money.AddInt64(orig.returnedBase, requestedBase)
			if addErr != nil || totalReturnedBase > orig.quantityBase {
				return domainerrors.ErrReturnExceedsOriginal(orig.id, orig.quantityBase, totalReturnedBase)
			}
		}

		var returnTotal, recoveredTotal, returnTaxTotal int64
		var inventoryRecoveredCost, scrapWriteOffCost int64
		stockLines := make([]inventory.Line, 0, len(req.Items))
		returnedInRequest := make(map[string]int64, len(req.Items))
		for _, ri := range req.Items {
			orig := byID[ri.SaleItemID]
			dest, err := destinationLocation(ri.QualityStatus)
			if err != nil {
				return err
			}

			baseNumerator, err := money.MulInt64(orig.quantityBase, ri.Quantity)
			if err != nil {
				return err
			}
			if orig.quantity <= 0 || baseNumerator%orig.quantity != 0 {
				return domainerrors.New(domainerrors.CodeValidationFailed,
					"مقدار برگشت به واحد پایه قابل تبدیل دقیق نیست")
			}
			returnBaseQuantity := baseNumerator / orig.quantity
			alreadyReturned, err := money.AddInt64(orig.returned, returnedInRequest[ri.SaleItemID])
			if err != nil {
				return err
			}
			returnAmount, err := money.ProportionalDelta(orig.lineTotal, alreadyReturned, ri.Quantity, orig.quantity)
			if err != nil {
				return err
			}
			prevBaseNumerator, err := money.MulInt64(orig.quantityBase, alreadyReturned)
			if err != nil {
				return err
			}
			if prevBaseNumerator%orig.quantity != 0 {
				return domainerrors.New(domainerrors.CodeValidationFailed,
					"مقدار برگشتی قبلی به واحد پایه قابل تبدیل دقیق نیست")
			}
			prevBase := prevBaseNumerator / orig.quantity
			composition, err := loadShortfallComposition(ctx, tx, orig.id)
			if err != nil {
				return err
			}
			recoveredCost, openReturned, settledReturned, err := returnedCostShare(
				ctx, tx, composition, orig.costAmount, orig.quantityBase, prevBase, returnBaseQuantity)
			if err != nil {
				return err
			}
			if composition.found && settledReturned > 0 {
				if err := s.cost.MarkSettledReturned(ctx, tx, composition.id, settledReturned); err != nil {
					return err
				}
			}
			if dest == "loc-waste" && composition.found && openReturned > 0 {
				if err := s.cost.MarkWasteReturned(ctx, tx, composition.id, openReturned); err != nil {
					return err
				}
			}
			// سهم مالیات خروجی این قلم به نسبت مقدار برگشتی (لازم برای درآمد
			// بدون مالیات در گزارش‌ها، Migration 0049)
			taxShare, err := money.ProportionalDelta(orig.lineTax, alreadyReturned, ri.Quantity, orig.quantity)
			if err != nil {
				return err
			}

			if _, err := tx.ExecContext(ctx,
				`INSERT INTO sales_return_items
				 (id, sales_return_id, original_sale_item_id, product_id, return_quantity,
				  return_quantity_base, return_amount, return_tax, quality_status, destination_location_id,
				  recovered_cost, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				ids.New("sri"), returnID, orig.id, orig.productID, ri.Quantity,
				returnBaseQuantity, returnAmount, taxShare, ri.QualityStatus, dest, recoveredCost, now,
			); err != nil {
				return fmt.Errorf("cannot insert sales return item: %w", err)
			}
			updated, err := tx.ExecContext(ctx,
				`UPDATE sale_items
			    SET returned_quantity = returned_quantity + ?,
			        returned_quantity_base = returned_quantity_base + ?
			  WHERE id = ? AND returned_quantity + ? <= quantity
			    AND returned_quantity_base + ? <= quantity_base`,
				ri.Quantity, returnBaseQuantity, orig.id, ri.Quantity, returnBaseQuantity)
			if err != nil {
				return fmt.Errorf("cannot update returned quantity: %w", err)
			}
			if n, _ := updated.RowsAffected(); n != 1 {
				return domainerrors.ErrReturnExceedsOriginal(orig.id, orig.quantity, alreadyReturned+ri.Quantity)
			}

			// Unsellable returns are physically recorded in the waste location,
			// but must not be restored to the inventory valuation engine.
			if dest == "loc-waste" {
				scrapWriteOffCost, err = money.AddInt64(scrapWriteOffCost, recoveredCost)
				if err != nil {
					return err
				}
			} else {
				if err := s.cost.Restore(ctx, tx, costing.RestoreRequest{
					EventID:            ev.EventID,
					ProductID:          orig.productID,
					LocationID:         dest,
					SaleItemID:         orig.id,
					FinancialDate:      req.FinancialDate,
					Quantity:           returnBaseQuantity,
					Value:              recoveredCost,
					SourceDocumentID:   returnID,
					SourceDocumentType: "sale",
				}); err != nil {
					return err
				}
				inventoryRecoveredCost, err = money.AddInt64(inventoryRecoveredCost, recoveredCost)
				if err != nil {
					return err
				}
			}

			stockLines = append(stockLines, inventory.Line{
				ProductID:     orig.productID,
				LocationID:    dest,
				QuantityDelta: returnBaseQuantity,
			})
			// Keep partial returns cumulative so integer-division remainders are
			// allocated exactly once across repeated returns of the same sale line.
			returnedInRequest[ri.SaleItemID], err = money.AddInt64(returnedInRequest[ri.SaleItemID], ri.Quantity)
			if err != nil {
				return err
			}
			returnTaxTotal, err = money.AddInt64(returnTaxTotal, taxShare)
			if err != nil {
				return err
			}
			returnTotal, err = money.AddInt64(returnTotal, returnAmount)
			if err != nil {
				return err
			}
			recoveredTotal, err = money.AddInt64(recoveredTotal, recoveredCost)
			if err != nil {
				return err
			}
		}

		if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
			EventID:            ev.EventID,
			DocumentType:       "sales_return",
			FinancialDate:      req.FinancialDate,
			SourceDocumentID:   returnID,
			SourceDocumentType: "sale",
			Reason:             "برگشت از فروش",
		}, stockLines); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE sales_returns SET return_total = ? WHERE id = ?`, returnTotal, returnID); err != nil {
			return fmt.Errorf("cannot update return total: %w", err)
		}

		// Use the current open-item balance, not the original invoice due_total:
		// the receivable may have been settled after the sale was posted.
		var currentReceivableBalance int64
		err = tx.QueryRowContext(ctx,
			`SELECT COALESCE(balance, 0) FROM receivables WHERE source_document_id = ?`,
			req.SaleID).Scan(&currentReceivableBalance)
		if err != nil && err != sql.ErrNoRows {
			return fmt.Errorf("cannot load current sale receivable: %w", err)
		}
		if currentReceivableBalance > 0 {
			applied, err := s.applyReturnToReceivable(ctx, tx, req.SaleID, returnTotal)
			if err != nil {
				return err
			}
			// مالیات خروجی به همان نسبت بین بخش تخصیص‌یافته و بستانکاری تقسیم
			// می‌شود تا ۲۲۰۰ دقیقاً به اندازه برگشت کاهش یابد.
			appliedTax := int64(0)
			if returnTotal > 0 {
				appliedTax, err = money.MulDiv(returnTaxTotal, applied, returnTotal)
				if err != nil {
					return err
				}
			}
			if applied > 0 {
				if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
					EventID:       ev.EventID,
					EventType:     "sale.returned_credit",
					FinancialDate: req.FinancialDate,
					PeriodID:      period.ID,
					Description:   "برگشت از فروش نسیه " + docNo,
					Amounts: accounting.Amounts{
						Amount: applied - appliedTax, Tax: appliedTax, Total: applied,
					},
					SourceDocumentID:   returnID,
					SourceDocumentType: "sale",
				}); err != nil {
					return err
				}
			}
			if remainder := returnTotal - applied; remainder > 0 {
				remainderTax := returnTaxTotal - appliedTax
				if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
					EventID:       ev.EventID,
					EventType:     "customer.credit_balance",
					FinancialDate: req.FinancialDate,
					PeriodID:      period.ID,
					Description:   "بستانکاری مشتری از برگشت " + docNo,
					Amounts: accounting.Amounts{
						Amount: remainder - remainderTax, Tax: remainderTax, Total: remainder,
					},
					Dimensions:         map[string]string{"contact": saleCustomer.String},
					SourceDocumentID:   returnID,
					SourceDocumentType: "sale",
				}); err != nil {
					return err
				}
			}
		} else {
			cashAccountID := req.CashAccountID
			if cashAccountID == "" && salePaidTotal >= saleTotal && saleCashAccount.Valid {
				cashAccountID = saleCashAccount.String
			}
			if cashAccountID == "" {
				return domainerrors.New(domainerrors.CodeValidationFailed,
					"برای بازپرداخت فروش قدیمی، حساب صندوق یا بانک را مشخص کنید")
			}
			movement, err := cash.New(s.db).RecordDocumentMovementTx(ctx, tx, cash.DocumentMovementRequest{
				CashAccountID: cashAccountID, EventID: ev.EventID, ContactID: saleCustomer.String,
				Amount: returnTotal, FinancialDate: req.FinancialDate, PeriodID: period.ID,
				Description: "بازپرداخت برگشت فروش " + docNo, IsReceipt: false,
			})
			if err != nil {
				return err
			}
			if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
				EventID:       ev.EventID,
				EventType:     "sale.returned",
				FinancialDate: req.FinancialDate,
				PeriodID:      period.ID,
				Description:   "برگشت از فروش " + docNo,
				Amounts: accounting.Amounts{
					Amount: returnTotal - returnTaxTotal, Tax: returnTaxTotal, Total: returnTotal,
				},
				Override:           map[string]string{"1101": movement.AccountCode},
				SourceDocumentID:   returnID,
				SourceDocumentType: "sale",
			}); err != nil {
				return err
			}
		}
		if recoveredTotal > 0 {
			costLines := make([]accounting.LineSpec, 0, 3)
			if inventoryRecoveredCost > 0 {
				costLines = append(costLines, accounting.LineSpec{
					AccountCode: "1301",
					Debit:       inventoryRecoveredCost,
				})
			}
			if scrapWriteOffCost > 0 {
				costLines = append(costLines, accounting.LineSpec{
					AccountCode: "5401",
					Debit:       scrapWriteOffCost,
				})
			}
			costLines = append(costLines, accounting.LineSpec{
				AccountCode: "5001",
				Credit:      recoveredTotal,
			})
			if _, err := s.acc.PostLines(ctx, tx, accounting.PostLinesRequest{
				EventID:            ev.EventID,
				EventType:          "sale.return_cost",
				FinancialDate:      req.FinancialDate,
				PeriodID:           period.ID,
				Description:        "برگشت بهای تمام‌شده و ثبت ضایعات " + docNo,
				Lines:              costLines,
				SourceDocumentID:   returnID,
				SourceDocumentType: "sale",
			}); err != nil {
				return err
			}
		}

		// اگر تمام اقلام فروش برگشت خورده باشند، رویداد فروش «معکوس‌شده» علامت
		// می‌خورد (ADR-008)؛ برگشت جزئی، فروش را معکوس نمی‌کند.
		var remaining int64
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(quantity - returned_quantity), 0)
			   FROM sale_items WHERE sale_id = ?`, req.SaleID).Scan(&remaining); err != nil {
			return fmt.Errorf("cannot check remaining items: %w", err)
		}
		if remaining == 0 {
			var originalEventID string
			if err := tx.QueryRowContext(ctx,
				`SELECT business_event_id FROM sales WHERE id = ?`, req.SaleID).
				Scan(&originalEventID); err != nil {
				return fmt.Errorf("cannot load sale event: %w", err)
			}
			if originalEventID != "" {
				if err := events.MarkReversed(ctx, tx, originalEventID, ev.EventID); err != nil {
					return err
				}
			}
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Action: "reverse", EntityType: "sale_return", EntityID: returnID,
			Reason: "برگشت از فروش " + docNo,
		}); err != nil {
			return err
		}
		result = ReturnResult{ReturnID: returnID, DocumentNo: docNo, ReturnTotal: returnTotal, RecoveredCost: recoveredTotal}
		if opKey != "" {
			if err := idempotency.Complete(ctx, tx, opKey, result); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return ReturnResult{}, err
	}
	return result, nil
}

// applyReturnToReceivable مانده مطالبه فاکتور را به اندازه مبلغ برگشت کاهش می‌دهد
// و مقدار واقعاً اعمال‌شده را برمی‌گرداند (مازاد به بستانکاری مشتری می‌رود).
type shortfallComposition struct {
	found                        bool
	id                           string
	quantity, settled            int64
	returned, wasteReturned      int64
	settledReturned, provisional int64
}

func loadShortfallComposition(ctx context.Context, tx *sql.Tx, saleItemID string) (shortfallComposition, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, shortfall_quantity, settled_quantity, returned_quantity,
		        waste_returned_quantity, settled_returned_quantity,
		        COALESCE(provisional_unit_cost, 0)
		   FROM valuation_shortfalls
		  WHERE sale_item_id = ? ORDER BY created_at, id LIMIT 2`, saleItemID)
	if err != nil {
		return shortfallComposition{}, fmt.Errorf("cannot load sale-item shortfall composition: %w", err)
	}
	defer rows.Close()
	var result shortfallComposition
	if rows.Next() {
		result.found = true
		if err := rows.Scan(&result.id, &result.quantity, &result.settled, &result.returned,
			&result.wasteReturned, &result.settledReturned, &result.provisional); err != nil {
			return shortfallComposition{}, fmt.Errorf("cannot scan sale-item shortfall composition: %w", err)
		}
		if rows.Next() {
			return shortfallComposition{}, fmt.Errorf("multiple shortfall rows found for sale item %s", saleItemID)
		}
	}
	if err := rows.Err(); err != nil {
		return shortfallComposition{}, err
	}
	return result, nil
}

func settledActualCost(ctx context.Context, tx *sql.Tx, shortfallID string, start, quantity int64) (int64, error) {
	if quantity <= 0 {
		return 0, nil
	}
	end, err := money.AddInt64(start, quantity)
	if err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT settled_quantity, actual_total
		   FROM valuation_settlements
		  WHERE shortfall_id = ?
		  ORDER BY settled_at, id`, shortfallID)
	if err != nil {
		return 0, fmt.Errorf("cannot load actual shortfall settlement costs: %w", err)
	}
	defer rows.Close()
	var cursor, total int64
	for rows.Next() {
		var segmentQty, segmentTotal int64
		if err := rows.Scan(&segmentQty, &segmentTotal); err != nil {
			return 0, fmt.Errorf("cannot scan actual shortfall settlement cost: %w", err)
		}
		segmentEnd, err := money.AddInt64(cursor, segmentQty)
		if err != nil {
			return 0, err
		}
		overlapStart := start
		if overlapStart < cursor {
			overlapStart = cursor
		}
		overlapEnd := end
		if overlapEnd > segmentEnd {
			overlapEnd = segmentEnd
		}
		if overlapEnd > overlapStart {
			share, err := money.ProportionalDelta(segmentTotal, overlapStart-cursor, overlapEnd-overlapStart, segmentQty)
			if err != nil {
				return 0, err
			}
			total, err = money.AddInt64(total, share)
			if err != nil {
				return 0, err
			}
		}
		cursor = segmentEnd
		if cursor >= end {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if cursor < end {
		return 0, fmt.Errorf("settled cost range exceeds recorded settlements for shortfall %s", shortfallID)
	}
	return total, nil
}

func returnedCostShare(ctx context.Context, tx *sql.Tx, comp shortfallComposition, costAmount, quantityBase, prevBase, baseQty int64) (recovered, openReturned, settledReturned int64, err error) {
	if quantityBase <= 0 || baseQty < 0 || prevBase < 0 {
		return 0, 0, 0, fmt.Errorf("invalid returned base-quantity range")
	}
	end, err := money.AddInt64(prevBase, baseQty)
	if err != nil {
		return 0, 0, 0, err
	}
	if end > quantityBase {
		return 0, 0, 0, fmt.Errorf("returned base quantity exceeds original sale item")
	}
	if !comp.found {
		recovered, err = money.ProportionalDelta(costAmount, prevBase, baseQty, quantityBase)
		return recovered, 0, 0, err
	}
	if comp.quantity < 0 || comp.quantity > quantityBase || comp.settled < 0 ||
		comp.returned < 0 || comp.wasteReturned < 0 || comp.settledReturned < 0 ||
		comp.settled+comp.returned+comp.wasteReturned > comp.quantity ||
		comp.settledReturned > comp.settled {
		return 0, 0, 0, fmt.Errorf("invalid shortfall return composition for %s", comp.id)
	}
	provisionalCost, err := money.MulInt64(comp.quantity, comp.provisional)
	if err != nil {
		return 0, 0, 0, err
	}
	if provisionalCost > costAmount {
		return 0, 0, 0, fmt.Errorf("provisional shortfall cost exceeds original sale cost for %s", comp.id)
	}
	realCost := costAmount - provisionalCost
	realQuantity := quantityBase - comp.quantity
	realReturnedBefore := prevBase - comp.returned - comp.wasteReturned - comp.settledReturned
	if realReturnedBefore < 0 || realReturnedBefore > realQuantity {
		return 0, 0, 0, fmt.Errorf("invalid previously returned real quantity for %s", comp.id)
	}

	remaining := baseQty
	openAvailable := comp.quantity - comp.settled - comp.returned - comp.wasteReturned
	openReturned = remaining
	if openReturned > openAvailable {
		openReturned = openAvailable
	}
	openCost, err := money.MulInt64(openReturned, comp.provisional)
	if err != nil {
		return 0, 0, 0, err
	}
	recovered, err = money.AddInt64(recovered, openCost)
	if err != nil {
		return 0, 0, 0, err
	}
	remaining -= openReturned

	settledAvailable := comp.settled - comp.settledReturned
	settledReturned = remaining
	if settledReturned > settledAvailable {
		settledReturned = settledAvailable
	}
	settledCost, err := settledActualCost(ctx, tx, comp.id, comp.settledReturned, settledReturned)
	if err != nil {
		return 0, 0, 0, err
	}
	recovered, err = money.AddInt64(recovered, settledCost)
	if err != nil {
		return 0, 0, 0, err
	}
	remaining -= settledReturned

	realAvailable := realQuantity - realReturnedBefore
	realReturned := remaining
	if realReturned > realAvailable {
		realReturned = realAvailable
	}
	var realCostShare int64
	if realReturned > 0 {
		if realQuantity <= 0 {
			return 0, 0, 0, fmt.Errorf("real return quantity exists without real sale quantity for %s", comp.id)
		}
		realCostShare, err = money.ProportionalDelta(realCost, realReturnedBefore, realReturned, realQuantity)
		if err != nil {
			return 0, 0, 0, err
		}
	}
	recovered, err = money.AddInt64(recovered, realCostShare)
	if err != nil {
		return 0, 0, 0, err
	}
	remaining -= realReturned
	if remaining != 0 {
		return 0, 0, 0, fmt.Errorf("return quantity exceeds remaining shortfall and real sale composition for %s", comp.id)
	}
	return recovered, openReturned, settledReturned, nil
}

func (s *Service) applyReturnToReceivable(ctx context.Context, tx *sql.Tx, saleID string, amount int64) (int64, error) {
	var recvID string
	var balance int64
	err := tx.QueryRowContext(ctx,
		`SELECT id, balance FROM receivables WHERE source_document_id = ? ORDER BY created_at LIMIT 1`, saleID).
		Scan(&recvID, &balance)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("cannot load receivable: %w", err)
	}
	applied := amount
	if applied > balance {
		applied = balance
	}
	if applied <= 0 {
		return 0, nil
	}
	newBalance := balance - applied
	status := "partial"
	if newBalance == 0 {
		status = "settled"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE receivables
		    SET allocated_amount = allocated_amount + ?, balance = ?, status = ?
		  WHERE id = ?`, applied, newBalance, status, recvID); err != nil {
		return 0, fmt.Errorf("cannot update receivable for return: %w", err)
	}
	return applied, nil
}

func (s *Service) loadItems(ctx context.Context, tx *sql.Tx, saleID string) ([]saleItemRow, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, product_id, product_unit_id, quantity, quantity_base, unit_price,
		        line_discount, COALESCE(line_tax, 0), line_total,
		        COALESCE(cost_amount, 0), returned_quantity, returned_quantity_base
		   FROM sale_items WHERE sale_id = ? ORDER BY line_order`, saleID)
	if err != nil {
		return nil, fmt.Errorf("cannot load sale items: %w", err)
	}
	defer rows.Close()
	var out []saleItemRow
	for rows.Next() {
		var it saleItemRow
		if err := rows.Scan(&it.id, &it.productID, &it.productUnit, &it.quantity, &it.quantityBase,
			&it.unitPrice, &it.lineDiscount, &it.lineTax, &it.lineTotal,
			&it.costAmount, &it.returned, &it.returnedBase); err != nil {
			return nil, fmt.Errorf("cannot scan sale item: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// resolvedUnit نتیجه تبدیل مقدار یک سطر به واحد پایه
type resolvedUnit struct {
	UnitRowID      string
	UnitName       string
	QuantityInBase int64
}

// resolveUnit واحد انتخابی سطر را اعتبارسنجی و مقدار را به واحد پایه تبدیل می‌کند.
// اگر unitRowID خالی باشد، واحد پایه استفاده می‌شود.
func (s *Service) resolveUnit(ctx context.Context, tx *sql.Tx, productID, unitRowID string, quantity int64) (resolvedUnit, error) {
	var (
		rowID       string
		unitName    string
		numerator   int64
		denominator int64
	)
	query := `SELECT pu.id, u.name, pu.factor_numerator, pu.factor_denominator
	            FROM product_units pu
	            JOIN units u ON u.id = pu.unit_id
	           WHERE pu.product_id = ? AND pu.is_active = 1`
	args := []any{productID}
	if unitRowID != "" {
		query += ` AND pu.id = ?`
		args = append(args, unitRowID)
	} else {
		query += ` AND pu.is_base = 1`
	}
	if err := tx.QueryRowContext(ctx, query, args...).
		Scan(&rowID, &unitName, &numerator, &denominator); err != nil {
		if err == sql.ErrNoRows {
			return resolvedUnit{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"واحد انتخابی برای این کالا معتبر نیست", unitRowID)
		}
		return resolvedUnit{}, fmt.Errorf("cannot resolve unit: %w", err)
	}
	if numerator <= 0 || denominator <= 0 {
		return resolvedUnit{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"ضریب تبدیل واحد نامعتبر است")
	}
	scaled, err := money.MulInt64(quantity, numerator)
	if err != nil {
		return resolvedUnit{}, err
	}
	if scaled%denominator != 0 {
		return resolvedUnit{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مقدار با این واحد قابل تبدیل دقیق به واحد پایه نیست",
			fmt.Sprintf("مقدار %d × %d ÷ %d", quantity, numerator, denominator))
	}
	return resolvedUnit{UnitRowID: rowID, UnitName: unitName, QuantityInBase: scaled / denominator}, nil
}

// productSnapshot مشخصات کالا و واحد پایه را برای Snapshot فاکتور می‌خواند.
func (s *Service) productSnapshot(ctx context.Context, tx *sql.Tx, productID string) (name, sku, unitID, unitName string, err error) {
	var active int
	err = tx.QueryRowContext(ctx,
		`SELECT p.name, p.sku, pu.id, u.name, p.is_active
		   FROM products p
		   JOIN product_units pu ON pu.product_id = p.id AND pu.is_base = 1
		   JOIN units u ON u.id = pu.unit_id
		  WHERE p.id = ?`, productID).Scan(&name, &sku, &unitID, &unitName, &active)
	if err == sql.ErrNoRows {
		return "", "", "", "", domainerrors.NewWithDetail(domainerrors.CodeProductNotFound,
			"کالا یا واحد پایه آن یافت نشد", productID)
	}
	if err != nil {
		return "", "", "", "", fmt.Errorf("cannot load product snapshot: %w", err)
	}
	// کالای غیرفعال (متوقف‌شده) نباید در سند جدید بیاید
	if active == 0 {
		return "", "", "", "", domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"کالا غیرفعال است و در سند جدید قابل استفاده نیست", sku)
	}
	return name, sku, unitID, unitName, nil
}

func (s *Service) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

const inventoryLocationMain = "loc-main"

func destinationLocation(quality string) (string, error) {
	switch quality {
	case "sellable":
		return "loc-main", nil
	case "defective":
		return "loc-quarantine", nil
	case "unsellable":
		return "loc-waste", nil
	default:
		return "", domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"وضعیت کیفی کالای برگشتی نامعتبر است", quality)
	}
}

func receivableStatus(due, paid int64) string {
	if due <= 0 {
		return "settled"
	}
	if paid > 0 {
		return "partial"
	}
	return "open"
}

func yearOf(date string) string {
	if len(date) >= 4 {
		return date[:4]
	}
	return date
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
