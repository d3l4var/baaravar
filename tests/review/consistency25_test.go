package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-077: مالیات فروش با نرخ تنظیمات محاسبه و به حساب ۲۲۰۰ منتقل می‌شود
// و درآمد را متورم نمی‌کند.
func TestSaleTaxFromSettings(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV77", "کالا", "moving_average")

	// خرید پیش از فعال‌سازی مالیات تا فقط مالیات فروش در ۲۲۰۰ بماند
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۷۷"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
		t.Fatalf("cannot enable tax: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
		t.Fatalf("cannot set tax rate: %v", err)
	}

	res, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 10000}},
		PaidTotal:     21800,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	if res.Total != 21800 {
		t.Fatalf("total must include 9%% tax (21800), got %d", res.Total)
	}

	var revenue, taxPayable int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit), 0) - COALESCE(SUM(jl.debit), 0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '4001' AND je.status = 'posted'`).Scan(&revenue); err != nil {
		t.Fatalf("cannot read revenue: %v", err)
	}
	if revenue != 20000 {
		t.Fatalf("revenue must stay 20000 (tax excluded), got %d", revenue)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit), 0) - COALESCE(SUM(jl.debit), 0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '2200' AND je.status = 'posted'`).Scan(&taxPayable); err != nil {
		t.Fatalf("cannot read tax payable: %v", err)
	}
	if taxPayable != 1800 {
		t.Fatalf("tax payable must be 1800, got %d", taxPayable)
	}

	// ترازنامه باید متوازن بماند
	bs, err := reporting.New(db).BalanceSheet(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot read balance sheet: %v", err)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet must balance: assets=%d liab=%d equity=%d profit=%d",
			bs.TotalAssets, bs.TotalLiabilities, bs.TotalEquity, bs.CurrentProfit)
	}

	// خرید با مالیات: مالیات ورودی نباید بهای تمام‌شده انبار را بالا ببرد
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۷۷-ب"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase with tax: %v", err)
	}
	stock, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	var stockValue int64
	for _, row := range stock {
		stockValue += row.Value
	}
	var inv1301 int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1301' AND je.status='posted'`).Scan(&inv1301); err != nil {
		t.Fatalf("cannot read 1301: %v", err)
	}
	if stockValue != inv1301 {
		t.Fatalf("stock value (%d) must equal 1301 (%d): tax must not enter inventory", stockValue, inv1301)
	}
}

// REVIEW-078: هزینه جانبی خرید به بهای تمام‌شده اقلام سرشکن می‌شود و
// ارزش انبار با ۱۳۰۱ برابر می‌ماند.
func TestPurchaseLandedCostAllocation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	a := testsupport.CreateProduct(t, db, "SKU-RV78-A", "کالای الف", "moving_average")
	b := testsupport.CreateProduct(t, db, "SKU-RV78-B", "کالای ب", "moving_average")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۷۸"),
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{
			{ProductID: a, Quantity: 10, UnitPrice: 10000}, // ۱۰۰٬۰۰۰
			{ProductID: b, Quantity: 10, UnitPrice: 30000}, // ۳۰۰٬۰۰۰
		},
		LandedCost: 40000, // ۱۰٪ ارزش
	}); err != nil {
		t.Fatalf("cannot purchase with landed cost: %v", err)
	}

	var allocA, allocB int64
	if err := db.QueryRow(
		`SELECT COALESCE(landed_cost_allocated, 0) FROM purchase_items WHERE product_id = ?`, a).
		Scan(&allocA); err != nil {
		t.Fatalf("cannot read allocation A: %v", err)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(landed_cost_allocated, 0) FROM purchase_items WHERE product_id = ?`, b).
		Scan(&allocB); err != nil {
		t.Fatalf("cannot read allocation B: %v", err)
	}
	if allocA+allocB != 40000 {
		t.Fatalf("allocations must sum to 40000, got %d+%d", allocA, allocB)
	}
	if allocA != 10000 || allocB != 30000 {
		t.Fatalf("allocation must be proportional to value (10000/30000), got %d/%d", allocA, allocB)
	}

	// ارزش انبار (۱۳۰۱) باید شامل هزینه جانبی باشد: ۴۰۰٬۰۰۰ + ۴۰٬۰۰۰
	var inventoryValue int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(debit), 0) - COALESCE(SUM(credit), 0)
		   FROM journal_lines WHERE account_code = '1301'`).Scan(&inventoryValue); err != nil {
		t.Fatalf("cannot read 1301: %v", err)
	}
	if inventoryValue != 440000 {
		t.Fatalf("inventory must include landed cost (440000), got %d", inventoryValue)
	}
	stock, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	var stockValue int64
	for _, row := range stock {
		stockValue += row.Value
	}
	if stockValue != inventoryValue {
		t.Fatalf("stock valuation (%d) must equal 1301 (%d)", stockValue, inventoryValue)
	}
}

// REVIEW-079: صورت جریان نقدی با روش مستقیم، حرکت نقد را درست دسته‌بندی
// می‌کند و تغییر خالص با تفاضل مانده ابتدا/پایان دوره برابر است.
func TestCashFlowStatement(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV79", "کالا", "moving_average")
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۷۹")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۷۹")

	// تأمین صندوق ۱٬۰۰۰٬۰۰۰ (پیش‌دریافت مشتری → عملیاتی)
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 1000000,
		FinancialDate: testsupport.FinancialDate, Description: "آورده",
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	// خرید نقدی ۱۰۰٬۰۰۰ (خروج عملیاتی)
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
		PaidTotal: 100000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	// فروش نقدی ۴۰٬۰۰۰ (ورود عملیاتی)
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
		PaidTotal:     40000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	cf, err := reporting.New(db).CashFlow(ctx, "2000-01-01", "2100-01-01")
	if err != nil {
		t.Fatalf("cannot build cash flow: %v", err)
	}
	if cf.NetChange != cf.Operating+cf.Investing+cf.Financing {
		t.Fatalf("net change must equal sum of sections: %d != %d",
			cf.NetChange, cf.Operating+cf.Investing+cf.Financing)
	}
	if cf.ClosingCash-cf.OpeningCash != cf.NetChange {
		t.Fatalf("closing-opening (%d) must equal net change (%d)",
			cf.ClosingCash-cf.OpeningCash, cf.NetChange)
	}
	// دریافت بدون تخصیص = پیش‌دریافت مشتری (عملیاتی)، سپس خرید نقدی و فروش
	if cf.Operating != 940000 {
		t.Fatalf("operating cash flow must be 940000 (1000000 - 100000 + 40000), got %d", cf.Operating)
	}
	if cf.Financing != 0 {
		t.Fatalf("financing must be 0 (no capital event), got %d", cf.Financing)
	}
	if cf.ClosingCash != 940000 {
		t.Fatalf("closing cash must be 940000, got %d", cf.ClosingCash)
	}
}
