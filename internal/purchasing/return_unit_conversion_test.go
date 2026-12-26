package purchasing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestPurchaseReturnUsesOriginalBaseUnitFactorAfterProductUnitChanges(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-PURCHASE-RETURN-CARTON", "کالای کارتن خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	var otherUnitID string
	if err := db.QueryRowContext(ctx,
		"SELECT id FROM units WHERE id <> (SELECT base_unit_id FROM products WHERE id = ?) ORDER BY name LIMIT 1",
		productID).Scan(&otherUnitID); err != nil {
		t.Fatalf("find carton unit: %v", err)
	}
	price := int64(12000)
	unitRowID, err := products.New(db).AddUnit(ctx, productID, otherUnitID, 12, 1, &price, &price)
	if err != nil {
		t.Fatalf("add 12-piece carton unit: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 24, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed base-unit stock: %v", err)
	}
	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, ProductUnitID: unitRowID, Quantity: 1, UnitPrice: 12000}},
	})
	if err != nil {
		t.Fatalf("post one-carton purchase: %v", err)
	}
	var purchaseItemID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM purchase_items WHERE purchase_id = ?", purchase.PurchaseID).Scan(&purchaseItemID); err != nil {
		t.Fatalf("load purchase item: %v", err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE product_units SET factor_numerator = 24 WHERE id = ?", unitRowID); err != nil {
		t.Fatalf("change current carton factor: %v", err)
	}
	if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.ReturnItem{{PurchaseItemID: purchaseItemID, Quantity: 1}},
	}); err != nil {
		t.Fatalf("return one carton: %v", err)
	}

	var onHand, returnedBase int64
	if err := db.QueryRowContext(ctx,
		"SELECT quantity_balance FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'",
		productID).Scan(&onHand); err != nil {
		t.Fatalf("read main stock: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT returned_quantity_base FROM purchase_items WHERE id = ?", purchaseItemID,
	).Scan(&returnedBase); err != nil {
		t.Fatalf("read returned base quantity: %v", err)
	}
	if onHand != 24 || returnedBase != 12 {
		t.Fatalf("one historical carton must remove 12 pieces: on_hand=%d returned_base=%d", onHand, returnedBase)
	}
}
