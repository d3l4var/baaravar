package reporting_test

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// reportingScenario یک فروشگاه کوچک با خرید، فروش نقدی/نسیه، برگشت، هزینه و
// کالاهای دارای تاریخ انقضا/زیر حداقل می‌سازد و اعداد مرجع را برمی‌گرداند.
type reportingScenario struct {
	rep        *reporting.Service
	p1, p2, p3 string
	catID      string
}

func buildReportingScenario(t *testing.T) reportingScenario {
	t.Helper()
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	catID := testsupport.CreateCategory(t, db, "REP-CAT", "خوراکی")
	p1 := testsupport.CreateProduct(t, db, "SKU-REP-1", "برنج", costing.MethodMovingAverage)
	p2 := testsupport.CreateProduct(t, db, "SKU-REP-2", "ماست", costing.MethodMovingAverage)
	p3 := testsupport.CreateProduct(t, db, "SKU-REP-3", "شیر", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده گزارش")
	customerID := testsupport.CreateCustomer(t, db, "مشتری گزارش")

	// p1 در دستهٔ خوراکی؛ p2 زیر حداقل و نزدیک انقضا؛ p3 منقضی‌شده
	if _, err := db.Exec(`UPDATE products SET category_id = ? WHERE id = ?`, catID, p1); err != nil {
		t.Fatalf("assign category: %v", err)
	}
	today := time.Now().In(time.Local)
	soon := today.AddDate(0, 0, 3).Format("2006-01-02")
	expired := today.AddDate(0, 0, -1).Format("2006-01-02")
	if _, err := db.Exec(`UPDATE products SET min_stock = 5, reorder_point = 8, expiry_date = ? WHERE id = ?`, soon, p2); err != nil {
		t.Fatalf("configure p2: %v", err)
	}
	if _, err := db.Exec(`UPDATE products SET expiry_date = ? WHERE id = ?`, expired, p3); err != nil {
		t.Fatalf("configure p3: %v", err)
	}

	pur := purchasing.New(db)
	for _, req := range []purchasing.PurchaseRequest{
		{SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: p1, Quantity: 10, UnitPrice: 80000}}, PaidTotal: 800000, CashAccountID: "bank-main"},
		{SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: p2, Quantity: 5, UnitPrice: 100000}}, PaidTotal: 500000, CashAccountID: "bank-main"},
		{SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: p3, Quantity: 2, UnitPrice: 50000}}, PaidTotal: 100000, CashAccountID: "bank-main"},
	} {
		if _, err := pur.Post(ctx, req); err != nil {
			t.Fatalf("purchase: %v", err)
		}
	}

	svc := sales.New(db)
	sale1, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate, CashAccountID: "cash-main", PaidTotal: 400000,
		Items: []sales.Item{{ProductID: p1, Quantity: 4, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("sale1: %v", err)
	}
	if _, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate, CashAccountID: "cash-main", PaidTotal: 120000,
		Items: []sales.Item{{ProductID: p2, Quantity: 1, UnitPrice: 120000}},
	}); err != nil {
		t.Fatalf("sale2: %v", err)
	}
	// فروش نسیه در روز بعد
	if _, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: "2026-06-16", CustomerID: customerID,
		Items: []sales.Item{{ProductID: p1, Quantity: 1, UnitPrice: 100000}},
	}); err != nil {
		t.Fatalf("credit sale: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale1.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("read sale item: %v", err)
	}
	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID: sale1.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("return: %v", err)
	}

	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "bank-main", Amount: 15000,
		FinancialDate: testsupport.FinancialDate, Description: "اجاره روز",
	}); err != nil {
		t.Fatalf("expense: %v", err)
	}
	return reportingScenario{rep: reporting.New(db), p1: p1, p2: p2, p3: p3, catID: catID}
}

func TestPurchaseSuggestions(t *testing.T) {
	sc := buildReportingScenario(t)
	rows, err := sc.rep.PurchaseSuggestions(context.Background())
	if err != nil {
		t.Fatalf("purchase suggestions: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("suggestions = %d, want 1 (only p2 under threshold): %+v", len(rows), rows)
	}
	r := rows[0]
	if r.ProductID != sc.p2 || r.OnHand != 4 || r.ReorderPoint != 8 || r.SuggestedQty != 12 {
		t.Fatalf("suggestion = %+v, want p2 onHand 4 reorder 8 suggested 12", r)
	}
	if r.LastPrice != 100000 {
		t.Fatalf("last price = %d, want 100000", r.LastPrice)
	}
}

func TestExpiringSoon(t *testing.T) {
	sc := buildReportingScenario(t)
	rows, err := sc.rep.ExpiringSoon(context.Background(), 7)
	if err != nil {
		t.Fatalf("expiring soon: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expiring rows = %d, want 2 (expired + soon): %+v", len(rows), rows)
	}
	// مرتب‌شده بر اساس تاریخ انقضا: منقضی (p3) اول
	if rows[0].ProductID != sc.p3 || !rows[0].Expired || rows[0].DaysLeft >= 0 || rows[0].Quantity != 2 || rows[0].StockValue != 100000 {
		t.Fatalf("expired row = %+v", rows[0])
	}
	if rows[1].ProductID != sc.p2 || rows[1].Expired || rows[1].DaysLeft != 3 || rows[1].Quantity != 4 || rows[1].StockValue != 400000 {
		t.Fatalf("soon row = %+v", rows[1])
	}
	// days<=0 پیش‌فرض ۷ روز
	rowsDefault, err := sc.rep.ExpiringSoon(context.Background(), 0)
	if err != nil || len(rowsDefault) != 2 {
		t.Fatalf("default days: rows=%d err=%v", len(rowsDefault), err)
	}
}

func TestDayClosing(t *testing.T) {
	sc := buildReportingScenario(t)
	ctx := context.Background()
	z, err := sc.rep.DayClosing(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("day closing: %v", err)
	}
	if z.SalesCount != 2 || z.SalesTotal != 520000 || z.CashReceived != 520000 || z.CreditTotal != 0 {
		t.Fatalf("sales aggregate = %+v", z)
	}
	if z.ReturnsCount != 1 || z.ReturnsTotal != 100000 {
		t.Fatalf("returns aggregate = %+v", z)
	}
	if z.Revenue != 420000 || z.COGS != 340000 || z.GrossProfit != 80000 {
		t.Fatalf("revenue/cogs/gross = %d/%d/%d, want 420000/340000/80000", z.Revenue, z.COGS, z.GrossProfit)
	}
	if z.Expenses != 15000 || z.NetProfit != 65000 {
		t.Fatalf("expenses/net = %d/%d, want 15000/65000", z.Expenses, z.NetProfit)
	}
	// صندوق: ۴۰۰۰۰۰ + ۱۲۰۰۰۰ − ۱۰۰۰۰۰ (بازپرداخت برگشت) = ۴۲۰۰۰۰؛ بانک: −۱۴۰۰۰۰۰ − ۱۵۰۰۰
	if z.CashBalance != -995000 {
		t.Fatalf("cash balance = %d, want -995000", z.CashBalance)
	}
	if z.LowStock != 1 {
		t.Fatalf("low stock = %d, want 1", z.LowStock)
	}

	// روز بعد فقط فروش نسیه
	z2, err := sc.rep.DayClosing(ctx, "2026-06-16")
	if err != nil {
		t.Fatalf("day closing next day: %v", err)
	}
	if z2.SalesCount != 1 || z2.SalesTotal != 100000 || z2.CashReceived != 0 || z2.CreditTotal != 100000 {
		t.Fatalf("next day sales = %+v", z2)
	}
	if z2.Revenue != 100000 || z2.COGS != 80000 || z2.GrossProfit != 20000 {
		t.Fatalf("next day revenue/cogs/gross = %d/%d/%d", z2.Revenue, z2.COGS, z2.GrossProfit)
	}
}

func TestSalesByProductAndDailySales(t *testing.T) {
	sc := buildReportingScenario(t)
	ctx := context.Background()
	rows, err := sc.rep.SalesByProduct(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("sales by product: %v", err)
	}
	byID := map[string]reporting.ProductSales{}
	for _, r := range rows {
		byID[r.ProductID] = r
	}
	p1 := byID[sc.p1]
	if p1.QuantitySold != 5 || p1.Revenue != 500000 || p1.Returns != 100000 || p1.NetRevenue != 400000 ||
		p1.COGS != 320000 || p1.GrossProfit != 80000 {
		t.Fatalf("p1 report = %+v", p1)
	}
	p2 := byID[sc.p2]
	if p2.QuantitySold != 1 || p2.Revenue != 120000 || p2.COGS != 100000 || p2.GrossProfit != 20000 {
		t.Fatalf("p2 report = %+v", p2)
	}

	daily, err := sc.rep.DailySales(ctx, "2026-06-01", "2026-06-30")
	if err != nil {
		t.Fatalf("daily sales: %v", err)
	}
	if len(daily) != 2 {
		t.Fatalf("daily rows = %d, want 2: %+v", len(daily), daily)
	}
	if daily[0].Date != testsupport.FinancialDate || daily[0].Count != 2 || daily[0].Total != 520000 {
		t.Fatalf("daily[0] = %+v", daily[0])
	}
	if daily[1].Date != "2026-06-16" || daily[1].Count != 1 || daily[1].Total != 100000 {
		t.Fatalf("daily[1] = %+v", daily[1])
	}
}

func TestBalanceSheetBalanced(t *testing.T) {
	sc := buildReportingScenario(t)
	ctx := context.Background()
	bs, err := sc.rep.BalanceSheet(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("balance sheet: %v", err)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet not balanced: assets=%d liab=%d equity=%d profit=%d (%+v)",
			bs.TotalAssets, bs.TotalLiabilities, bs.TotalEquity, bs.CurrentProfit, bs)
	}
	// دارایی: نقد −۹۹۵۰۰۰ + موجودی ۹۸۰۰۰۰ + مطالبات ۱۰۰۰۰۰ = ۸۵۰۰۰؛ سود دوره = ۸۵۰۰۰
	if bs.TotalAssets != 85000 || bs.CurrentProfit != 85000 {
		t.Fatalf("assets/profit = %d/%d, want 85000/85000", bs.TotalAssets, bs.CurrentProfit)
	}
	pnl, err := sc.rep.ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("pnl: %v", err)
	}
	if bs.CurrentProfit != pnl.NetProfit {
		t.Fatalf("balance sheet profit %d != P&L net profit %d", bs.CurrentProfit, pnl.NetProfit)
	}
	// تا تاریخ قبل از فروش‌ها: فقط خریدها → بدهی ۰ (همه نقدی) و دارایی = موجودی + نقد
	bsBefore, err := sc.rep.BalanceSheet(ctx, "2026-06-14")
	if err != nil {
		t.Fatalf("balance sheet before: %v", err)
	}
	if !bsBefore.Balanced || bsBefore.TotalAssets != 0 {
		t.Fatalf("before-sales balance sheet = %+v, want balanced with 0 assets", bsBefore)
	}
}

func TestStockCardex(t *testing.T) {
	sc := buildReportingScenario(t)
	ctx := context.Background()
	c, err := sc.rep.StockCardex(ctx, sc.p1, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cardex: %v", err)
	}
	if c.OpeningQty != 0 || c.TotalIn != 11 || c.TotalOut != 5 || c.ClosingQty != 6 {
		t.Fatalf("cardex totals = open:%d in:%d out:%d close:%d, want 0/11/5/6",
			c.OpeningQty, c.TotalIn, c.TotalOut, c.ClosingQty)
	}
	if len(c.Lines) != 4 {
		t.Fatalf("cardex lines = %d, want 4 (purchase, sale, return, credit sale): %+v", len(c.Lines), c.Lines)
	}
	if c.Lines[len(c.Lines)-1].RunningBalance != 6 {
		t.Fatalf("last running balance = %d, want 6", c.Lines[len(c.Lines)-1].RunningBalance)
	}
	// بازهٔ از روز بعد: مانده ابتدایی = خرید ۱۰ − فروش ۴ + برگشت ۱ = ۷
	c2, err := sc.rep.StockCardex(ctx, sc.p1, "2026-06-16", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cardex range: %v", err)
	}
	if c2.OpeningQty != 7 || c2.ClosingQty != 6 || c2.TotalIn != 0 || c2.TotalOut != 1 {
		t.Fatalf("cardex range = open:%d in:%d out:%d close:%d, want 7/0/1/6",
			c2.OpeningQty, c2.TotalIn, c2.TotalOut, c2.ClosingQty)
	}
	if _, err := sc.rep.StockCardex(ctx, "prd-missing", "", ""); err == nil {
		t.Fatal("cardex of missing product must fail")
	}
}

func TestAccountLedger(t *testing.T) {
	sc := buildReportingScenario(t)
	ctx := context.Background()
	led, err := sc.rep.AccountLedger(ctx, "4001", testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("account ledger: %v", err)
	}
	if led.TotalDebit != 0 || led.TotalCredit != 620000 || led.ClosingBalance != -620000 {
		t.Fatalf("ledger 4001 = debit:%d credit:%d closing:%d, want 0/620000/-620000",
			led.TotalDebit, led.TotalCredit, led.ClosingBalance)
	}
	if len(led.Lines) != 3 {
		t.Fatalf("ledger lines = %d, want 3", len(led.Lines))
	}
	if led.Lines[len(led.Lines)-1].Balance != -620000 {
		t.Fatalf("last running balance = %d, want -620000", led.Lines[len(led.Lines)-1].Balance)
	}
	if _, err := sc.rep.AccountLedger(ctx, "9999", "", ""); err == nil {
		t.Fatal("ledger of missing account must fail")
	}
}

func TestProfitByCategoryAndMonthlySales(t *testing.T) {
	sc := buildReportingScenario(t)
	ctx := context.Background()
	rows, err := sc.rep.ProfitByCategory(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("profit by category: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("category rows = %d, want 2: %+v", len(rows), rows)
	}
	var cat, uncategorized *reporting.CategoryProfit
	for i := range rows {
		if rows[i].CategoryID == sc.catID {
			cat = &rows[i]
		} else if rows[i].CategoryID == "" {
			uncategorized = &rows[i]
		}
	}
	if cat == nil || cat.QuantitySold != 4 || cat.Revenue != 400000 || cat.COGS != 320000 || cat.GrossProfit != 80000 {
		t.Fatalf("category profit = %+v", cat)
	}
	if uncategorized == nil || uncategorized.QuantitySold != 1 || uncategorized.Revenue != 120000 ||
		uncategorized.COGS != 100000 || uncategorized.GrossProfit != 20000 {
		t.Fatalf("uncategorized profit = %+v", uncategorized)
	}

	months, err := sc.rep.MonthlySales(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("monthly sales: %v", err)
	}
	if len(months) != 1 {
		t.Fatalf("month rows = %d, want 1: %+v", len(months), months)
	}
	m := months[0]
	// درآمد و بهای ماه خالص از برگشت‌ها است و با صورت سود و زیان برابر است.
	if m.Key != "1405/03" || m.Count != 3 || m.Revenue != 520000 || m.COGS != 420000 || m.GrossProfit != 100000 {
		t.Fatalf("month row = %+v, want 1405/03 count 3 revenue 520000 cogs 420000 gross 100000", m)
	}
	pnl, err := sc.rep.ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("pnl: %v", err)
	}
	if m.Revenue != pnl.NetRevenue || m.COGS != pnl.COGS || m.GrossProfit != pnl.GrossProfit {
		t.Fatalf("monthly vs P&L mismatch: month %d/%d/%d pnl %d/%d/%d",
			m.Revenue, m.COGS, m.GrossProfit, pnl.NetRevenue, pnl.COGS, pnl.GrossProfit)
	}
}
