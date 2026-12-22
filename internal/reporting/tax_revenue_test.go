package reporting_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REP-001: product/category/monthly profit reports must exclude sales tax from
// revenue; gross profit must match the ledger-based P&L.
func TestProfitReportsExcludeSalesTax(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
		t.Fatalf("cannot enable tax: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
		t.Fatalf("cannot set tax rate: %v", err)
	}
	productID := testsupport.CreateProduct(t, db, "SKU-REP-TAX", "کالای گزارش", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	categoryID := testsupport.CreateCategory(t, db, "CAT-TAX", "دسته گزارش")
	if _, err := db.Exec(`UPDATE products SET category_id = ? WHERE id = ?`, categoryID, productID); err != nil {
		t.Fatalf("cannot set category: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
		PaidTotal:     327000,
	})
	if err != nil {
		t.Fatalf("sale failed: %v", err)
	}
	if sale.Total != 327000 {
		t.Fatalf("sale total = %d, want 327000 (300000 + 9%% tax)", sale.Total)
	}

	rep := reporting.New(db)
	byProduct, err := rep.SalesByProduct(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("SalesByProduct failed: %v", err)
	}
	if len(byProduct) != 1 {
		t.Fatalf("expected 1 product row, got %d", len(byProduct))
	}
	if byProduct[0].Revenue != 300000 {
		t.Fatalf("product revenue = %d, want 300000 (tax excluded)", byProduct[0].Revenue)
	}
	if byProduct[0].COGS != 240000 || byProduct[0].GrossProfit != 60000 {
		t.Fatalf("product cogs/gross = %d/%d, want 240000/60000", byProduct[0].COGS, byProduct[0].GrossProfit)
	}

	byCategory, err := rep.ProfitByCategory(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("ProfitByCategory failed: %v", err)
	}
	if len(byCategory) != 1 || byCategory[0].Revenue != 300000 || byCategory[0].GrossProfit != 60000 {
		t.Fatalf("category report wrong: %+v", byCategory)
	}

	monthly, err := rep.MonthlySales(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("MonthlySales failed: %v", err)
	}
	var monthRevenue, monthGross int64
	for _, m := range monthly {
		monthRevenue += m.Revenue
		monthGross += m.GrossProfit
	}
	if monthRevenue != 300000 || monthGross != 60000 {
		t.Fatalf("monthly revenue/gross = %d/%d, want 300000/60000", monthRevenue, monthGross)
	}

	// صورت سود و زیان مبتنی بر دفتر کل باید همان سود ناخالص را بدهد.
	pnl, err := rep.ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("ProfitAndLoss failed: %v", err)
	}
	if pnl.Revenue != 300000 || pnl.GrossProfit != 60000 {
		t.Fatalf("ledger P&L revenue/gross = %d/%d, want 300000/60000", pnl.Revenue, pnl.GrossProfit)
	}
}

// REP-002: tax on partial returns is stored per return item using the same
// cumulative allocation as the return operation, so net revenue stays exact
// even when tax does not divide evenly across returned quantities.
func TestReturnTaxAllocationKeepsNetRevenueExact(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REP-ROUND", "کالای گردکردن", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	// مالیات صریح ۱۰۰ ریال روی ۳ قلم (۱۰۰ بر ۳ بخش‌پذیر نیست)
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000, Tax: 100}},
		PaidTotal:     300100,
	})
	if err != nil {
		t.Fatalf("sale failed: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot find sale item: %v", err)
	}
	returnSvc := sales.New(db)
	for i := 0; i < 3; i++ {
		if _, err := returnSvc.Return(ctx, sales.ReturnRequest{
			IdempotencyKey: "rep-return-" + string(rune('a'+i)),
			SaleID:         sale.SaleID,
			FinancialDate:  testsupport.FinancialDate,
			Items:          []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
		}); err != nil {
			t.Fatalf("return %d failed: %v", i+1, err)
		}
	}
	var taxSum, amountSum int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(return_tax),0), COALESCE(SUM(return_amount),0) FROM sales_return_items`).
		Scan(&taxSum, &amountSum); err != nil {
		t.Fatalf("cannot sum return items: %v", err)
	}
	if taxSum != 100 || amountSum != 300100 {
		t.Fatalf("return totals = tax %d amount %d, want 100/300100", taxSum, amountSum)
	}
	byProduct, err := reporting.New(db).SalesByProduct(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("SalesByProduct failed: %v", err)
	}
	if len(byProduct) != 1 {
		t.Fatalf("expected 1 product row, got %d", len(byProduct))
	}
	if byProduct[0].Revenue != 300000 || byProduct[0].Returns != 300000 || byProduct[0].NetRevenue != 0 {
		t.Fatalf("after full return: revenue=%d returns=%d net=%d, want 300000/300000/0",
			byProduct[0].Revenue, byProduct[0].Returns, byProduct[0].NetRevenue)
	}
	if byProduct[0].GrossProfit != 0 {
		t.Fatalf("after full return gross profit = %d, want 0", byProduct[0].GrossProfit)
	}
}

// REP-003: monthly gross profit must recognize a return in the return's
// financial month, not leave the original sale's margin untouched.
func TestMonthlySalesReflectReturnsInReturnMonth(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
		t.Fatalf("cannot enable tax: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
		t.Fatalf("cannot set tax rate: %v", err)
	}
	productID := testsupport.CreateProduct(t, db, "SKU-MONTH-RETURN", "کالای برگشتی ماهانه", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: "2026-06-15",
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: "2026-06-15",
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
		PaidTotal:     327000,
	})
	if err != nil {
		t.Fatalf("sale failed: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot find sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: "2026-07-01",
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("return failed: %v", err)
	}

	monthly, err := reporting.New(db).MonthlySales(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("MonthlySales failed: %v", err)
	}
	byKey := make(map[string]reporting.MonthRow, len(monthly))
	for _, row := range monthly {
		byKey[row.Key] = row
	}
	if len(byKey) != 2 {
		t.Fatalf("expected sale and return in two distinct months, got %+v", monthly)
	}
	// 2026-06-15 belongs to 1405/03; 2026-07-01 belongs to 1405/04.
	saleMonth, ok := byKey["1405/03"]
	if !ok || saleMonth.Revenue != 300000 || saleMonth.COGS != 240000 || saleMonth.GrossProfit != 60000 || saleMonth.Count != 1 {
		t.Fatalf("sale month incorrect: %+v", saleMonth)
	}
	returnMonth, ok := byKey["1405/04"]
	if !ok || returnMonth.Revenue != -100000 || returnMonth.COGS != -80000 || returnMonth.GrossProfit != -20000 || returnMonth.Count != 0 {
		t.Fatalf("return month incorrect: %+v", returnMonth)
	}
}
