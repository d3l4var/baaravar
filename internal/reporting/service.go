// Package reporting — گزارش‌های مدیریتی و مالی (فقط خواندن)
//
// گزارش‌ها از دفتر کل و زیردفترهای عملیاتی خوانده می‌شوند و باید با یکدیگر
// تطبیق داشته باشند. ارزش موجودی شامل ارزش موقت کسری‌های باز نیز هست.
package reporting

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/jalali"
	"github.com/d3l4var/baaravar/internal/core/money"
)

// Service سرویس گزارش‌گیری
type Service struct {
	db *sql.DB
}

// New ایجاد سرویس گزارش
func New(db *sql.DB) *Service { return &Service{db: db} }

// PnL صورت سود و زیان دوره
type PnL struct {
	From            string `json:"from"`
	To              string `json:"to"`
	Revenue         int64  `json:"revenue"`         // درآمد فروش خالص (اعتبار − بدهکار حساب ۴۰۰۱)
	SalesReturns    int64  `json:"salesReturns"`    // برگشت از فروش (۴۱۰۱)
	SalesDiscounts  int64  `json:"salesDiscounts"`  // تخفیف فروش (۴۱۰۲)
	NetRevenue      int64  `json:"netRevenue"`      // درآمد خالص
	COGS            int64  `json:"cogs"`            // بهای کالای فروش‌رفته خالص (۵۰۰۱)
	GrossProfit     int64  `json:"grossProfit"`     // سود ناخالص
	CashOverages    int64  `json:"cashOverages"`    // اضافه‌صندوق ثبت‌شده در حساب ۴۹۰۱
	ProvisionalCost int64  `json:"provisionalCost"` // بهای موقت حل‌نشده
	HasProvisional  bool   `json:"hasProvisional"`
	// هزینه‌های عملیاتی (حساب‌های 51xx و 52xx به‌جز بهای کالای فروش‌رفته)
	OperatingExpenses int64 `json:"operatingExpenses"`
	// سود عملیاتی = سود ناخالص − هزینه‌های عملیاتی
	NetProfit int64 `json:"netProfit"`
}

// normalizeRange بازه خالی را به کل زمان تبدیل می‌کند.
// پیش‌تر این پیش‌فرض فقط در لایه API بود و فراخوان مستقیم سرویس با بازه خالی
// بی‌صدا صفر برمی‌گرداند — گزارش نادرست بدون هیچ خطایی.
func normalizeRange(from, to string) (string, string) {
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	return from, to
}

// ProfitAndLoss صورت سود و زیان بازه را از دفتر کل می‌سازد.
func (s *Service) ProfitAndLoss(ctx context.Context, from, to string) (PnL, error) {
	from, to = normalizeRange(from, to)
	balances, err := s.accountNet(ctx, from, to, []string{"4001", "4101", "4102", "4901", "5001"})
	if err != nil {
		return PnL{}, err
	}
	p := PnL{From: from, To: to}
	p.Revenue = -balances["4001"] // حساب درآمد ماهیت بستانکار دارد
	p.SalesReturns = balances["4101"]
	p.SalesDiscounts = balances["4102"]
	p.COGS = balances["5001"]
	p.NetRevenue = p.Revenue - p.SalesReturns - p.SalesDiscounts
	p.GrossProfit = p.NetRevenue - p.COGS
	p.CashOverages = -balances["4901"] // حساب اضافه‌صندوق ماهیت بستانکار دارد

	var provisional int64
	var count int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(ns.provisional_total
		       - COALESCE((SELECT SUM(ss.provisional_total) FROM valuation_settlements ss
		                    WHERE ss.shortfall_id = ns.id), 0)
		       - ns.returned_quantity * COALESCE(ns.provisional_unit_cost, 0)), 0),
		        COUNT(*)
		   FROM valuation_shortfalls ns
		  WHERE ns.status IN ('pending', 'partial')
		    AND ns.shortfall_quantity - ns.settled_quantity - ns.returned_quantity > 0`).
		Scan(&provisional, &count); err != nil {
		return PnL{}, fmt.Errorf("cannot compute provisional cost: %w", err)
	}
	p.ProvisionalCost = provisional
	p.HasProvisional = count > 0

	// هزینه‌های عملیاتی از همه حساب‌های نوع expense به‌جز ۵۰۰۱ (بهای کالای
	// فروش‌رفته که در سود ناخالص آمده) محاسبه می‌شود.
	var operating int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit), 0) - COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		   JOIN accounts a ON a.code = jl.account_code
		  WHERE je.status = 'posted'
		    AND je.source_event_type <> 'fiscal_period.closed'
		    AND a.account_type = 'expense'
		    AND jl.account_code <> '5001'
		    AND je.financial_date >= ? AND je.financial_date <= ?`, from, to).Scan(&operating); err != nil {
		return PnL{}, fmt.Errorf("cannot compute operating expenses: %w", err)
	}
	p.OperatingExpenses = operating
	p.NetProfit = p.GrossProfit + p.CashOverages - operating
	return p, nil
}

// CashFlowLine یک ردیف صورت جریان نقدی
type CashFlowLine struct {
	Section string `json:"section"` // operating | investing | financing
	Label   string `json:"label"`
	Amount  int64  `json:"amount"` // مثبت = ورود نقد، منفی = خروج نقد
}

// CashFlow صورت جریان نقدی (روش مستقیم) در بازه
type CashFlow struct {
	From        string         `json:"from"`
	To          string         `json:"to"`
	Lines       []CashFlowLine `json:"lines"`
	Operating   int64          `json:"operating"`
	Investing   int64          `json:"investing"`
	Financing   int64          `json:"financing"`
	NetChange   int64          `json:"netChange"`
	OpeningCash int64          `json:"openingCash"`
	ClosingCash int64          `json:"closingCash"`
}

// cashAccountsSQL فهرست کد حساب‌های نقدی را از خود جدول cash_accounts
// می‌خواند تا حساب‌های تازه‌ساخته (صندوق/بانک دوم به بعد) هم در گزارش‌ها
// دیده شوند؛ پیش‌تر سه کد ثابت در کد نوشته شده بود.
const cashAccountsSQL = `SELECT account_code FROM cash_accounts`

// cashFlowLabels برچسب فارسی هر نوع رویداد و بخش آن
var cashFlowLabels = map[string]struct {
	Section string
	Label   string
}{
	// فروش و دریافت‌های نقدی
	"sale.posted":             {"operating", "دریافت از فروش"},
	"sale.credit_posted":      {"operating", "دریافت از فروش"},
	"sale.cash_received":      {"operating", "دریافت هم‌زمان با فروش"},
	"sale.returned":           {"operating", "برگشت وجه به مشتری"},
	"sale.returned_credit":    {"operating", "بستانکاری مشتری از برگشت"},
	"customer.credit_balance": {"operating", "بستانکاری مشتری"},
	"cash.received":           {"operating", "دریافت نقدی (مشتری/سایر)"},
	// خرید و پرداخت‌های نقدی
	"purchase.posted":    {"operating", "پرداخت به تأمین‌کنندگان"},
	"purchase.cash_paid": {"operating", "پرداخت هم‌زمان با خرید"},
	"purchase.returned":  {"operating", "دریافت از تأمین‌کننده (برگشت خرید)"},
	"cash.paid":          {"operating", "پرداخت نقدی (تأمین‌کننده/سایر)"},
	"expense.recorded":   {"operating", "هزینه‌های عملیاتی"},
	"stock.adjusted":     {"operating", "تعدیل موجودی (نقدی)"},
	"inventory.revalued": {"operating", "تجدید ارزش‌گذاری موجودی"},
	// تأمین مالی و انتقال‌های داخلی
	"capital.contributed":  {"financing", "آورده مالک"},
	"owner.withdrawal":     {"financing", "برداشت مالک"},
	"fiscal_period.closed": {"", ""}, // انتقالی؛ در جریان نقدی نمی‌آید
	"cash.transfer":        {"", ""}, // داخلی
	"pos.settlement":       {"", ""}, // داخلی
	"sale.cost_posted":     {"", ""}, // بدون اثر نقدی
	"sale.return_cost":     {"", ""}, // بدون اثر نقدی
}

// CashFlow صورت جریان نقدی را با روش مستقیم از حرکت حساب‌های نقدی می‌سازد.
func (s *Service) CashFlow(ctx context.Context, from, to string) (CashFlow, error) {
	from, to = normalizeRange(from, to)
	cf := CashFlow{From: from, To: to, Lines: []CashFlowLine{}}

	rows, err := s.db.QueryContext(ctx,
		`SELECT je.source_event_type,
		        COALESCE(SUM(CASE WHEN jl.account_code IN (`+cashAccountsSQL+`)
		                          THEN jl.debit - jl.credit ELSE 0 END), 0)
		   FROM journal_entries je
		   JOIN journal_lines jl ON jl.journal_entry_id = je.id
		  WHERE je.status = 'posted'
		    AND je.financial_date >= ? AND je.financial_date <= ?
		  GROUP BY je.source_event_type
		  ORDER BY je.source_event_type`, from, to)
	if err != nil {
		return CashFlow{}, fmt.Errorf("cannot compute cash flow: %w", err)
	}
	defer rows.Close()

	byLabel := map[string]*CashFlowLine{}
	order := []string{}
	for rows.Next() {
		var eventType string
		var net int64
		if err := rows.Scan(&eventType, &net); err != nil {
			return CashFlow{}, fmt.Errorf("cannot scan cash flow: %w", err)
		}
		if net == 0 {
			continue
		}
		meta, ok := cashFlowLabels[eventType]
		if !ok || meta.Section == "" {
			// رویداد ناشناخته با اثر نقدی: به بخش عملیاتی با برچسب عمومی
			meta = struct {
				Section string
				Label   string
			}{"operating", "سایر (" + eventType + ")"}
		}
		key := meta.Section + "|" + meta.Label
		line, ok := byLabel[key]
		if !ok {
			line = &CashFlowLine{Section: meta.Section, Label: meta.Label}
			byLabel[key] = line
			order = append(order, key)
		}
		line.Amount += net
	}
	if err := rows.Err(); err != nil {
		return CashFlow{}, err
	}

	for _, key := range order {
		line := byLabel[key]
		if line.Amount == 0 {
			continue
		}
		cf.Lines = append(cf.Lines, *line)
		switch line.Section {
		case "operating":
			cf.Operating += line.Amount
		case "investing":
			cf.Investing += line.Amount
		case "financing":
			cf.Financing += line.Amount
		}
	}
	cf.NetChange = cf.Operating + cf.Investing + cf.Financing

	// مانده نقد ابتدا و انتهای بازه از دفتر کل (نه از تراکنش‌ها)
	if cf.OpeningCash, err = s.cashBalanceAsOf(ctx, from, true); err != nil {
		return CashFlow{}, err
	}
	if cf.ClosingCash, err = s.cashBalanceAsOf(ctx, to, false); err != nil {
		return CashFlow{}, err
	}
	return cf, nil
}

// cashBalanceAsOf مانده حساب‌های نقدی تا تاریخ مشخص را برمی‌گرداند.
// exclusive=true یعنی «پیش از» آن تاریخ.
func (s *Service) cashBalanceAsOf(ctx context.Context, date string, exclusive bool) (int64, error) {
	op := "<="
	if exclusive {
		op = "<"
	}
	var bal int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit), 0) - COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE je.status = 'posted'
		    AND jl.account_code IN (`+cashAccountsSQL+`)
		    AND je.financial_date `+op+` ?`, date).Scan(&bal); err != nil {
		return 0, fmt.Errorf("cannot compute cash balance: %w", err)
	}
	return bal, nil
}

// PurchaseSuggestion پیشنهاد سفارش یک کالای کم‌موجود
type PurchaseSuggestion struct {
	ProductID     string `json:"productId"`
	SKU           string `json:"sku"`
	Name          string `json:"name"`
	OnHand        int64  `json:"onHand"`
	MinStock      int64  `json:"minStock"`
	ReorderPoint  int64  `json:"reorderPoint"`
	Threshold     int64  `json:"threshold"`
	SuggestedQty  int64  `json:"suggestedQty"`
	LastPrice     int64  `json:"lastPrice"`
	SupplierID    string `json:"supplierId,omitempty"`
	SupplierName  string `json:"supplierName,omitempty"`
	SupplierPhone string `json:"supplierPhone,omitempty"`
}

// PurchaseSuggestions لیست سفارش تأمین‌کننده: کالاهای زیر حداقل موجودی با
// مقدار پیشنهادی (تا دو برابر حداقل) و تأمین‌کننده پیشنهادی.
func (s *Service) PurchaseSuggestions(ctx context.Context) ([]PurchaseSuggestion, error) {
	low, err := s.LowStock(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PurchaseSuggestion, 0, len(low))
	for _, r := range low {
		// مقدار پیشنهادی: رساندن موجودی به دو برابر آستانهٔ مؤثر (نقطهٔ سفارش در
		// صورت تنظیم، وگرنه حداقل موجودی)؛ حداقل یک عدد.
		threshold := r.Threshold
		if threshold <= 0 {
			threshold = r.MinStock
		}
		suggested := threshold*2 - r.Quantity
		if suggested < 1 {
			suggested = 1
		}
		ps := PurchaseSuggestion{
			ProductID: r.ProductID, SKU: r.SKU, Name: r.Name,
			OnHand: r.Quantity, MinStock: r.MinStock,
			ReorderPoint: r.ReorderPoint, Threshold: r.Threshold,
			SuggestedQty: suggested,
			SupplierID:   r.SupplierID, SupplierName: r.SupplierName,
			SupplierPhone: r.SupplierPhone,
		}
		// آخرین قیمت خرید از قلم خریدهای قبلی
		if err := s.db.QueryRowContext(ctx,
			`SELECT COALESCE(pi.unit_price, 0)
			   FROM purchase_items pi
			   JOIN purchases p ON p.id = pi.purchase_id
			  WHERE pi.product_id = ? AND p.invoice_status = 'posted'
			  ORDER BY p.financial_date DESC, p.created_at DESC
			  LIMIT 1`, r.ProductID).Scan(&ps.LastPrice); err != nil && err != sql.ErrNoRows {
			return nil, fmt.Errorf("cannot read last purchase price: %w", err)
		}
		out = append(out, ps)
	}
	return out, nil
}

// AccountBalance مانده یک حساب در تراز آزمایشی
type AccountBalance struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Debit   int64  `json:"debit"`
	Credit  int64  `json:"credit"`
	Balance int64  `json:"balance"` // بدهکار − بستانکار
}

// TrialBalance تراز آزمایشی تا تاریخ مشخص را برمی‌گرداند.
func (s *Service) TrialBalance(ctx context.Context, asOf string) ([]AccountBalance, error) {
	if asOf == "" {
		asOf = "9999-12-31"
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT jl.account_code, a.name,
		        COALESCE(SUM(jl.debit), 0), COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		   JOIN accounts a ON a.code = jl.account_code
		  WHERE je.status = 'posted' AND je.financial_date <= ?
		  GROUP BY jl.account_code, a.name
		  ORDER BY jl.account_code`, asOf)
	if err != nil {
		return nil, fmt.Errorf("cannot build trial balance: %w", err)
	}
	defer rows.Close()

	out := []AccountBalance{}
	for rows.Next() {
		var b AccountBalance
		if err := rows.Scan(&b.Code, &b.Name, &b.Debit, &b.Credit); err != nil {
			return nil, fmt.Errorf("cannot scan trial balance row: %w", err)
		}
		b.Balance = b.Debit - b.Credit
		out = append(out, b)
	}
	return out, rows.Err()
}

// StockRow یک ردیف گزارش موجودی
type StockRow struct {
	ProductID          string `json:"productId"`
	SKU                string `json:"sku"`
	Name               string `json:"name"`
	Quantity           int64  `json:"quantity"` // موجودی قابل فروش در loc-main
	QuarantineQuantity int64  `json:"quarantineQuantity"`
	ScrapQuantity      int64  `json:"scrapQuantity"`
	PhysicalQuantity   int64  `json:"physicalQuantity"`
	Value              int64  `json:"value"`
	MainValue          int64  `json:"mainValue"`       // ارزش مکان قابل فروش (loc-main)
	QuarantineValue    int64  `json:"quarantineValue"` // ارزش مکان قرنطینه (loc-quarantine)
	MinStock           int64  `json:"minStock"`
	ReorderPoint       int64  `json:"reorderPoint"`
	Threshold          int64  `json:"threshold"`
	BelowMin           bool   `json:"belowMin"`
	// پیشنهاد تأمین‌کننده هنگام کمبود موجودی (PRD §4.4)
	SupplierID    string `json:"supplierId,omitempty"`
	SupplierName  string `json:"supplierName,omitempty"`
	SupplierPhone string `json:"supplierPhone,omitempty"`
}

// StockOnHand موجودی و ارزش فعلی کالاها را برمی‌گرداند.
func (s *Service) StockOnHand(ctx context.Context) ([]StockRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.sku, p.name, p.min_stock, p.reorder_point, p.cost_method,
		        COALESCE((SELECT SUM(b.quantity_balance) FROM stock_balances b WHERE b.product_id = p.id AND b.stock_location_id = 'loc-main'), 0),
		        COALESCE((SELECT SUM(b.quantity_balance) FROM stock_balances b WHERE b.product_id = p.id AND b.stock_location_id = 'loc-quarantine'), 0),
		        COALESCE((SELECT SUM(b.quantity_balance) FROM stock_balances b WHERE b.product_id = p.id AND b.stock_location_id = 'loc-waste'), 0),
		        COALESCE((SELECT SUM(b.quantity_balance) FROM stock_balances b WHERE b.product_id = p.id), 0),
		        COALESCE(sup.id, ''), COALESCE(sup.name, ''),
		        COALESCE(NULLIF(sup.phone, ''), NULLIF(sup.mobile, ''), ''),
		        COALESCE((SELECT SUM(mav.value_total) FROM valuation_averages mav
		                   WHERE mav.product_id = p.id), 0),
		        COALESCE((SELECT SUM(cl.remaining_value) FROM valuation_layers cl
		                   WHERE cl.product_id = p.id), 0),
		        COALESCE((SELECT SUM(ns.provisional_total
		                    - COALESCE((SELECT SUM(ss.provisional_total) FROM valuation_settlements ss
		                                 WHERE ss.shortfall_id = ns.id), 0)
		                    - ns.returned_quantity * COALESCE(ns.provisional_unit_cost, 0))
		                    FROM valuation_shortfalls ns
		                   WHERE ns.product_id = p.id AND ns.status IN ('pending', 'partial')), 0)
		   FROM products p
		   LEFT JOIN contacts sup ON sup.id = COALESCE(
		        p.default_supplier_id,
		        (SELECT pu.supplier_id FROM purchases pu
		           JOIN purchase_items pi ON pi.purchase_id = pu.id
		          WHERE pi.product_id = p.id
		          ORDER BY pu.financial_date DESC, pu.created_at DESC LIMIT 1))
		  WHERE p.is_active = 1
		  ORDER BY p.sku`)
	if err != nil {
		return nil, fmt.Errorf("cannot read stock on hand: %w", err)
	}

	// ابتدا تمام ردیف‌ها خوانده و Cursor بسته می‌شود؛ سپس ارزش هر کالا
	// محاسبه می‌شود. با تک‌اتصال SQLite، اجرای کوئری داخل حلقه روی Cursor باز
	// باعث بن‌بست می‌شود.
	type rawRow struct {
		row              StockRow
		method           string
		avgValue         int64
		fifoValue        int64
		provisionalValue int64
	}
	var raw []rawRow
	for rows.Next() {
		var r StockRow
		var method string
		var avgValue, fifoValue, provisionalValue int64
		if err := rows.Scan(&r.ProductID, &r.SKU, &r.Name, &r.MinStock, &r.ReorderPoint, &method, &r.Quantity,
			&r.QuarantineQuantity, &r.ScrapQuantity, &r.PhysicalQuantity,
			&r.SupplierID, &r.SupplierName, &r.SupplierPhone, &avgValue, &fifoValue, &provisionalValue); err != nil {
			rows.Close()
			return nil, fmt.Errorf("cannot scan stock row: %w", err)
		}
		raw = append(raw, rawRow{row: r, method: method, avgValue: avgValue, fifoValue: fifoValue, provisionalValue: provisionalValue})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make([]StockRow, 0, len(raw))
	for _, rr := range raw {
		// ارزش از همان کوئری اصلی خوانده می‌شود (بدون N+1)
		baseValue := rr.avgValue
		if rr.method == "fifo" {
			baseValue = rr.fifoValue
		}
		var err error
		rr.row.Value, err = money.AddInt64(baseValue, -rr.provisionalValue)
		if err != nil {
			return nil, fmt.Errorf("cannot compute stock value including provisional shortfalls: %w", err)
		}
		// آستانهٔ مؤثر: نقطهٔ سفارش در صورت تنظیم (>0)، وگرنه حداقل موجودی
		// (پورت P0-0055). «زیر آستانه» یعنی کمتر از آستانه؛ برابر بودن هشدار نیست.
		threshold := rr.row.MinStock
		if rr.row.ReorderPoint > 0 {
			threshold = rr.row.ReorderPoint
		}
		rr.row.Threshold = threshold
		rr.row.BelowMin = threshold > 0 && rr.row.Quantity < threshold
		out = append(out, rr.row)
	}
	// ارزش به تفکیک مکان (ADR-005): مجموع ارزش‌های مکان‌محور منهای کسری موقت
	// همان مکان؛ loc-waste هرگز در ارزش موجودی نمی‌آید.
	valueByLoc, err := s.locationValues(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		main := valueByLoc[out[i].ProductID]["loc-main"]
		quarantine := valueByLoc[out[i].ProductID]["loc-quarantine"]
		out[i].MainValue = main
		out[i].QuarantineValue = quarantine
	}
	return out, nil
}

// locationValues ارزش خالص هر (کالا، مکان) را برمی‌گرداند: مجموع ارزش
// میانگین موزون و لایه‌های باقی‌مانده منهای ارزش موقت کسری‌های باز همان مکان.
func (s *Service) locationValues(ctx context.Context) (map[string]map[string]int64, error) {
	result := map[string]map[string]int64{}
	add := func(productID, locationID string, delta int64) {
		if result[productID] == nil {
			result[productID] = map[string]int64{}
		}
		result[productID][locationID] += delta
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT product_id, stock_location_id, value_total FROM valuation_averages
		UNION ALL
		SELECT product_id, stock_location_id, remaining_value FROM valuation_layers`)
	if err != nil {
		return nil, fmt.Errorf("cannot read location values: %w", err)
	}
	for rows.Next() {
		var productID, locationID string
		var value int64
		if err := rows.Scan(&productID, &locationID, &value); err != nil {
			rows.Close()
			return nil, fmt.Errorf("cannot scan location value: %w", err)
		}
		add(productID, locationID, value)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	provRows, err := s.db.QueryContext(ctx, `
		SELECT ns.product_id, ns.stock_location_id,
		       COALESCE(SUM(ns.provisional_total
		           - COALESCE((SELECT SUM(ss.provisional_total) FROM valuation_settlements ss
		                        WHERE ss.shortfall_id = ns.id), 0)
		           - ns.returned_quantity * COALESCE(ns.provisional_unit_cost, 0)), 0)
		  FROM valuation_shortfalls ns
		 WHERE ns.status IN ('pending', 'partial')
		 GROUP BY ns.product_id, ns.stock_location_id`)
	if err != nil {
		return nil, fmt.Errorf("cannot read location provisional values: %w", err)
	}
	for provRows.Next() {
		var productID, locationID string
		var value int64
		if err := provRows.Scan(&productID, &locationID, &value); err != nil {
			provRows.Close()
			return nil, fmt.Errorf("cannot scan location provisional value: %w", err)
		}
		add(productID, locationID, -value)
	}
	if err := provRows.Err(); err != nil {
		provRows.Close()
		return nil, err
	}
	provRows.Close()
	return result, nil
}

// LowStock فقط کالاهایی را برمی‌گرداند که به حداقل موجودی رسیده‌اند.
func (s *Service) LowStock(ctx context.Context) ([]StockRow, error) {
	all, err := s.StockOnHand(ctx)
	if err != nil {
		return nil, err
	}
	low := []StockRow{}
	for _, r := range all {
		if r.BelowMin {
			low = append(low, r)
		}
	}
	return low, nil
}

// ExpiringRow کالای دارای تاریخ انقضا
type ExpiringRow struct {
	ProductID  string `json:"productId"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	ExpiryDate string `json:"expiryDate"`
	DaysLeft   int    `json:"daysLeft"`
	Expired    bool   `json:"expired"`
	Quantity   int64  `json:"quantity"`
	StockValue int64  `json:"stockValue"`
}

// ExpiringSoon کالاهای منقضی‌شده و کالاهایی که تا n روز آینده منقضی می‌شوند
// را برمی‌گرداند. کالاهای بدون موجودی (صفر) حذف می‌شوند تا فهرست کاربردی بماند.
func (s *Service) ExpiringSoon(ctx context.Context, days int) ([]ExpiringRow, error) {
	if days <= 0 {
		days = 7
	}
	// تاریخ کاری محلی است؛ استفاده از UTC در ساعات بامداد یک روز اختلاف می‌دهد.
	today := time.Now().In(time.Local)
	limit := today.AddDate(0, 0, days).Format("2006-01-02")
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.sku, p.name, p.expiry_date, p.cost_method,
		        COALESCE((SELECT SUM(sb.quantity_balance) FROM stock_balances sb WHERE sb.product_id = p.id), 0),
		        COALESCE((SELECT SUM(mav.value_total) FROM valuation_averages mav WHERE mav.product_id = p.id), 0),
		        COALESCE((SELECT SUM(cl.remaining_value) FROM valuation_layers cl
		                   WHERE cl.product_id = p.id AND cl.is_active = 1), 0)
		   FROM products p
		  WHERE p.expiry_date IS NOT NULL AND p.expiry_date <> ''
		    AND p.expiry_date <= ?
		    AND p.is_active = 1
		  ORDER BY p.expiry_date`, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot list expiring products: %w", err)
	}
	defer rows.Close()

	out := []ExpiringRow{}
	for rows.Next() {
		var r ExpiringRow
		var method string
		var avgValue, fifoValue int64
		if err := rows.Scan(&r.ProductID, &r.SKU, &r.Name, &r.ExpiryDate, &method,
			&r.Quantity, &avgValue, &fifoValue); err != nil {
			return nil, fmt.Errorf("cannot scan expiring product: %w", err)
		}
		// ارزش موجودی بر اساس روش بهای تمام‌شدهٔ کالا: میانگین موزون در
		// valuation_averages و FIFO در valuation_layers نگه داشته می‌شود.
		if method == "fifo" {
			r.StockValue = fifoValue
		} else {
			r.StockValue = avgValue
		}
		if r.Quantity <= 0 {
			continue
		}
		// تاریخ‌ها تاریخ کاری محلی‌اند؛ مقایسه باید در همان منطقه انجام شود.
		exp, err := time.ParseInLocation("2006-01-02", r.ExpiryDate, time.Local)
		if err != nil {
			continue
		}
		todayMid := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.Local)
		r.DaysLeft = int(exp.Sub(todayMid).Hours() / 24)
		r.Expired = r.DaysLeft < 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// accountNet مانده خالص (بدهکار − بستانکار) چند حساب را در بازه برمی‌گرداند.
func (s *Service) accountNet(ctx context.Context, from, to string, codes []string) (map[string]int64, error) {
	out := make(map[string]int64, len(codes))
	for _, c := range codes {
		out[c] = 0
	}
	// اسناد اختتامیه از صورت سود و زیان حذف می‌شوند؛ وگرنه پس از بستن دوره،
	// حساب‌های درآمد و هزینه صفر شده و گزارش نتیجه واقعی دوره را نشان نمی‌دهد.
	rows, err := s.db.QueryContext(ctx,
		`SELECT jl.account_code, COALESCE(SUM(jl.debit), 0), COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE je.status = 'posted'
		    AND je.source_event_type <> 'fiscal_period.closed'
		    AND je.financial_date >= ? AND je.financial_date <= ?
		  GROUP BY jl.account_code`, from, to)
	if err != nil {
		return nil, fmt.Errorf("cannot aggregate accounts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var debit, credit int64
		if err := rows.Scan(&code, &debit, &credit); err != nil {
			return nil, fmt.Errorf("cannot scan account aggregate: %w", err)
		}
		if _, ok := out[code]; ok {
			out[code] = debit - credit
		}
	}
	return out, rows.Err()
}

// SalesDaily خلاصه فروش روزانه (برای داشبورد)
// ZReport گزارش پایان روز (Z-Report) — خلاصه یک‌کلیکی روز برای صاحب فروشگاه
type ZReport struct {
	Date         string `json:"date"`
	SalesCount   int64  `json:"salesCount"`
	SalesTotal   int64  `json:"salesTotal"`   // جمع فاکتورهای فروش (با مالیات)
	CashReceived int64  `json:"cashReceived"` // بخش نقدی فروش روز
	CreditTotal  int64  `json:"creditTotal"`  // بخش نسیه فروش روز
	ReturnsCount int64  `json:"returnsCount"`
	ReturnsTotal int64  `json:"returnsTotal"`
	Revenue      int64  `json:"revenue"` // درآمد خالص (بدون مالیات، پس از برگشت)
	COGS         int64  `json:"cogs"`
	GrossProfit  int64  `json:"grossProfit"`
	Expenses     int64  `json:"expenses"`
	NetProfit    int64  `json:"netProfit"`
	CashBalance  int64  `json:"cashBalance"` // مانده صندوق‌ها در پایان روز
	LowStock     int64  `json:"lowStock"`    // تعداد کالاهای زیر حداقل موجودی
}

// DayClosing گزارش پایان روز را برای تاریخ داده‌شده می‌سازد.
// فقط گزارش‌خوانی است و هیچ اثری روی داده نمی‌گذارد.
func (s *Service) DayClosing(ctx context.Context, date string) (ZReport, error) {
	date, _ = normalizeRange(date, date)
	z := ZReport{Date: date}

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(total), 0), COALESCE(SUM(paid_total), 0),
		        COALESCE(SUM(due_total), 0)
		   FROM sales
		  WHERE document_status = 'posted' AND financial_date = ?`, date).
		Scan(&z.SalesCount, &z.SalesTotal, &z.CashReceived, &z.CreditTotal); err != nil {
		return ZReport{}, fmt.Errorf("cannot aggregate day sales: %w", err)
	}

	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(return_total), 0)
		   FROM sales_returns
		  WHERE document_status = 'posted' AND financial_date = ?`, date).
		Scan(&z.ReturnsCount, &z.ReturnsTotal); err != nil {
		return ZReport{}, fmt.Errorf("cannot aggregate day returns: %w", err)
	}

	// درآمد خالص و بهای تمام‌شده از دفتر کل همان روز
	balances, err := s.accountNet(ctx, date, date, []string{"4001", "4101", "5001"})
	if err != nil {
		return ZReport{}, err
	}
	z.Revenue = -balances["4001"] - balances["4101"]
	z.COGS = balances["5001"]
	z.GrossProfit = z.Revenue - z.COGS

	var expenses int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit), 0) - COALESCE(SUM(jl.credit), 0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		   JOIN accounts a ON a.code = jl.account_code
		  WHERE je.status = 'posted' AND je.financial_date = ?
		    AND a.account_type = 'expense' AND jl.account_code <> '5001'`,
		date).Scan(&expenses); err != nil {
		return ZReport{}, fmt.Errorf("cannot aggregate day expenses: %w", err)
	}
	z.Expenses = expenses
	z.NetProfit = z.GrossProfit - expenses

	if z.CashBalance, err = s.cashBalanceAsOf(ctx, date, false); err != nil {
		return ZReport{}, err
	}

	low, err := s.LowStock(ctx)
	if err != nil {
		return ZReport{}, err
	}
	z.LowStock = int64(len(low))
	return z, nil
}

// SalesDaily یک ردیف فروش روزانه
type SalesDaily struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
	Total int64  `json:"total"`
}

// ProductSales فروش خالص یک کالا در بازه
type ProductSales struct {
	ProductID    string `json:"productId"`
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	QuantitySold int64  `json:"quantitySold"` // در واحد پایه
	Revenue      int64  `json:"revenue"`
	Returns      int64  `json:"returns"`
	NetRevenue   int64  `json:"netRevenue"`
	COGS         int64  `json:"cogs"`
	GrossProfit  int64  `json:"grossProfit"`
	// Provisional یعنی بخشی از بهای این کالا هنوز موقت است (کسری حل‌نشده)
	Provisional bool `json:"provisional"`
	// Adjusted یعنی پس از فروش، تعدیل بهای تمام‌شده ثبت شده است؛ بهای اقلام
	// با دفتر کل اختلاف جزئی دارد و باید با گزارش سود و زیان تطبیق شود.
	Adjusted bool `json:"adjusted"`
}

// SalesByProduct فروش خالص را به تفکیک کالا برمی‌گرداند.
// درآمد از اقلام اسناد قطعی و برگشت‌ها از اقلام برگشت همان بازه محاسبه می‌شود؛
// بهای تمام‌شده خالص = بهای اقلام فروش − بهای بازیافتی از برگشت‌ها.
func (s *Service) SalesByProduct(ctx context.Context, from, to string) ([]ProductSales, error) {
	from, to = normalizeRange(from, to)
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.sku, p.name,
		        COALESCE(sold.qty, 0), COALESCE(sold.revenue, 0), COALESCE(sold.cost, 0),
		        COALESCE(ret.qty, 0), COALESCE(ret.amount, 0), COALESCE(ret.cost, 0),
		        COALESCE(sh.pending, 0), COALESCE(sh.settled, 0)
		   FROM products p
		   LEFT JOIN (
		        SELECT si.product_id,
		               SUM(si.quantity_base) AS qty,
		               SUM(si.line_total - COALESCE(si.line_tax, 0)) AS revenue,
		               SUM(COALESCE(si.cost_amount, 0)) AS cost
		          FROM sale_items si
		          JOIN sales s ON s.id = si.sale_id
		         WHERE s.document_status = 'posted'
		           AND s.financial_date >= ? AND s.financial_date <= ?
		         GROUP BY si.product_id
		   ) sold ON sold.product_id = p.id
		   LEFT JOIN (
		        SELECT sri.product_id,
		               SUM(sri.return_quantity) AS qty,
		               SUM(sri.return_amount - COALESCE(sri.return_tax, 0)) AS amount,
		               SUM(COALESCE(sri.recovered_cost, 0)) AS cost
		          FROM sales_return_items sri
		          JOIN sales_returns sr ON sr.id = sri.sales_return_id
		         WHERE sr.document_status = 'posted'
		           AND sr.financial_date >= ? AND sr.financial_date <= ?
		         GROUP BY sri.product_id
		   ) ret ON ret.product_id = p.id
		   LEFT JOIN (
		        SELECT product_id,
		               SUM(CASE WHEN status IN ('pending','partial') THEN 1 ELSE 0 END) AS pending,
		               SUM(CASE WHEN status = 'settled' THEN 1 ELSE 0 END) AS settled
		          FROM valuation_shortfalls
		         GROUP BY product_id
		   ) sh ON sh.product_id = p.id
		  WHERE sold.product_id IS NOT NULL OR ret.product_id IS NOT NULL
		  ORDER BY COALESCE(sold.revenue, 0) - COALESCE(ret.amount, 0) DESC`,
		from, to, from, to)
	if err != nil {
		return nil, fmt.Errorf("cannot build product sales report: %w", err)
	}
	defer rows.Close()

	out := []ProductSales{}
	for rows.Next() {
		var r ProductSales
		var soldCost, retQty, retCost int64
		var pendingShortfalls, settledShortfalls int64
		if err := rows.Scan(&r.ProductID, &r.SKU, &r.Name,
			&r.QuantitySold, &r.Revenue, &soldCost,
			&retQty, &r.Returns, &retCost,
			&pendingShortfalls, &settledShortfalls); err != nil {
			return nil, fmt.Errorf("cannot scan product sales row: %w", err)
		}
		r.COGS = soldCost - retCost
		r.NetRevenue = r.Revenue - r.Returns
		r.GrossProfit = r.NetRevenue - r.COGS
		r.Provisional = pendingShortfalls > 0
		r.Adjusted = settledShortfalls > 0
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// DailySales خلاصه فروش هر روز در بازه را برمی‌گرداند.
func (s *Service) DailySales(ctx context.Context, from, to string) ([]SalesDaily, error) {
	from, to = normalizeRange(from, to)
	rows, err := s.db.QueryContext(ctx,
		`SELECT financial_date, COUNT(*), COALESCE(SUM(total), 0)
		   FROM sales
		  WHERE document_status = 'posted' AND financial_date >= ? AND financial_date <= ?
		  GROUP BY financial_date
		  ORDER BY financial_date`, from, to)
	if err != nil {
		return nil, fmt.Errorf("cannot aggregate daily sales: %w", err)
	}
	defer rows.Close()
	out := []SalesDaily{}
	for rows.Next() {
		var d SalesDaily
		if err := rows.Scan(&d.Date, &d.Count, &d.Total); err != nil {
			return nil, fmt.Errorf("cannot scan daily sales: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ============================================================
// ترازنامه
// ============================================================

// BalanceSheetLine یک ردیف ترازنامه
type BalanceSheetLine struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
}

// BalanceSheet ترازنامه در تاریخ مشخص
type BalanceSheet struct {
	AsOf             string             `json:"asOf"`
	Assets           []BalanceSheetLine `json:"assets"`
	Liabilities      []BalanceSheetLine `json:"liabilities"`
	Equity           []BalanceSheetLine `json:"equity"`
	TotalAssets      int64              `json:"totalAssets"`
	TotalLiabilities int64              `json:"totalLiabilities"`
	TotalEquity      int64              `json:"totalEquity"`
	// سود (زیان) دوره جاری که هنوز بسته نشده و به حقوق مالکانه اضافه می‌شود
	CurrentProfit int64 `json:"currentProfit"`
	// آیا دارایی‌ها با بدهی‌ها + حقوق مالکانه برابر است
	Balanced bool `json:"balanced"`
}

// BalanceSheet محاسبه ترازنامه تا تاریخ asOf.
func (s *Service) BalanceSheet(ctx context.Context, asOf string) (BalanceSheet, error) {
	if asOf == "" {
		asOf = "9999-12-31"
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT a.code, a.name, a.account_type, a.nature,
		        COALESCE(SUM(jl.debit), 0), COALESCE(SUM(jl.credit), 0)
		   FROM accounts a
		   JOIN journal_lines jl ON jl.account_code = a.code
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE a.level >= 2
		    AND je.status = 'posted'
		    AND je.financial_date <= ?
		  GROUP BY a.code, a.name, a.account_type, a.nature
		  ORDER BY a.code`, asOf)
	if err != nil {
		return BalanceSheet{}, fmt.Errorf("cannot query balance sheet: %w", err)
	}
	defer rows.Close()

	bs := BalanceSheet{AsOf: asOf, Assets: []BalanceSheetLine{},
		Liabilities: []BalanceSheetLine{}, Equity: []BalanceSheetLine{}}
	var revenue, expenses int64

	for rows.Next() {
		var code, name, accountType, nature string
		var debit, credit int64
		if err := rows.Scan(&code, &name, &accountType, &nature, &debit, &credit); err != nil {
			return BalanceSheet{}, fmt.Errorf("cannot scan balance sheet row: %w", err)
		}
		switch accountType {
		case "asset":
			if amount := debit - credit; amount != 0 {
				bs.Assets = append(bs.Assets, BalanceSheetLine{code, name, amount})
				bs.TotalAssets += amount
			}
		case "liability":
			if amount := credit - debit; amount != 0 {
				bs.Liabilities = append(bs.Liabilities, BalanceSheetLine{code, name, amount})
				bs.TotalLiabilities += amount
			}
		case "equity":
			if amount := credit - debit; amount != 0 {
				bs.Equity = append(bs.Equity, BalanceSheetLine{code, name, amount})
				bs.TotalEquity += amount
			}
		case "revenue":
			revenue += credit - debit
		case "contra_revenue":
			revenue -= debit - credit
		case "cost", "expense":
			expenses += debit - credit
		}
	}
	if err := rows.Err(); err != nil {
		return BalanceSheet{}, fmt.Errorf("cannot iterate balance sheet: %w", err)
	}

	bs.CurrentProfit = revenue - expenses
	bs.Balanced = bs.TotalAssets == bs.TotalLiabilities+bs.TotalEquity+bs.CurrentProfit
	return bs, nil
}

// ============================================================
// گردش کالا (کارتکس)
// ============================================================

// StockMovementLine یک سطر گردش کالا
type StockMovementLine struct {
	Date           string `json:"date"`
	DocumentType   string `json:"documentType"`
	DocumentNo     string `json:"documentNo"`
	Location       string `json:"location"`
	Quantity       int64  `json:"quantity"`
	RunningBalance int64  `json:"runningBalance"`
	Reason         string `json:"reason,omitempty"`
}

// StockCardex گردش یک کالا در بازه
type StockCardex struct {
	ProductID  string              `json:"productId"`
	SKU        string              `json:"sku"`
	Name       string              `json:"name"`
	Unit       string              `json:"unit"`
	OpeningQty int64               `json:"openingQty"`
	Lines      []StockMovementLine `json:"lines"`
	ClosingQty int64               `json:"closingQty"`
	TotalIn    int64               `json:"totalIn"`
	TotalOut   int64               `json:"totalOut"`
}

// StockCardex گردش کالا را با مانده تجمعی برمی‌گرداند.
func (s *Service) StockCardex(ctx context.Context, productID, from, to string) (StockCardex, error) {
	var c StockCardex
	if err := s.db.QueryRowContext(ctx,
		`SELECT p.id, p.sku, p.name, COALESCE(u.name, '')
		   FROM products p LEFT JOIN units u ON u.id = p.base_unit_id
		  WHERE p.id = ?`, productID).Scan(&c.ProductID, &c.SKU, &c.Name, &c.Unit); err != nil {
		if err == sql.ErrNoRows {
			return StockCardex{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
				"کالا یافت نشد", productID)
		}
		return StockCardex{}, fmt.Errorf("cannot load product: %w", err)
	}
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}

	// مانده ابتدای بازه
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(sm.quantity_delta), 0)
		   FROM stock_movements sm
		   JOIN stock_documents sd ON sd.id = sm.stock_document_id
		  WHERE sm.product_id = ? AND sd.document_status = 'posted'
		    AND sd.financial_date < ?`, productID, from).Scan(&c.OpeningQty); err != nil {
		return StockCardex{}, fmt.Errorf("cannot compute opening balance: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT sd.financial_date, sd.document_type,
		        COALESCE(sa.document_no, pu.document_no, ''),
		        COALESCE(sl.name, ''), sm.quantity_delta, COALESCE(sd.reason, '')
		   FROM stock_movements sm
		   JOIN stock_documents sd ON sd.id = sm.stock_document_id
		   LEFT JOIN stock_locations sl ON sl.id = sm.stock_location_id
		   LEFT JOIN sales sa ON sa.id = sd.source_document_id AND sd.source_document_type = 'sale'
		   LEFT JOIN purchases pu ON pu.id = sd.source_document_id AND sd.source_document_type = 'purchase'
		  WHERE sm.product_id = ? AND sd.document_status = 'posted'
		    AND sd.financial_date >= ? AND sd.financial_date <= ?
		  ORDER BY sd.financial_date, sm.occurred_at, sm.sequence_no`, productID, from, to)
	if err != nil {
		return StockCardex{}, fmt.Errorf("cannot query stock movements: %w", err)
	}
	defer rows.Close()

	c.Lines = []StockMovementLine{}
	running := c.OpeningQty
	for rows.Next() {
		var line StockMovementLine
		if err := rows.Scan(&line.Date, &line.DocumentType, &line.DocumentNo,
			&line.Location, &line.Quantity, &line.Reason); err != nil {
			return StockCardex{}, fmt.Errorf("cannot scan movement: %w", err)
		}
		running += line.Quantity
		line.RunningBalance = running
		if line.Quantity > 0 {
			c.TotalIn += line.Quantity
		} else {
			c.TotalOut += -line.Quantity
		}
		c.Lines = append(c.Lines, line)
	}
	if err := rows.Err(); err != nil {
		return StockCardex{}, fmt.Errorf("cannot iterate movements: %w", err)
	}
	c.ClosingQty = running
	return c, nil
}

// ============================================================
// دفتر کل ریز یک حساب
// ============================================================

// LedgerLine یک سطر دفتر
type LedgerLine struct {
	Date        string `json:"date"`
	DocumentNo  string `json:"documentNo"`
	Description string `json:"description"`
	Debit       int64  `json:"debit"`
	Credit      int64  `json:"credit"`
	Balance     int64  `json:"balance"`
}

// AccountLedger دفتر یک حساب در بازه
type AccountLedger struct {
	Code           string       `json:"code"`
	Name           string       `json:"name"`
	Nature         string       `json:"nature"`
	OpeningBalance int64        `json:"openingBalance"`
	Lines          []LedgerLine `json:"lines"`
	TotalDebit     int64        `json:"totalDebit"`
	TotalCredit    int64        `json:"totalCredit"`
	ClosingBalance int64        `json:"closingBalance"`
}

// AccountLedger گردش یک حساب را با مانده تجمعی برمی‌گرداند.
func (s *Service) AccountLedger(ctx context.Context, code, from, to string) (AccountLedger, error) {
	var out AccountLedger
	if err := s.db.QueryRowContext(ctx,
		`SELECT code, name, nature FROM accounts WHERE code = ?`, code).
		Scan(&out.Code, &out.Name, &out.Nature); err != nil {
		if err == sql.ErrNoRows {
			return AccountLedger{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
				"حساب یافت نشد", code)
		}
		return AccountLedger{}, fmt.Errorf("cannot load account: %w", err)
	}
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}

	// مانده ابتدای بازه (خالص بدهکار − بستانکار)
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = ? AND je.status = 'posted' AND je.financial_date < ?`,
		code, from).Scan(&out.OpeningBalance); err != nil {
		return AccountLedger{}, fmt.Errorf("cannot compute opening balance: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT je.financial_date, COALESCE(je.document_no, ''),
		        COALESCE(jl.description, je.description, ''), jl.debit, jl.credit
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = ? AND je.status = 'posted'
		    AND je.financial_date >= ? AND je.financial_date <= ?
		  ORDER BY je.financial_date, je.created_at, jl.line_order`, code, from, to)
	if err != nil {
		return AccountLedger{}, fmt.Errorf("cannot query ledger: %w", err)
	}
	defer rows.Close()

	out.Lines = []LedgerLine{}
	balance := out.OpeningBalance
	for rows.Next() {
		var l LedgerLine
		if err := rows.Scan(&l.Date, &l.DocumentNo, &l.Description, &l.Debit, &l.Credit); err != nil {
			return AccountLedger{}, fmt.Errorf("cannot scan ledger line: %w", err)
		}
		balance += l.Debit - l.Credit
		l.Balance = balance
		out.TotalDebit += l.Debit
		out.TotalCredit += l.Credit
		out.Lines = append(out.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return AccountLedger{}, fmt.Errorf("cannot iterate ledger: %w", err)
	}
	out.ClosingBalance = balance
	return out, nil
}

// ============================================================
// سود به تفکیک دسته
// ============================================================

// CategoryProfit سود یک دسته در بازه
type CategoryProfit struct {
	CategoryID   string `json:"categoryId"`
	CategoryName string `json:"categoryName"`
	QuantitySold int64  `json:"quantitySold"`
	Revenue      int64  `json:"revenue"`
	COGS         int64  `json:"cogs"`
	GrossProfit  int64  `json:"grossProfit"`
}

// ProfitByCategory سود ناخالص را به تفکیک دسته کالا محاسبه می‌کند.
func (s *Service) ProfitByCategory(ctx context.Context, from, to string) ([]CategoryProfit, error) {
	from, to = normalizeRange(from, to)
	rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(c.id, ''), COALESCE(c.name, 'بدون دسته'),
		        COALESCE(SUM(si.quantity_base), 0) - COALESCE(SUM(ret.qty), 0),
		        COALESCE(SUM(si.line_total - COALESCE(si.line_tax, 0)), 0) - COALESCE(SUM(ret.amount), 0),
		        COALESCE(SUM(COALESCE(si.cost_amount, 0)), 0) - COALESCE(SUM(ret.cost), 0)
		   FROM sale_items si
		   JOIN sales s ON s.id = si.sale_id
		   JOIN products p ON p.id = si.product_id
		   LEFT JOIN categories c ON c.id = p.category_id
		   LEFT JOIN (
		        SELECT sri.original_sale_item_id AS sale_item_id,
		               SUM(sri.return_quantity) AS qty,
		               SUM(sri.return_amount - COALESCE(sri.return_tax, 0)) AS amount,
		               SUM(COALESCE(sri.recovered_cost, 0)) AS cost
		          FROM sales_return_items sri
		          JOIN sales_returns sr ON sr.id = sri.sales_return_id
		         WHERE sr.document_status = 'posted'
		           AND sr.financial_date >= ? AND sr.financial_date <= ?
		         GROUP BY sri.original_sale_item_id
		   ) ret ON ret.sale_item_id = si.id
		  WHERE s.document_status = 'posted'
		    AND s.financial_date >= ? AND s.financial_date <= ?
		  GROUP BY COALESCE(c.id, ''), COALESCE(c.name, 'بدون دسته')
		  ORDER BY (COALESCE(SUM(si.line_total - COALESCE(si.line_tax, 0)), 0) - COALESCE(SUM(ret.amount), 0)) DESC`,
		from, to, from, to)
	if err != nil {
		return nil, fmt.Errorf("cannot build category profit report: %w", err)
	}
	defer rows.Close()

	out := []CategoryProfit{}
	for rows.Next() {
		var r CategoryProfit
		if err := rows.Scan(&r.CategoryID, &r.CategoryName, &r.QuantitySold,
			&r.Revenue, &r.COGS); err != nil {
			return nil, fmt.Errorf("cannot scan category profit: %w", err)
		}
		r.GrossProfit = r.Revenue - r.COGS
		out = append(out, r)
	}
	return out, rows.Err()
}

// ============================================================
// مقایسه ماهانه (بر اساس ماه شمسی)
// ============================================================

// MonthRow فروش یک ماه شمسی
type MonthRow struct {
	Key         string `json:"key"`   // 1405/09
	Label       string `json:"label"` // آذر 1405
	Count       int64  `json:"count"`
	Revenue     int64  `json:"revenue"`
	COGS        int64  `json:"cogs"`
	GrossProfit int64  `json:"grossProfit"`
}

// MonthlySales فروش و سود را بر اساس ماه شمسی گروه‌بندی می‌کند.
func (s *Service) MonthlySales(ctx context.Context, from, to string) ([]MonthRow, error) {
	from, to = normalizeRange(from, to)
	// فروش و برگشت هر دو در فعالیت روزانه جمع می‌شوند تا درآمد خالص و بهای
	// خالص با صورت سود و زیان و گزارش کالا هم‌خوان باشد (پیش‌تر برگشت‌ها
	// نادیده گرفته می‌شد و سود ماه بیش از واقع نمایش داده می‌شد).
	rows, err := s.db.QueryContext(ctx,
		`SELECT activity.financial_date,
		        SUM(activity.sale_count),
		        SUM(activity.revenue),
		        SUM(activity.cogs)
		   FROM (
		        SELECT s.financial_date,
		               COUNT(DISTINCT s.id) AS sale_count,
		               SUM(si.line_total - COALESCE(si.line_tax, 0)) AS revenue,
		               SUM(COALESCE(si.cost_amount, 0)) AS cogs
		          FROM sales s
		          JOIN sale_items si ON si.sale_id = s.id
		         WHERE s.document_status = 'posted'
		           AND s.financial_date >= ? AND s.financial_date <= ?
		         GROUP BY s.financial_date
		        UNION ALL
		        SELECT sr.financial_date,
		               0 AS sale_count,
		               -SUM(sri.return_amount - COALESCE(sri.return_tax, 0)) AS revenue,
		               -SUM(COALESCE(sri.recovered_cost, 0)) AS cogs
		          FROM sales_returns sr
		          JOIN sales_return_items sri ON sri.sales_return_id = sr.id
		         WHERE sr.document_status = 'posted'
		           AND sr.financial_date >= ? AND sr.financial_date <= ?
		         GROUP BY sr.financial_date
		   ) activity
		  GROUP BY activity.financial_date
		  ORDER BY activity.financial_date`, from, to, from, to)
	if err != nil {
		return nil, fmt.Errorf("cannot query monthly sales: %w", err)
	}
	defer rows.Close()

	// جمع‌آوری روزانه و سپس گروه‌بندی بر اساس ماه شمسی
	byMonth := map[string]*MonthRow{}
	order := []string{}
	for rows.Next() {
		var date string
		var count, revenue, cogs int64
		if err := rows.Scan(&date, &count, &revenue, &cogs); err != nil {
			return nil, fmt.Errorf("cannot scan monthly sales: %w", err)
		}
		key, err := jalali.MonthKey(date)
		if err != nil {
			return nil, err
		}
		row, ok := byMonth[key]
		if !ok {
			label, lerr := jalali.MonthLabel(date)
			if lerr != nil {
				return nil, lerr
			}
			row = &MonthRow{Key: key, Label: label}
			byMonth[key] = row
			order = append(order, key)
		}
		row.Count += count
		row.Revenue += revenue
		row.COGS += cogs
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot iterate monthly sales: %w", err)
	}

	out := make([]MonthRow, 0, len(order))
	for _, key := range order {
		row := byMonth[key]
		row.GrossProfit = row.Revenue - row.COGS
		out = append(out, *row)
	}
	return out, nil
}
