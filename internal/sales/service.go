// Package sales — ثبت فروش، برگشت از فروش و اثرات اتمیک آن
//
// هر فروش در یک تراکنش اتمیک: سند فروش (با Snapshot) → خروج انبار →
// بهای تمام‌شده → سند دفتر کل → دریافتنی/دریافت.
// هیچ ماژولی مستقیماً در جداول ماژول دیگر نمی‌نویسد؛ ارتباط از طریق
// قرارداد سرویس‌ها انجام می‌شود (MODULE_CONTRACTS §6).
package sales

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/inventory"
)

// Item قلم فاکتور فروش
type Item struct {
	ProductID    string
	Quantity     int64 // مقدار در واحد پایه
	UnitPrice    int64 // قیمت واحد (ریال)
	LineDiscount int64 // تخفیف سطر (ریال)
}

// SaleRequest درخواست ثبت فروش
type SaleRequest struct {
	CustomerID     string // برای فروش نسیه الزامی است
	FinancialDate  string // ISO-8601 میلادی
	Items          []Item
	PaidTotal      int64 // مبلغ دریافتی هم‌زمان با فروش
	Notes          string
	IdempotencyKey string // اختیاری؛ پیش‌فرض از شناسه سند ساخته می‌شود
}

// Result نتیجه ثبت فروش
type Result struct {
	SaleID      string
	DocumentNo  string
	EventID     string
	Subtotal    int64
	Discount    int64
	Total       int64
	Paid        int64
	Due         int64
	Cost        int64
	Provisional bool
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
	Items         []ReturnItem
	Notes         string
}

// ReturnResult نتیجه برگشت
type ReturnResult struct {
	ReturnID      string
	DocumentNo    string
	ReturnTotal   int64
	RecoveredCost int64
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
		cost: costing.New(db),
		acc:  accounting.New(db),
	}
}

type saleItemRow struct {
	id           string
	productID    string
	productUnit  string
	quantity     int64
	quantityBase int64
	unitPrice    int64
	lineDiscount int64
	lineTotal    int64
	costAmount   int64
	returned     int64
}

// Post فروش را ثبت و قطعی می‌کند.
//
// ایدمپوتنسی: اگر همین فروش قبلاً قطعی شده باشد، خطای تعارض برگردانده می‌شود
// و هیچ اثر مالی تکراری ایجاد نمی‌شود.
func (s *Service) Post(ctx context.Context, req SaleRequest) (Result, error) {
	if len(req.Items) == 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "فاکتور فروش بدون قلم مجاز نیست")
	}
	if req.FinancialDate == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ مالی الزامی است")
	}
	var subtotal, discount int64
	for i, it := range req.Items {
		if it.ProductID == "" {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"شناسه کالا در قلم فاکتور الزامی است", fmt.Sprintf("قلم %d", i+1))
		}
		if it.Quantity <= 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"مقدار قلم فروش باید مثبت باشد", fmt.Sprintf("قلم %d", i+1))
		}
		if it.UnitPrice < 0 || it.LineDiscount < 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"قیمت و تخفیف نمی‌توانند منفی باشند", fmt.Sprintf("قلم %d", i+1))
		}
		line := it.Quantity*it.UnitPrice - it.LineDiscount
		if line < 0 {
			return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"تخفیف سطر از مبلغ سطر بیشتر است", fmt.Sprintf("قلم %d", i+1))
		}
		subtotal += it.Quantity * it.UnitPrice
		discount += it.LineDiscount
	}
	total := subtotal - discount
	if req.PaidTotal < 0 || req.PaidTotal > total {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مبلغ پرداختی نامعتبر است", fmt.Sprintf("پرداخت: %d، مبلغ فاکتور: %d", req.PaidTotal, total))
	}
	due := total - req.PaidTotal
	if due > 0 && req.CustomerID == "" {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"فروش نسیه بدون مشتری مجاز نیست")
	}

	saleID := ids.New("sale")
	key := req.IdempotencyKey
	if key == "" {
		key = "sale.posted:" + saleID
	}

	var result Result
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
		if err != nil {
			return err
		}
		docNo, err := audit.NextDocumentNo(ctx, tx, "sale", period.ID, "S-"+yearOf(req.FinancialDate), 6)
		if err != nil {
			return err
		}

		ev, err := events.Record(ctx, tx, events.BusinessEvent{
			EventType:        events.EventTypeSalePosted,
			SourceDocumentID: saleID,
			SourceDocType:    "sale",
			OccurredAt:       time.Now().UTC(),
			FinancialDate:    req.FinancialDate,
			FiscalPeriodID:   period.ID,
			IdempotencyKey:   key,
			ContentHash:      events.HashContent(saleID, fmt.Sprint(total), fmt.Sprint(len(req.Items))),
		})
		if err != nil {
			return err
		}
		if ev.Replayed {
			return domainerrors.NewWithDetail(domainerrors.CodeConflict,
				"این فروش قبلاً ثبت شده است", saleID)
		}

		paymentStatus := "unpaid"
		switch {
		case due == 0:
			paymentStatus = "paid"
		case req.PaidTotal > 0:
			paymentStatus = "partial"
		}

		now := time.Now().UTC().UnixMilli()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sales
			 (id, document_no, business_event_id, customer_id, financial_date, fiscal_period_id,
			  subtotal, discount_total, tax_total, total, paid_total, due_total,
			  document_status, payment_status, revenue_status, notes, created_at, updated_at, posted_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, 'posted', ?, 'recognized', ?, ?, ?, ?)`,
			saleID, docNo, ev.EventID, nullString(req.CustomerID), req.FinancialDate, period.ID,
			subtotal, discount, total, req.PaidTotal, due, paymentStatus, nullString(req.Notes),
			now, now, now,
		); err != nil {
			return fmt.Errorf("cannot insert sale: %w", err)
		}

		// اقلام فاکتور با Snapshot مشخصات کالا در زمان فروش
		stockLines := make([]inventory.Line, 0, len(req.Items))
		var totalCost int64
		provisional := false
		for i, it := range req.Items {
			name, sku, unitID, unitName, err := s.productSnapshot(ctx, tx, it.ProductID)
			if err != nil {
				return err
			}
			lineTotal := it.Quantity*it.UnitPrice - it.LineDiscount
			itemID := ids.New("si")
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO sale_items
				 (id, sale_id, line_order, product_id, product_unit_id, product_name_snapshot,
				  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
				  line_discount, line_tax, line_total, cost_amount, cost_status, returned_quantity, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, NULL, 'pending', 0, ?)`,
				itemID, saleID, i+1, it.ProductID, unitID, name, sku, unitName,
				it.Quantity, it.Quantity, it.UnitPrice, it.LineDiscount, lineTotal, now,
			); err != nil {
				return fmt.Errorf("cannot insert sale item: %w", err)
			}

			costRes, err := s.cost.Issue(ctx, tx, costing.IssueRequest{
				EventID:            ev.EventID,
				ProductID:          it.ProductID,
				FinancialDate:      req.FinancialDate,
				Quantity:           it.Quantity,
				SourceDocumentID:   saleID,
				SourceDocumentType: "sale",
				SaleItemID:         itemID,
			})
			if err != nil {
				return err
			}
			totalCost += costRes.Amount
			if costRes.Provisional {
				provisional = true
			}
			costStatus := "valued"
			if costRes.Provisional {
				costStatus = "provisional"
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE sale_items SET cost_amount = ?, cost_status = ? WHERE id = ?`,
				costRes.Amount, costStatus, itemID); err != nil {
				return fmt.Errorf("cannot update sale item cost: %w", err)
			}

			stockLines = append(stockLines, inventory.Line{
				ProductID:     it.ProductID,
				LocationID:    inventoryLocationMain,
				QuantityDelta: -it.Quantity,
			})
		}

		if _, err := s.inv.PostDocument(ctx, tx, inventory.Document{
			EventID:            ev.EventID,
			DocumentType:       "sale_issue",
			FinancialDate:      req.FinancialDate,
			SourceDocumentID:   saleID,
			SourceDocumentType: "sale",
		}, stockLines); err != nil {
			return err
		}

		// فروش نقدی مستقیم به صندوق می‌رود؛ فروش نسیه (یا ترکیبی) ابتدا
		// دریافتنی می‌شود و بخش پرداخت‌شده جداگانه به صندوق منتقل می‌گردد.
		saleEventType := "sale.posted"
		if due > 0 {
			saleEventType = "sale.credit_posted"
		}
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          saleEventType,
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "فروش " + docNo,
			Amounts:            accounting.Amounts{Subtotal: subtotal, Discount: discount, Total: total, Amount: total},
			SourceDocumentID:   saleID,
			SourceDocumentType: "sale",
		}); err != nil {
			return err
		}
		if due > 0 && req.PaidTotal > 0 {
			if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
				EventID:            ev.EventID,
				EventType:          "sale.cash_received",
				FinancialDate:      req.FinancialDate,
				PeriodID:           period.ID,
				Description:        "دریافت هم‌زمان با فروش " + docNo,
				Amounts:            accounting.Amounts{Amount: req.PaidTotal},
				SourceDocumentID:   saleID,
				SourceDocumentType: "sale",
			}); err != nil {
				return err
			}
		}
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "sale.cost_posted",
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "بهای کالای فروش‌رفته " + docNo,
			Amounts:            accounting.Amounts{Cost: totalCost},
			SourceDocumentID:   saleID,
			SourceDocumentType: "sale",
		}); err != nil {
			return err
		}

		// فروش نسیه: ایجاد مطالبه برای مشتری
		if due > 0 {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO receivables
				 (id, contact_id, source_document_id, source_document_type, business_event_id,
				  original_amount, allocated_amount, balance, status, created_at)
				 VALUES (?, ?, ?, 'sale', ?, ?, ?, ?, ?, ?)`,
				ids.New("recv"), req.CustomerID, saleID, ev.EventID,
				total, req.PaidTotal, due, receivableStatus(due, req.PaidTotal), now,
			); err != nil {
				return fmt.Errorf("cannot insert receivable: %w", err)
			}
		}

		result = Result{
			SaleID: saleID, DocumentNo: docNo, EventID: ev.EventID,
			Subtotal: subtotal, Discount: discount, Total: total,
			Paid: req.PaidTotal, Due: due, Cost: totalCost, Provisional: provisional,
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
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
		period, err := fiscal.RequireOpen(ctx, tx, req.FinancialDate)
		if err != nil {
			return err
		}

		var saleStatus string
		if err := tx.QueryRowContext(ctx,
			`SELECT document_status FROM sales WHERE id = ?`, req.SaleID).Scan(&saleStatus); err != nil {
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

		var returnTotal, recoveredTotal int64
		stockLines := make([]inventory.Line, 0, len(req.Items))
		for _, ri := range req.Items {
			orig, ok := byID[ri.SaleItemID]
			if !ok {
				return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
					"قلم فاکتور اصلی یافت نشد", ri.SaleItemID)
			}
			if ri.Quantity <= 0 {
				return domainerrors.New(domainerrors.CodeValidationFailed, "مقدار برگشت باید مثبت باشد")
			}
			if orig.returned+ri.Quantity > orig.quantity {
				return domainerrors.ErrReturnExceedsOriginal(orig.id, orig.quantity, orig.returned+ri.Quantity)
			}
			dest, err := destinationLocation(ri.QualityStatus)
			if err != nil {
				return err
			}

			returnAmount := money.MulDiv(orig.lineTotal, ri.Quantity, orig.quantity)
			recoveredCost := money.MulDiv(orig.costAmount, ri.Quantity, orig.quantity)

			if _, err := tx.ExecContext(ctx,
				`INSERT INTO sales_return_items
				 (id, sales_return_id, original_sale_item_id, product_id, return_quantity,
				  return_amount, quality_status, destination_location_id, recovered_cost, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				ids.New("sri"), returnID, orig.id, orig.productID, ri.Quantity,
				returnAmount, ri.QualityStatus, dest, recoveredCost, now,
			); err != nil {
				return fmt.Errorf("cannot insert sales return item: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE sale_items SET returned_quantity = returned_quantity + ? WHERE id = ?`,
				ri.Quantity, orig.id); err != nil {
				return fmt.Errorf("cannot update returned quantity: %w", err)
			}

			if err := s.cost.Restore(ctx, tx, costing.RestoreRequest{
				EventID:            ev.EventID,
				ProductID:          orig.productID,
				FinancialDate:      req.FinancialDate,
				Quantity:           ri.Quantity,
				Value:              recoveredCost,
				SourceDocumentID:   returnID,
				SourceDocumentType: "sale",
			}); err != nil {
				return err
			}

			stockLines = append(stockLines, inventory.Line{
				ProductID:     orig.productID,
				LocationID:    dest,
				QuantityDelta: ri.Quantity,
			})
			returnTotal += returnAmount
			recoveredTotal += recoveredCost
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

		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "sale.returned",
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "برگشت از فروش " + docNo,
			Amounts:            accounting.Amounts{Amount: returnTotal},
			SourceDocumentID:   returnID,
			SourceDocumentType: "sale",
		}); err != nil {
			return err
		}
		if _, err := s.acc.Post(ctx, tx, accounting.PostRequest{
			EventID:            ev.EventID,
			EventType:          "sale.return_cost",
			FinancialDate:      req.FinancialDate,
			PeriodID:           period.ID,
			Description:        "برگشت بهای تمام‌شده " + docNo,
			Amounts:            accounting.Amounts{Cost: recoveredTotal},
			SourceDocumentID:   returnID,
			SourceDocumentType: "sale",
		}); err != nil {
			return err
		}

		result = ReturnResult{ReturnID: returnID, DocumentNo: docNo, ReturnTotal: returnTotal, RecoveredCost: recoveredTotal}
		return nil
	})
	if err != nil {
		return ReturnResult{}, err
	}
	return result, nil
}

func (s *Service) loadItems(ctx context.Context, tx *sql.Tx, saleID string) ([]saleItemRow, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, product_id, product_unit_id, quantity, quantity_base, unit_price,
		        line_discount, line_total, COALESCE(cost_amount, 0), returned_quantity
		   FROM sale_items WHERE sale_id = ? ORDER BY line_order`, saleID)
	if err != nil {
		return nil, fmt.Errorf("cannot load sale items: %w", err)
	}
	defer rows.Close()
	var out []saleItemRow
	for rows.Next() {
		var it saleItemRow
		if err := rows.Scan(&it.id, &it.productID, &it.productUnit, &it.quantity, &it.quantityBase,
			&it.unitPrice, &it.lineDiscount, &it.lineTotal, &it.costAmount, &it.returned); err != nil {
			return nil, fmt.Errorf("cannot scan sale item: %w", err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// productSnapshot مشخصات کالا و واحد پایه را برای Snapshot فاکتور می‌خواند.
func (s *Service) productSnapshot(ctx context.Context, tx *sql.Tx, productID string) (name, sku, unitID, unitName string, err error) {
	err = tx.QueryRowContext(ctx,
		`SELECT p.name, p.sku, pu.id, u.name
		   FROM products p
		   JOIN product_units pu ON pu.product_id = p.id AND pu.is_base = 1
		   JOIN units u ON u.id = pu.unit_id
		  WHERE p.id = ?`, productID).Scan(&name, &sku, &unitID, &unitName)
	if err == sql.ErrNoRows {
		return "", "", "", "", domainerrors.NewWithDetail(domainerrors.CodeProductNotFound,
			"کالا یا واحد پایه آن یافت نشد", productID)
	}
	if err != nil {
		return "", "", "", "", fmt.Errorf("cannot load product snapshot: %w", err)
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
