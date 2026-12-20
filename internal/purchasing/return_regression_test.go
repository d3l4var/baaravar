package purchasing_test

import (
	"context"
	"database/sql"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestPurchaseReturnDuplicateItemCannotExceedOriginalQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PRET-DUP", "کالای برگشتی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده تست")
	svc := purchasing.New(db)

	purchase, err := svc.Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 100000}},
		PaidTotal:     1000000,
	})
	if err != nil {
		t.Fatalf("cannot post purchase: %v", err)
	}

	var itemID string
	if err := db.QueryRow(
		`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID,
	).Scan(&itemID); err != nil {
		t.Fatalf("cannot load purchase item: %v", err)
	}

	_, err = svc.Return(context.Background(), purchasing.ReturnRequest{
		PurchaseID:    purchase.PurchaseID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.ReturnItem{
			{PurchaseItemID: itemID, Quantity: 6},
			{PurchaseItemID: itemID, Quantity: 6},
		},
	})
	if err == nil {
		t.Fatal("expected duplicate purchase item quantity to be rejected")
	}
	if !domainerrors.Is(err, domainerrors.CodeReturnExceedsOrig) {
		t.Fatalf("expected return_exceeds_original, got %v", err)
	}

	var returned int64
	if err := db.QueryRow(
		`SELECT returned_quantity FROM purchase_items WHERE id = ?`, itemID,
	).Scan(&returned); err != nil {
		t.Fatalf("cannot read returned quantity: %v", err)
	}
	if returned != 0 {
		t.Fatalf("failed return must rollback; expected returned quantity 0, got %d", returned)
	}

	var returnCount int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM purchase_returns WHERE original_purchase_id = ?`, purchase.PurchaseID,
	).Scan(&returnCount); err != nil {
		t.Fatalf("cannot count purchase returns: %v", err)
	}
	if returnCount != 0 {
		t.Fatalf("failed return must not persist a return document, got %d", returnCount)
	}

	var stock int64
	stock, err = inventoryStock(db, productID)
	if err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if stock != 10 {
		t.Fatalf("failed return must preserve stock 10, got %d", stock)
	}
}

func inventoryStock(db *sql.DB, productID string) (int64, error) {
	return inventory.New().Balance(context.Background(), db, productID, testsupport.LocationID)
}
