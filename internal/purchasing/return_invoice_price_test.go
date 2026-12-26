package purchasing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestPurchaseReturnReducesSupplierDebtAtOriginalInvoicePrice(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RETURN-INVOICE", "کالای برگشت خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 2000}},
	}); err != nil {
		t.Fatalf("seed high-cost purchase: %v", err)
	}
	target, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 1000}},
	})
	if err != nil {
		t.Fatalf("post target purchase: %v", err)
	}

	var itemID string
	if err := db.QueryRowContext(ctx,
		"SELECT id FROM purchase_items WHERE purchase_id = ?", target.PurchaseID,
	).Scan(&itemID); err != nil {
		t.Fatalf("load target purchase item: %v", err)
	}

	result, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID: target.PurchaseID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("return target purchase item: %v", err)
	}
	if result.ReturnTotal != 1000 {
		t.Fatalf("supplier return value must follow invoice price 1000, got %d", result.ReturnTotal)
	}
	if result.RemovedValue != 1500 {
		t.Fatalf("inventory removal should retain moving-average cost 1500, got %d", result.RemovedValue)
	}

	var payableBalance int64
	if err := db.QueryRowContext(ctx,
		"SELECT balance FROM payables WHERE source_document_id = ?", target.PurchaseID,
	).Scan(&payableBalance); err != nil {
		t.Fatalf("read supplier payable: %v", err)
	}
	if payableBalance != 0 {
		t.Fatalf("expected target supplier payable to be fully reduced by invoice value, got %d", payableBalance)
	}
}
