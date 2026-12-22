package purchasing_test

import (
	"context"
	"database/sql"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/purchasing"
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

	stock, err := inventoryStock(db, productID)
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

func TestPurchaseReturnPersistsOriginalDiscountedTaxAllocation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-PRET-TAX-DISC", "کالای برگشت با تخفیف", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده مالیاتی")
	svc := purchasing.New(db)
	purchase, err := svc.Post(ctx, purchasing.PurchaseRequest{
		SupplierID:           supplierID,
		FinancialDate:        testsupport.FinancialDate,
		InvoiceDiscountTotal: 3,
		Items: []purchasing.Item{
			{ProductID: productID, Quantity: 3, UnitPrice: 100, Tax: 103},
		},
	})
	if err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	var itemID string
	if err := db.QueryRow(
		`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID,
	).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	var lineTax, lineTotal int64
	if err := db.QueryRow(
		`SELECT line_tax, line_total FROM purchase_items WHERE id = ?`, itemID,
	).Scan(&lineTax, &lineTotal); err != nil {
		t.Fatal(err)
	}
	if lineTax != 101 || lineTotal != 398 || purchase.Total != 398 {
		t.Fatalf("discounted source line tax/total = %d/%d invoice=%d, want 101/398/398",
			lineTax, lineTotal, purchase.Total)
	}

	for i := 0; i < 3; i++ {
		_, err := svc.Return(ctx, purchasing.ReturnRequest{
			PurchaseID:     purchase.PurchaseID,
			FinancialDate:  testsupport.FinancialDate,
			IdempotencyKey: "purchase-discount-return-" + string(rune('a'+i)),
			Items: []purchasing.ReturnItem{
				{PurchaseItemID: itemID, Quantity: 1},
			},
		})
		if err != nil {
			t.Fatalf("partial purchase return %d failed: %v", i+1, err)
		}
	}
	var returnedTax, returnedAmount int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(return_tax), 0), COALESCE(SUM(return_amount), 0)
		   FROM purchase_return_items WHERE original_purchase_item_id = ?`, itemID,
	).Scan(&returnedTax, &returnedAmount); err != nil {
		t.Fatal(err)
	}
	if returnedTax != 101 || returnedAmount != 398 {
		t.Fatalf("purchase partial returns reversed tax/amount %d/%d, want 101/398",
			returnedTax, returnedAmount)
	}
}
