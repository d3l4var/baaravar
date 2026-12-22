package products_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestProductReorderPointCreateUpdateAndValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)

	if _, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-ROP-NEG", Name: "منفی", BaseUnitID: "unit-piece",
		CostMethod: "moving_average", ReorderPoint: -1,
	}); err == nil {
		t.Fatal("negative reorder point must be rejected")
	}

	p, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-ROP-2", Name: "کالای نقطه سفارش", BaseUnitID: "unit-piece",
		CostMethod: "moving_average", MinStock: 3, ReorderPoint: 15,
	})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	list, err := svc.List(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range list {
		if it.ID == p.ID {
			found = true
			if it.ReorderPoint != 15 {
				t.Fatalf("list reorderPoint = %d, want 15", it.ReorderPoint)
			}
		}
	}
	if !found {
		t.Fatal("product not in list")
	}
	d, err := svc.Detail(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.MinStock != 3 || d.ReorderPoint != 15 {
		t.Fatalf("detail min/reorder = %d/%d, want 3/15", d.MinStock, d.ReorderPoint)
	}
	newValue := int64(25)
	if err := svc.Update(ctx, p.ID, products.UpdateRequest{ReorderPoint: &newValue}); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	d, err = svc.Detail(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.ReorderPoint != 25 {
		t.Fatalf("detail reorderPoint after update = %d, want 25", d.ReorderPoint)
	}
	neg := int64(-2)
	if err := svc.Update(ctx, p.ID, products.UpdateRequest{ReorderPoint: &neg}); err == nil {
		t.Fatal("negative reorder point update must be rejected")
	}
}
