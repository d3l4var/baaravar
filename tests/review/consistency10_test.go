// Package review — آزمون‌های بازبینی (دور دهم): برگشت به تأمین‌کننده
package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-038: برگشت خرید باید موجودی، بدهی تأمین‌کننده و حساب ۱۳۰۱ را
// هم‌زمان و هم‌ارزش کاهش دهد.
func TestPurchaseReturnKeepsInvariants(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV38", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{
			ProductID: productID, Quantity: 10, UnitPrice: 100000,
		}},
		PaidTotal: 0, // نسیه
	})
	if err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).
		Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}

	res, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID:    purchase.PurchaseID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 3}},
	})
	if err != nil {
		t.Fatalf("return failed: %v", err)
	}
	if res.ReturnTotal != 300000 {
		t.Fatalf("expected return total 300000, got %d", res.ReturnTotal)
	}
	if res.RemovedValue != 300000 {
		t.Fatalf("expected removed value 300000, got %d", res.RemovedValue)
	}

	// موجودی: ۱۰ − ۳ = ۷
	var qty int64
	if err := db.QueryRow(
		`SELECT quantity_balance FROM stock_balances
		  WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 7 {
		t.Fatalf("expected stock 7, got %d", qty)
	}

	// ارزش انبار == مانده ۱۳۰۱
	_, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	var ledger int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(debit),0)-COALESCE(SUM(credit),0) FROM journal_lines WHERE account_code='1301'`).
		Scan(&ledger); err != nil {
		t.Fatalf("cannot read ledger: %v", err)
	}
	if value != ledger || value != 700000 {
		t.Fatalf("stock value %d, ledger %d (expected both 700000)", value, ledger)
	}

	// بدهی تأمین‌کننده: ۱٬۰۰۰٬۰۰۰ − ۳۰۰٬۰۰۰ = ۷۰۰٬۰۰۰
	var payable int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(balance),0) FROM payables WHERE contact_id = ?`, supplierID).Scan(&payable); err != nil {
		t.Fatalf("cannot read payable: %v", err)
	}
	if payable != 700000 {
		t.Fatalf("expected payable 700000, got %d", payable)
	}

	// برگشت بیش از باقی‌مانده رد می‌شود
	if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID:    purchase.PurchaseID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 8}},
	}); err == nil {
		t.Fatal("returning more than remaining quantity must fail")
	}
}
