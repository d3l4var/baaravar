package reporting_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestReorderPointOverridesMinStockThreshold(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده نقطه سفارش")
	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-ROP-1", Name: "کالای نقطه سفارش", BaseUnitID: "unit-piece",
		CostMethod: costing.MethodMovingAverage, MinStock: 5, ReorderPoint: 20,
		DefaultSupplierID: supplierID,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: p.ID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}

	low, err := reporting.New(db).LowStock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found *reporting.StockRow
	for i := range low {
		if low[i].ProductID == p.ID {
			found = &low[i]
		}
	}
	if found == nil {
		t.Fatalf("product with stock 10 and reorder point 20 must be low stock")
	}
	if found.MinStock != 5 || found.ReorderPoint != 20 || found.Threshold != 20 {
		t.Fatalf("threshold fields = min:%d reorder:%d threshold:%d, want 5/20/20",
			found.MinStock, found.ReorderPoint, found.Threshold)
	}

	suggestions, err := reporting.New(db).PurchaseSuggestions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sugg *reporting.PurchaseSuggestion
	for i := range suggestions {
		if suggestions[i].ProductID == p.ID {
			sugg = &suggestions[i]
		}
	}
	if sugg == nil {
		t.Fatal("product must appear in purchase suggestions")
	}
	// 2×20 − 10 = 30
	if sugg.Threshold != 20 || sugg.SuggestedQty != 30 {
		t.Fatalf("threshold/suggested = %d/%d, want 20/30", sugg.Threshold, sugg.SuggestedQty)
	}

	// با صفر شدن نقطهٔ سفارش، آستانه به حداقل موجودی (۵) برمی‌گردد و موجودی ۱۰ کافی است.
	if _, err := db.Exec(`UPDATE products SET reorder_point = 0 WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	low, err = reporting.New(db).LowStock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range low {
		if r.ProductID == p.ID {
			t.Fatalf("with reorder_point=0 and stock 10 >= min 5, product must not be low")
		}
	}
}
