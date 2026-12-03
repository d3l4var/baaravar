package reporting_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestProfitAndLossAfterSaleAndReturn(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-R1", "شکر", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		PaidTotal:     800000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal:     500000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	rep := reporting.New(db)
	p, err := rep.ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot build P&L: %v", err)
	}
	if p.Revenue != 500000 {
		t.Fatalf("expected revenue 500000, got %d", p.Revenue)
	}
	if p.SalesReturns != 100000 {
		t.Fatalf("expected returns 100000, got %d", p.SalesReturns)
	}
	if p.NetRevenue != 400000 {
		t.Fatalf("expected net revenue 400000, got %d", p.NetRevenue)
	}
	if p.COGS != 320000 {
		t.Fatalf("expected net COGS 320000 (400000-80000), got %d", p.COGS)
	}
	if p.GrossProfit != 80000 {
		t.Fatalf("expected gross profit 80000, got %d", p.GrossProfit)
	}
	if p.HasProvisional {
		t.Fatal("expected no provisional cost")
	}
}

func TestTrialBalanceIsBalanced(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-R2", "برنج", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 50000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 70000}},
		PaidTotal:     140000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	rows, err := reporting.New(db).TrialBalance(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot build trial balance: %v", err)
	}
	var debit, credit int64
	for _, r := range rows {
		debit += r.Debit
		credit += r.Credit
	}
	if debit != credit {
		t.Fatalf("trial balance must be equal: %d != %d", debit, credit)
	}
	// خرید نسیه ۲۰۰٬۰۰۰ → پرداختنی ۲۱۰۱ بستانکار ۲۰۰٬۰۰۰
	var found bool
	for _, r := range rows {
		if r.Code == "2101" {
			found = true
			if r.Credit != 200000 {
				t.Fatalf("expected payable credit 200000, got %d", r.Credit)
			}
		}
	}
	if !found {
		t.Fatal("payable account 2101 missing from trial balance")
	}
}

func TestStockOnHandAndLowStock(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-R3", "ماست", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := db.Exec(`UPDATE products SET min_stock = 5 WHERE id = ?`, productID); err != nil {
		t.Fatalf("cannot set min stock: %v", err)
	}

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		PaidTotal:     800000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 6, UnitPrice: 100000}},
		PaidTotal:     600000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	rep := reporting.New(db)
	rows, err := rep.StockOnHand(ctx)
	if err != nil {
		t.Fatalf("cannot read stock on hand: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 product, got %d", len(rows))
	}
	if rows[0].Quantity != 4 || rows[0].Value != 320000 {
		t.Fatalf("expected 4 units worth 320000, got %d/%d", rows[0].Quantity, rows[0].Value)
	}
	if !rows[0].BelowMin {
		t.Fatal("expected product to be below minimum stock")
	}

	low, err := rep.LowStock(ctx)
	if err != nil {
		t.Fatalf("cannot read low stock: %v", err)
	}
	if len(low) != 1 {
		t.Fatalf("expected 1 low-stock product, got %d", len(low))
	}
}

// RPT-004: پس از بستن دوره، صورت سود و زیان نتیجه واقعی دوره را نشان می‌دهد
// (سند اختتامیه نباید گزارش را صفر کند).
func TestProfitAndLossAfterPeriodClose(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-R4", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal:     500000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	res, err := closing.New(db).Close(ctx, testsupport.PeriodID, "پایان دوره", "مدیر")
	if err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	if res.NetProfit != 100000 {
		t.Fatalf("expected net profit 100000, got %d", res.NetProfit)
	}

	p, err := reporting.New(db).ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot build P&L: %v", err)
	}
	if p.Revenue != 500000 || p.COGS != 400000 || p.GrossProfit != 100000 {
		t.Fatalf("P&L must ignore closing entries: %+v", p)
	}
}
