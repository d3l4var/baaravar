package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// پورت P0-0055: نقطهٔ سفارش آستانهٔ مستقل هشدار کمبود و پیشنهاد خرید است؛
// اگر صفر باشد حداقل موجودی مبنا می‌ماند.
func TestReorderPointThresholdOverridesMinStock(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده سفارش")

	create := func(sku string, minStock, reorderPoint int64) string {
		p, err := products.New(db).Create(ctx, products.CreateRequest{
			SKU: sku, Name: "کالای " + sku, BaseUnitID: "unit-piece",
			CostMethod: costing.MethodMovingAverage, MinStock: minStock, ReorderPoint: reorderPoint,
		})
		if err != nil {
			t.Fatalf("create product %s: %v", sku, err)
		}
		return p.ID
	}
	withReorder := create("SKU-RP-1", 3, 10)   // آستانه مؤثر = ۱۰
	withoutReorder := create("SKU-RP-2", 4, 0) // آستانه مؤثر = ۴
	lowerReorder := create("SKU-RP-3", 5, 2)   // نقطهٔ سفارش ≤ حداقل → آستانه = ۲

	for _, id := range []string{withReorder, withoutReorder, lowerReorder} {
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: id, Quantity: 5, UnitPrice: 100}},
		}); err != nil {
			t.Fatalf("purchase for %s: %v", id, err)
		}
	}

	rows, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("StockOnHand: %v", err)
	}
	byID := map[string]reporting.StockRow{}
	for _, r := range rows {
		byID[r.ProductID] = r
	}

	a := byID[withReorder]
	if a.Threshold != 10 || a.ReorderPoint != 10 || !a.BelowMin {
		t.Fatalf("reorder product: threshold=%d reorder=%d belowMin=%v, want 10/10/true (qty 5)",
			a.Threshold, a.ReorderPoint, a.BelowMin)
	}
	b := byID[withoutReorder]
	if b.Threshold != 4 || b.ReorderPoint != 0 || b.BelowMin {
		t.Fatalf("min-stock product: threshold=%d reorder=%d belowMin=%v, want 4/0/false (qty 5)",
			b.Threshold, b.ReorderPoint, b.BelowMin)
	}
	c := byID[lowerReorder]
	if c.Threshold != 2 || c.BelowMin {
		t.Fatalf("lower reorder product: threshold=%d belowMin=%v, want 2/false (qty 5)",
			c.Threshold, c.BelowMin)
	}

	low, err := reporting.New(db).LowStock(ctx)
	if err != nil {
		t.Fatalf("LowStock: %v", err)
	}
	if len(low) != 1 || low[0].ProductID != withReorder {
		t.Fatalf("LowStock = %d rows, want only the reorder-point product", len(low))
	}
	suggestions, err := reporting.New(db).PurchaseSuggestions(ctx)
	if err != nil {
		t.Fatalf("PurchaseSuggestions: %v", err)
	}
	if len(suggestions) != 1 || suggestions[0].Threshold != 10 || suggestions[0].SuggestedQty != 15 {
		t.Fatalf("suggestions = %+v, want one with threshold 10 and qty 15 (2*10-5)", suggestions)
	}

	// بروزرسانی نقطهٔ سفارش به صفر → آستانه به حداقل موجودی (۳) برمی‌گردد.
	zero := int64(0)
	if err := products.New(db).Update(ctx, withReorder, products.UpdateRequest{ReorderPoint: &zero}); err != nil {
		t.Fatalf("update reorder point: %v", err)
	}
	rows, err = reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("StockOnHand after update: %v", err)
	}
	for _, r := range rows {
		if r.ProductID == withReorder {
			if r.Threshold != 3 || r.ReorderPoint != 0 || r.BelowMin {
				t.Fatalf("after reset: threshold=%d reorder=%d belowMin=%v, want 3/0/false (qty 5)",
					r.Threshold, r.ReorderPoint, r.BelowMin)
			}
		}
	}
	detail, err := products.New(db).Detail(ctx, withReorder)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if detail.ReorderPoint != 0 || detail.MinStock != 3 {
		t.Fatalf("detail reorder/min = %d/%d, want 0/3", detail.ReorderPoint, detail.MinStock)
	}
}
