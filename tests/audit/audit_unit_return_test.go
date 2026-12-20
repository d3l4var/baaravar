package audit_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUDIT-015: returning a line sold/purchased in a non-base unit must move the
// base quantity (quantity_base), not the chosen-unit count. Returning 1 of 2
// 900-gram packages must restore/remove 900 grams, not 1 gram.
func TestSaleReturnInNonBaseUnitRestoresBaseQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-AUD-UNIT-S", Name: "شکر بسته‌ای فروش", BaseUnitID: "unit-gram",
		CostMethod: "moving_average", MinStock: 0,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	pkgRowID, err := products.New(db).AddUnit(ctx, p.ID, "unit-piece", 900, 1, nil, nil)
	if err != nil {
		t.Fatalf("cannot add package unit: %v", err)
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده واحد")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: p.ID, Quantity: 5000, UnitPrice: 100}},
		PaidTotal:     500000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{
			ProductID: p.ID, ProductUnitID: pkgRowID, Quantity: 2, UnitPrice: 150000,
		}},
		PaidTotal: 300000,
	})
	if err != nil {
		t.Fatalf("sale in package unit failed: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatal(err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		IdempotencyKey: "audit-unit-return-1",
		SaleID:         sale.SaleID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("sale return failed: %v", err)
	}

	// 5000 - 1800 + 900 = 4100 grams
	qty, _, err := costing.New(db).StockValue(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if qty != 4100 {
		t.Fatalf("stock quantity after returning 1 package = %d, want 4100 grams", qty)
	}
	assertCoreInvariants(t, db)
}

func TestPurchaseReturnInNonBaseUnitRemovesBaseQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-AUD-UNIT-P", Name: "شکر بسته‌ای خرید", BaseUnitID: "unit-gram",
		CostMethod: "moving_average", MinStock: 0,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	pkgRowID, err := products.New(db).AddUnit(ctx, p.ID, "unit-piece", 900, 1, nil, nil)
	if err != nil {
		t.Fatalf("cannot add package unit: %v", err)
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده واحد خرید")
	res, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{
			ProductID: p.ID, ProductUnitID: pkgRowID, Quantity: 2, UnitPrice: 150000,
		}},
	})
	if err != nil {
		t.Fatalf("purchase in package unit failed: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, res.PurchaseID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		IdempotencyKey: "audit-unit-preturn-1",
		PurchaseID:     res.PurchaseID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
	}); err != nil {
		t.Fatalf("purchase return failed: %v", err)
	}

	// 1800 - 900 = 900 grams
	qty, _, err := costing.New(db).StockValue(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if qty != 900 {
		t.Fatalf("stock quantity after returning 1 package = %d, want 900 grams", qty)
	}
	assertCoreInvariants(t, db)
}
