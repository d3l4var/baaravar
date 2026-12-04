// Package review — آزمون‌های بازبینی (دور دوازدهم): گزارش فروش به تفکیک کالا
package review_test

import (
	"context"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-041: گزارش کالا باید برگشت را از درآمد کم کند و سود خالص را درست بدهد.
func TestProductSalesReportWithReturn(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV41", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 50000}},
		PaidTotal: 500000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 4, UnitPrice: 80000}},
		PaidTotal:     320000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}
	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("return failed: %v", err)
	}

	rows, err := reporting.New(db).SalesByProduct(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot read report: %v", err)
	}
	var row *reporting.ProductSales
	for i := range rows {
		if rows[i].ProductID == productID {
			row = &rows[i]
		}
	}
	if row == nil {
		t.Fatal("product missing from report")
	}
	if row.Revenue != 320000 {
		t.Fatalf("expected revenue 320000, got %d", row.Revenue)
	}
	if row.Returns != 80000 {
		t.Fatalf("expected returns 80000, got %d", row.Returns)
	}
	if row.NetRevenue != 240000 {
		t.Fatalf("expected net revenue 240000, got %d", row.NetRevenue)
	}
	// بهای خالص: ۴ × ۵۰٬۰۰۰ − ۱ × ۵۰٬۰۰۰ = ۱۵۰٬۰۰۰
	if row.COGS != 150000 {
		t.Fatalf("expected net COGS 150000, got %d", row.COGS)
	}
	if row.GrossProfit != 90000 {
		t.Fatalf("expected gross profit 90000, got %d", row.GrossProfit)
	}
	if row.Provisional || row.Adjusted {
		t.Fatalf("row must be final, got provisional=%v adjusted=%v", row.Provisional, row.Adjusted)
	}
}

// REVIEW-042: فروش بدون موجودی، ردیف گزارش را «بهای موقت» علامت می‌زند.
func TestProductSalesFlagsProvisionalCost(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV42", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	// موجودی اولیه ۱ عدد با بهای معلوم، سپس فروش ۳ عدد → ۲ عدد کسری موقت
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 50000}},
		PaidTotal: 50000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 80000}},
		PaidTotal:     240000,
	}); err != nil {
		t.Fatalf("sale failed: %v", err)
	}

	rows, err := reporting.New(db).SalesByProduct(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot read report: %v", err)
	}
	var row *reporting.ProductSales
	for i := range rows {
		if rows[i].ProductID == productID {
			row = &rows[i]
		}
	}
	if row == nil {
		t.Fatal("product missing from report")
	}
	if !row.Provisional {
		t.Fatal("row with unsettled shortfall must be flagged provisional")
	}
}

// REVIEW-043: فروش کالای بدون هیچ مبنای بهایی باید خطای روشن بدهد.
func TestSaleWithoutCostBasisGivesClearError(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV43", "کالا", costing.MethodMovingAverage)

	_, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 30000}},
		PaidTotal:     30000,
	})
	if err == nil {
		t.Fatal("sale without cost basis must fail")
	}
	if !strings.Contains(err.Error(), "بهای تمام‌شده این کالا نامشخص است") {
		t.Fatalf("expected a clear cost-basis error, got: %v", err)
	}
}
