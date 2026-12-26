package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// گزارش‌های سود کالا/دسته/ماهانه نباید مالیات خروجی فروش را درآمد حساب کنند و
// مالیات برگشت‌ها هم باید از مبلغ برگشت کسر شود (پورت P0-0050 / Migration 0049).
func TestReportsExcludeSalesTaxFromRevenue(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-TAX-REV", "کالای مالیاتی", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری مالیاتی")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده مالیاتی")

	for _, stmt := range []string{
		`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`,
		`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("enable tax: %v", err)
		}
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	// فروش ۱۰ × ۱۰٬۰۰۰ + ۹٪ مالیات = ۱۰۹٬۰۰۰ (درآمد واقعی ۱۰۰٬۰۰۰)
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	})
	if err != nil {
		t.Fatalf("sale: %v", err)
	}
	var saleItemID string
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 5, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("return: %v", err)
	}

	var returnTax, returnAmount int64
	if err := db.QueryRowContext(ctx,
		`SELECT return_tax, return_amount FROM sales_return_items LIMIT 1`).
		Scan(&returnTax, &returnAmount); err != nil {
		t.Fatalf("read return item: %v", err)
	}
	if returnTax != 4500 || returnAmount != 54500 {
		t.Fatalf("return item tax/amount = %d/%d, want 4500/54500", returnTax, returnAmount)
	}

	rep := reporting.New(db)
	products, err := rep.SalesByProduct(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("SalesByProduct: %v", err)
	}
	var found bool
	for _, p := range products {
		if p.ProductID != productID {
			continue
		}
		found = true
		if p.Revenue != 100000 || p.Returns != 50000 || p.NetRevenue != 50000 {
			t.Fatalf("product report revenue/returns/net = %d/%d/%d, want 100000/50000/50000",
				p.Revenue, p.Returns, p.NetRevenue)
		}
	}
	if !found {
		t.Fatal("product row missing from SalesByProduct")
	}

	cats, err := rep.ProfitByCategory(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("ProfitByCategory: %v", err)
	}
	var catRevenue int64
	for _, c := range cats {
		catRevenue += c.Revenue
	}
	if catRevenue != 50000 {
		t.Fatalf("category report revenue = %d, want 50000 (tax-exclusive)", catRevenue)
	}

	months, err := rep.MonthlySales(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("MonthlySales: %v", err)
	}
	// درآمد ماهانه خالص از برگشت‌ها و بدون مالیات است تا با صورت سود و زیان
	// هم‌خوان باشد؛ پیش‌تر برگشت‌ها کسر نمی‌شد و سود ماه بیش از واقع بود.
	var monthRevenue, monthCOGS int64
	for _, m := range months {
		monthRevenue += m.Revenue
		monthCOGS += m.COGS
	}
	if monthRevenue != 50000 {
		t.Fatalf("monthly sales revenue = %d, want 50000 (net of returns, tax-exclusive)", monthRevenue)
	}
	if monthCOGS != 50000 {
		t.Fatalf("monthly COGS = %d, want 50000 (net of recovered return cost)", monthCOGS)
	}

	pnl, err := rep.ProfitAndLoss(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("ProfitAndLoss: %v", err)
	}
	if pnl.NetRevenue != 50000 {
		t.Fatalf("PnL net revenue = %d, want 50000 (GL revenue net of tax and returns)", pnl.NetRevenue)
	}
}
