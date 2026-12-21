package review_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// سند رویداد برای مستقیم آزمون موتور بهای تمام‌شده.
func recordCostEvent(t *testing.T, db *sql.DB, tx *sql.Tx, key string, et events.EventType, docType, docID string) string {
	t.Helper()
	res, err := events.Record(context.Background(), tx, events.BusinessEvent{
		EventType:        et,
		SourceDocumentID: docID,
		SourceDocType:    docType,
		OccurredAt:       time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC),
		FinancialDate:    testsupport.FinancialDate,
		FiscalPeriodID:   testsupport.PeriodID,
		IdempotencyKey:   key,
		ContentHash:      events.HashContent(key),
	})
	if err != nil {
		t.Fatalf("cannot record event %s: %v", key, err)
	}
	return res.EventID
}

func receiveCost(t *testing.T, db *sql.DB, e *costing.Engine, productID, docID string, qty, totalValue int64) costing.Settlement {
	t.Helper()
	var s costing.Settlement
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		ev := recordCostEvent(t, db, tx, "purchase.posted:"+docID, events.EventTypePurchasePosted, "purchase", docID)
		var err error
		s, err = e.Receive(context.Background(), tx, costing.Receipt{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			Quantity: qty, TotalValue: totalValue,
			SourceDocumentID: docID, SourceDocumentType: "purchase",
		})
		return err
	})
	return s
}

func issueCost(t *testing.T, db *sql.DB, e *costing.Engine, productID, docID string, qty int64) costing.Result {
	t.Helper()
	var r costing.Result
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		ev := recordCostEvent(t, db, tx, "sale.posted:"+docID, events.EventTypeSalePosted, "sale", docID)
		var err error
		r, err = e.Issue(context.Background(), tx, costing.IssueRequest{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			Quantity: qty, SourceDocumentID: docID, SourceDocumentType: "sale",
		})
		return err
	})
	return r
}

// AUD-025: تخصیص ارزش خرید میان چند کسری مستقل باید تجمعی باشد و هیچ ریالی
// از ارزش رسید از بین نرود.
func TestAUD025CumulativeShortfallAllocation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-AUD25", "کالای چندکسری", costing.MethodMovingAverage)

	// سه فروش مستقل روی موجودی صفر → سه کسری یک‌واحدی
	for i := 1; i <= 3; i++ {
		res := issueCost(t, db, e, productID, "sale-aud25-"+string(rune('0'+i)), 1)
		if !res.Provisional || res.ShortfallID == "" {
			t.Fatalf("issue %d must create a shortfall, got %+v", i, res)
		}
	}

	// رسید ۳ واحدی به ارزش کل ۱۰۰ ریال (تقسیم ناپذیر بر ۳)
	s := receiveCost(t, db, e, productID, "purchase-aud25", 3, 100)
	if s.SettledQuantity != 3 {
		t.Fatalf("expected 3 units settled, got %d", s.SettledQuantity)
	}
	if s.SettledValue != 100 {
		t.Fatalf("expected the full receipt value 100 to be allocated, got %d", s.SettledValue)
	}
	qty, value, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("expected zero stock after exact settlement, got qty=%d value=%d", qty, value)
	}
}

// AUD-028: تسویهٔ دقیق کسری در میانگین متحرک باید مقدار موجودی را به روز کند.
func TestAUD028ExactSettlementClearsMovingAverage(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-AUD28", "کالای تسویه دقیق", costing.MethodMovingAverage)

	receiveCost(t, db, e, productID, "p-aud28-1", 2, 100) // 2 واحد به ارزش 100 (نرخ 50)
	res := issueCost(t, db, e, productID, "s-aud28", 4)   // 2 کسری با نرخ موقت 50
	if !res.Provisional || res.ProvisionalAmount != 100 {
		t.Fatalf("expected provisional 100, got %+v", res)
	}

	// خرید دقیقاً ۲ واحد برابر کسری
	s := receiveCost(t, db, e, productID, "p-aud28-2", 2, 120)
	if s.SettledQuantity != 2 || s.Adjustment != 20 {
		t.Fatalf("expected settlement 2 with adjustment 20, got %+v", s)
	}
	qty, value, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("exact settlement must leave zero stock, got qty=%d value=%d", qty, value)
	}
}

// AUD-030: برگشت کامل کسری فروش باید کسری همان قلم را ببندد و از تسویهٔ
// دوباره در خرید بعدی جلوگیری کند.
func TestAUD030SaleReturnResolvesShortfall(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD30", "کالای برگشتی", costing.MethodMovingAverage)

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD30"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
		PaidTotal:     1200000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	if !sale.Provisional {
		t.Fatalf("expected sale to be provisional (shortfall 2), got %+v", sale)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	// برگشت کامل ۲ واحد کسری
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return shortfall units: %v", err)
	}

	var unresolved int
	if err := db.QueryRow(`SELECT COALESCE(SUM(shortfall_quantity - settled_quantity), 0)
		FROM negative_stock_shortfalls WHERE product_id = ? AND status IN ('pending','partial')`,
		productID).Scan(&unresolved); err != nil {
		t.Fatalf("cannot read open shortfalls: %v", err)
	}
	if unresolved != 0 {
		t.Fatalf("return must close the shortfall, %d units still open", unresolved)
	}

	invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
	if err != nil {
		t.Fatalf("cannot read inventory balance: %v", err)
	}
	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if invQty != 0 || qty != 0 || value != 0 {
		t.Fatalf("after returning all shortfall units stock must be zero: inventory=%d costingQty=%d value=%d", invQty, qty, value)
	}
	if ledger := balanceOf(t, db, "1301"); ledger != value {
		t.Fatalf("inventory ledger 1301 (%d) != stock value (%d)", ledger, value)
	}
	if cogs := balanceOf(t, db, "5001"); cogs != 800000 {
		t.Fatalf("COGS must be 800000 after returning 2 of 12, got %d", cogs)
	}

	// خرید بعدی نباید همان کسری را دوباره تسویه کند
	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD30 دوم"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 90000}},
	})
	if err != nil {
		t.Fatalf("cannot purchase after return: %v", err)
	}
	if purchase.CostAdjustment != 0 {
		t.Fatalf("purchase after return must not re-settle a closed shortfall, adjustment=%d", purchase.CostAdjustment)
	}
	qty, value, err = costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot re-read stock value: %v", err)
	}
	if qty != 2 || value != 180000 {
		t.Fatalf("expected 2 units worth 180000, got qty=%d value=%d", qty, value)
	}
	if ledger := balanceOf(t, db, "1301"); ledger != value {
		t.Fatalf("inventory ledger 1301 (%d) != stock value (%d)", ledger, value)
	}
}

// AUD-026: بهای موقت حل‌نشده در گزارش سود و زیان باید بر اساس مقدار تسویه‌نشده باشد.
func TestAUD026ProvisionalCostPartialSettlement(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-AUD26", "کالای بهای موقت", costing.MethodMovingAverage)

	receiveCost(t, db, e, productID, "p-aud26-1", 7, 700) // نرخ 100
	res := issueCost(t, db, e, productID, "s-aud26", 12)  // کسری 5، بهای موقت 500
	if res.ProvisionalAmount != 500 {
		t.Fatalf("expected provisional 500, got %+v", res)
	}
	// رسید ۲ واحدی کسری را جزئی تسویه می‌کند
	s := receiveCost(t, db, e, productID, "p-aud26-2", 2, 300)
	if s.SettledQuantity != 2 {
		t.Fatalf("expected 2 settled, got %+v", s)
	}

	pnl, err := reporting.New(db).ProfitAndLoss(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot compute PnL: %v", err)
	}
	if !pnl.HasProvisional {
		t.Fatal("expected provisional flag while shortfall remains open")
	}
	if pnl.ProvisionalCost != 300 {
		t.Fatalf("unresolved provisional cost must be 300 (3 remaining x 100), got %d", pnl.ProvisionalCost)
	}
}

// AUD-032: رکورد ارزش‌گذاری معلق باید با تسویهٔ کسری به وضعیت valued برسد.
func TestAUD032PendingValuationLifecycle(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-AUD32", "کالای بدون بها", costing.MethodMovingAverage)

	// فروش روی موجودی صفر → کسری بدون مبنای بها و رکورد pending_valuations
	res := issueCost(t, db, e, productID, "s-aud32", 2)
	if !res.Provisional {
		t.Fatalf("expected provisional shortfall, got %+v", res)
	}
	var before int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pending_valuations WHERE product_id = ? AND status = 'pending'`, productID).Scan(&before); err != nil {
		t.Fatalf("cannot count pending valuations: %v", err)
	}
	if before != 1 {
		t.Fatalf("expected 1 pending valuation, got %d", before)
	}

	receiveCost(t, db, e, productID, "p-aud32", 2, 10000)

	var status string
	var resolvedAt sql.NullInt64
	if err := db.QueryRow(
		`SELECT status, resolved_at FROM pending_valuations WHERE product_id = ? ORDER BY created_at LIMIT 1`,
		productID).Scan(&status, &resolvedAt); err != nil {
		t.Fatalf("cannot read pending valuation: %v", err)
	}
	if status != "valued" {
		t.Fatalf("pending valuation must become valued after settlement, got %q", status)
	}
	if !resolvedAt.Valid {
		t.Fatal("resolved_at must be set after settlement")
	}
	qty, value, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("expected zero stock after exact settlement, got qty=%d value=%d", qty, value)
	}
}

// AUD-021/024: غیرفعال‌کردن حساب نباید آن را از گزارش جریان نقدی و ماندهٔ
// تاریخی حذف کند.
func TestAUD021InactiveCashAccountStaysInReports(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)

	account, err := svc.CreateAccount(ctx, cash.AccountRequest{Name: "بانک AUD21", AccountType: "bank"})
	if err != nil {
		t.Fatalf("cannot create cash account: %v", err)
	}
	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: account.ID,
		ContactID:     testsupport.CreateCustomer(t, db, "مشتری AUD21"),
		Amount:        500000,
		FinancialDate: testsupport.FinancialDate,
		Description:   "دریافت AUD21",
	}); err != nil {
		t.Fatalf("cannot receive cash: %v", err)
	}
	if err := svc.DeactivateAccount(ctx, account.ID); err != nil {
		t.Fatalf("cannot deactivate account: %v", err)
	}

	cf, err := reporting.New(db).CashFlow(ctx, "2000-01-01", "2100-01-01")
	if err != nil {
		t.Fatalf("cannot compute cash flow: %v", err)
	}
	if cf.ClosingCash != 500000 {
		t.Fatalf("inactive account balance must stay in closing cash: got %d, want 500000", cf.ClosingCash)
	}
	if cf.NetChange != 500000 {
		t.Fatalf("inactive account movement must stay in cash flow: got net change %d, want 500000", cf.NetChange)
	}
	if ledger := balanceOf(t, db, account.Code); ledger != 500000 {
		t.Fatalf("ledger balance changed: got %d, want 500000", ledger)
	}
}

// AUD-030 (FIFO): برگشت کامل کسری در روش FIFO نیز باید کسری را ببندد و
// لایهٔ ارزشی اضافه نسازد.
func TestAUD030SaleReturnResolvesShortfallFIFO(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD30F", "کالای برگشتی FIFO", costing.MethodFIFO)

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD30F"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
		PaidTotal:     1200000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	if !sale.Provisional {
		t.Fatalf("expected provisional sale, got %+v", sale)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return shortfall units: %v", err)
	}
	var open int
	if err := db.QueryRow(`SELECT COUNT(*) FROM negative_stock_shortfalls
		WHERE product_id = ? AND status IN ('pending','partial')`, productID).Scan(&open); err != nil {
		t.Fatalf("cannot count open shortfalls: %v", err)
	}
	if open != 0 {
		t.Fatalf("return must close FIFO shortfall, %d still open", open)
	}
	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("after returning all shortfall units stock must be zero, got qty=%d value=%d", qty, value)
	}
	if ledger := balanceOf(t, db, "1301"); ledger != value {
		t.Fatalf("inventory ledger 1301 (%d) != stock value (%d)", ledger, value)
	}
	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD30F دوم"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 90000}},
	})
	if err != nil {
		t.Fatalf("cannot purchase after return: %v", err)
	}
	if purchase.CostAdjustment != 0 {
		t.Fatalf("purchase after return must not re-settle a closed shortfall, adjustment=%d", purchase.CostAdjustment)
	}
	qty, value, err = costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot re-read stock value: %v", err)
	}
	if qty != 2 || value != 180000 {
		t.Fatalf("expected 2 units worth 180000, got qty=%d value=%d", qty, value)
	}
	if ledger := balanceOf(t, db, "1301"); ledger != value {
		t.Fatalf("inventory ledger 1301 (%d) != stock value (%d)", ledger, value)
	}
}

// AUD-030 (جزئی): برگشت جزئی فقط بخشی از کسری همان قلم را رفع می‌کند و
// باقی‌مانده با خرید بعدی تسویه می‌شود.
func TestAUD030PartialReturnResolvesPartialShortfall(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD30P", "کالای برگشت جزئی", costing.MethodMovingAverage)

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD30P"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
		PaidTotal:     1200000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return one unit: %v", err)
	}
	var open int
	if err := db.QueryRow(`SELECT COALESCE(SUM(shortfall_quantity - settled_quantity - returned_quantity), 0)
		FROM negative_stock_shortfalls WHERE product_id = ? AND status IN ('pending','partial')`,
		productID).Scan(&open); err != nil {
		t.Fatalf("cannot read open shortfall quantity: %v", err)
	}
	if open != 1 {
		t.Fatalf("expected 1 unit of shortfall still open, got %d", open)
	}
	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != -1 || value != 0 {
		t.Fatalf("expected shortfall qty -1 with zero value, got qty=%d value=%d", qty, value)
	}

	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD30P دوم"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 90000}},
	})
	if err != nil {
		t.Fatalf("cannot purchase remaining unit: %v", err)
	}
	if purchase.CostAdjustment != 10000 {
		t.Fatalf("expected adjustment 10000 (90000 actual - 80000 provisional), got %d", purchase.CostAdjustment)
	}
	qty, value, err = costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot re-read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("expected zero stock after settling remainder, got qty=%d value=%d", qty, value)
	}
	if ledger := balanceOf(t, db, "1301"); ledger != value {
		t.Fatalf("inventory ledger 1301 (%d) != stock value (%d)", ledger, value)
	}
	if cogs := balanceOf(t, db, "5001"); cogs != 890000 {
		t.Fatalf("net COGS must be 890000 (10x80000 + 1x90000), got %d", cogs)
	}
}

// AUD-033: تخصیص ارزش لایهٔ FIFO در برداشت‌های متوالی باید کل ارزش لایه را
// دقیقاً حفظ کند، حتی وقتی unit_cost گردشده با کل ارزش برابر نیست.
func TestAUD033FIFOLayerResidualValuePreserved(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-AUD33", "کالای باقی‌مانده FIFO", costing.MethodFIFO)

	receiveCost(t, db, e, productID, "p-aud33", 3, 100)
	var total int64
	for i := 0; i < 3; i++ {
		res := issueCost(t, db, e, productID, "s-aud33-"+string(rune('a'+i)), 1)
		total += res.Amount
	}
	if total != 100 {
		t.Fatalf("three one-unit issues must consume the full layer value 100, got %d", total)
	}
	qty, value, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("expected empty stock, got qty=%d value=%d", qty, value)
	}
}
