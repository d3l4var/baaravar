package purchasing_test

import (
	"context"
	"database/sql"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func purchaseCounts(t *testing.T, db *sql.DB) (purchases, events, entries, movements int) {
	t.Helper()
	pairs := []struct {
		sql  string
		dest *int
	}{
		{`SELECT COUNT(*) FROM purchases`, &purchases},
		{`SELECT COUNT(*) FROM business_events`, &events},
		{`SELECT COUNT(*) FROM journal_entries`, &entries},
		{`SELECT COUNT(*) FROM stock_movements`, &movements},
	}
	for _, p := range pairs {
		if err := db.QueryRow(p.sql).Scan(p.dest); err != nil {
			t.Fatalf("cannot count (%s): %v", p.sql, err)
		}
	}
	return
}

// PUR-IDMP-001: retrying the same purchase request replays the result with one effect.
func TestPostPurchaseIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PI1", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)
	req := purchasing.PurchaseRequest{
		IdempotencyKey: "purchase-post-001",
		SupplierID:     supplierID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		PaidTotal:      800000,
	}

	beforeP, beforeE, beforeJ, beforeM := purchaseCounts(t, db)
	first, err := svc.Post(context.Background(), req)
	if err != nil {
		t.Fatalf("first purchase failed: %v", err)
	}
	second, err := svc.Post(context.Background(), req)
	if err != nil {
		t.Fatalf("purchase replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return original result: first=%+v second=%+v", first, second)
	}
	afterP, afterE, afterJ, afterM := purchaseCounts(t, db)
	if afterP != beforeP+1 || afterE != beforeE+1 || afterJ != beforeJ+2 || afterM != beforeM+1 {
		t.Fatalf("purchase replay must not duplicate rows: before=%d/%d/%d/%d after=%d/%d/%d/%d",
			beforeP, beforeE, beforeJ, beforeM, afterP, afterE, afterJ, afterM)
	}
	if got := stockOf(t, db, productID); got != 10 {
		t.Fatalf("stock must increase once: expected 10, got %d", got)
	}
	if got := balanceOf(t, db, "1301"); got != 800000 {
		t.Fatalf("inventory must be 800000 once, got %d", got)
	}
}

// PUR-IDMP-002: reusing a purchase key with a different payload must conflict.
func TestPostPurchaseIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PI2", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)
	req := purchasing.PurchaseRequest{
		IdempotencyKey: "purchase-post-conflict-001",
		SupplierID:     supplierID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 80000}},
		PaidTotal:      400000,
	}
	if _, err := svc.Post(context.Background(), req); err != nil {
		t.Fatalf("first purchase failed: %v", err)
	}
	req.Items[0].Quantity = 7
	req.PaidTotal = 560000
	_, err := svc.Post(context.Background(), req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	if got := stockOf(t, db, productID); got != 5 {
		t.Fatalf("conflict must not change stock: expected 5, got %d", got)
	}
}

// PUR-IDMP-003: replaying a draft posting returns the original result and posts once.
func TestPostPurchaseDraftIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PI3", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)
	purchaseID, _, err := svc.CreateDraft(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 80000}},
		PaidTotal:     320000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	_, _, beforeJ, beforeM := purchaseCounts(t, db)

	first, err := svc.PostDraft(context.Background(), purchaseID, "purchase-post-draft-001")
	if err != nil {
		t.Fatalf("first post draft failed: %v", err)
	}
	second, err := svc.PostDraft(context.Background(), purchaseID, "purchase-post-draft-001")
	if err != nil {
		t.Fatalf("post draft replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return original result: first=%+v second=%+v", first, second)
	}
	_, _, afterJ, afterM := purchaseCounts(t, db)
	if afterJ != beforeJ+2 || afterM != beforeM+1 {
		t.Fatalf("post draft replay must post once: before=%d/%d after=%d/%d", beforeJ, beforeM, afterJ, afterM)
	}
	if got := stockOf(t, db, productID); got != 4 {
		t.Fatalf("stock must increase once: expected 4, got %d", got)
	}
}

// PUR-IDMP-004: reusing a post-draft key for another draft must conflict.
func TestPostPurchaseDraftIdempotencyRejectsChangedDocument(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PI4", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)
	newDraft := func() string {
		id, _, err := svc.CreateDraft(context.Background(), purchasing.PurchaseRequest{
			SupplierID:    supplierID,
			FinancialDate: testsupport.FinancialDate,
			Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 80000}},
			PaidTotal:     80000,
		})
		if err != nil {
			t.Fatalf("cannot create draft: %v", err)
		}
		return id
	}
	d1, d2 := newDraft(), newDraft()
	if _, err := svc.PostDraft(context.Background(), d1, "purchase-post-draft-conflict-001"); err != nil {
		t.Fatalf("first post draft failed: %v", err)
	}
	_, err := svc.PostDraft(context.Background(), d2, "purchase-post-draft-conflict-001")
	if err == nil {
		t.Fatal("expected conflict when reusing key for another draft")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	var status string
	if err := db.QueryRow(`SELECT invoice_status FROM purchases WHERE id = ?`, d2).Scan(&status); err != nil {
		t.Fatalf("cannot read status: %v", err)
	}
	if status != "draft" {
		t.Fatalf("conflicting post must leave draft untouched, got %s", status)
	}
}

// PUR-IDMP-005: replaying a purchase return returns the original result and removes stock once.
func TestReturnPurchaseIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PI5", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)
	purchase, err := svc.Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		PaidTotal:     800000,
	})
	if err != nil {
		t.Fatalf("cannot post purchase: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read purchase item: %v", err)
	}
	req := purchasing.ReturnRequest{
		IdempotencyKey: "purchase-return-001",
		PurchaseID:     purchase.PurchaseID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 3}},
	}
	_, _, beforeJ, beforeM := purchaseCounts(t, db)
	first, err := svc.Return(context.Background(), req)
	if err != nil {
		t.Fatalf("first return failed: %v", err)
	}
	second, err := svc.Return(context.Background(), req)
	if err != nil {
		t.Fatalf("return replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return original result: first=%+v second=%+v", first, second)
	}
	var returnRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM purchase_returns`).Scan(&returnRows); err != nil {
		t.Fatalf("cannot count returns: %v", err)
	}
	if returnRows != 1 {
		t.Fatalf("expected one return row after replay, got %d", returnRows)
	}
	_, _, afterJ, afterM := purchaseCounts(t, db)
	if afterJ != beforeJ+1 || afterM != beforeM+1 {
		t.Fatalf("return replay must post once: before=%d/%d after=%d/%d", beforeJ, beforeM, afterJ, afterM)
	}
	if got := stockOf(t, db, productID); got != 7 {
		t.Fatalf("stock must be 10-3 once, got %d", got)
	}
	if got := balanceOf(t, db, "1301"); got != 560000 {
		t.Fatalf("inventory must be 560000 once, got %d", got)
	}
}

// PUR-IDMP-006: reusing a return key with a different payload must conflict.
func TestReturnPurchaseIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PI6", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)
	purchase, err := svc.Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		PaidTotal:     800000,
	})
	if err != nil {
		t.Fatalf("cannot post purchase: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read purchase item: %v", err)
	}
	req := purchasing.ReturnRequest{
		IdempotencyKey: "purchase-return-conflict-001",
		PurchaseID:     purchase.PurchaseID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 2}},
	}
	if _, err := svc.Return(context.Background(), req); err != nil {
		t.Fatalf("first return failed: %v", err)
	}
	req.Items[0].Quantity = 4
	_, err = svc.Return(context.Background(), req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	if got := stockOf(t, db, productID); got != 8 {
		t.Fatalf("conflict must not remove more stock: expected 8, got %d", got)
	}
}
