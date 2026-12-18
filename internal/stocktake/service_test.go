package stocktake_test

import (
	"context"
	"database/sql"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/stocktake"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func stocktakeFixture(t *testing.T) (context.Context, *sql.DB, *stocktake.Service, string, string) {
	t.Helper()
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	a := testsupport.CreateProduct(t, db, "SKU-ST-A", "کالای الف", "moving_average")
	b := testsupport.CreateProduct(t, db, "SKU-ST-B", "کالای ب", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{
			{ProductID: a, Quantity: 10, UnitPrice: 10000},
			{ProductID: b, Quantity: 5, UnitPrice: 10000},
		},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	svc := stocktake.New(db)
	d, err := svc.Create(ctx, testsupport.FinancialDate, "شمارش تست")
	if err != nil {
		t.Fatalf("cannot create stocktake: %v", err)
	}
	if err := svc.SetCount(ctx, d.Header.ID, a, 7); err != nil {
		t.Fatalf("cannot set count A: %v", err)
	}
	if err := svc.SetCount(ctx, d.Header.ID, b, 8); err != nil {
		t.Fatalf("cannot set count B: %v", err)
	}
	return ctx, db, svc, d.Header.ID, a
}

func countRows(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("cannot count (%s): %v", query, err)
	}
	return n
}

// ST-IDMP-001: replaying stocktake post must not duplicate adjustments or stock movements.
func TestPostStocktakeIdempotencyReplaysResult(t *testing.T) {
	ctx, db, svc, takeID, productA := stocktakeFixture(t)
	beforeDocs := countRows(t, db, `SELECT COUNT(*) FROM stock_documents`)
	beforeMov := countRows(t, db, `SELECT COUNT(*) FROM stock_movements`)
	beforeEntries := countRows(t, db, `SELECT COUNT(*) FROM journal_entries`)

	first, err := svc.Post(ctx, takeID, "stocktake-post-001")
	if err != nil {
		t.Fatalf("first post failed: %v", err)
	}
	if first.Header.Status != "posted" {
		t.Fatalf("expected posted status, got %s", first.Header.Status)
	}
	afterFirstDocs := countRows(t, db, `SELECT COUNT(*) FROM stock_documents`)
	afterFirstMov := countRows(t, db, `SELECT COUNT(*) FROM stock_movements`)
	afterFirstEntries := countRows(t, db, `SELECT COUNT(*) FROM journal_entries`)
	if afterFirstDocs != beforeDocs+2 || afterFirstMov != beforeMov+2 || afterFirstEntries != beforeEntries+2 {
		t.Fatalf("post must create one adjustment per difference: docs %d->%d mov %d->%d entries %d->%d",
			beforeDocs, afterFirstDocs, beforeMov, afterFirstMov, beforeEntries, afterFirstEntries)
	}

	second, err := svc.Post(ctx, takeID, "stocktake-post-001")
	if err != nil {
		t.Fatalf("post replay failed: %v", err)
	}
	if second.Header.Status != "posted" || len(second.Items) != len(first.Items) {
		t.Fatalf("replay must return the posted document: first=%+v second=%+v", first.Header, second.Header)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM stock_documents`); got != afterFirstDocs {
		t.Fatalf("replay must not create stock documents: %d -> %d", afterFirstDocs, got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM stock_movements`); got != afterFirstMov {
		t.Fatalf("replay must not create stock movements: %d -> %d", afterFirstMov, got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM journal_entries`); got != afterFirstEntries {
		t.Fatalf("replay must not create journal entries: %d -> %d", afterFirstEntries, got)
	}
	var qtyA int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, productA).
		Scan(&qtyA); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qtyA != 7 {
		t.Fatalf("stock must reflect one count: expected 7, got %d", qtyA)
	}
}

// ST-IDMP-002: reusing a post key for another stocktake must conflict.
func TestPostStocktakeIdempotencyRejectsChangedDocument(t *testing.T) {
	ctx, _, svc, takeID, _ := stocktakeFixture(t)
	if _, err := svc.Post(ctx, takeID, "stocktake-post-conflict-001"); err != nil {
		t.Fatalf("first post failed: %v", err)
	}
	other, err := svc.Create(ctx, testsupport.FinancialDate, "شمارش دوم")
	if err != nil {
		t.Fatalf("cannot create second stocktake: %v", err)
	}
	_, err = svc.Post(ctx, other.Header.ID, "stocktake-post-conflict-001")
	if err == nil {
		t.Fatal("expected conflict when reusing post key for another stocktake")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	reloaded, err := svc.Detail(ctx, other.Header.ID)
	if err != nil {
		t.Fatalf("cannot reload second stocktake: %v", err)
	}
	if reloaded.Header.Status != "draft" {
		t.Fatalf("conflicting post must leave document draft, got %s", reloaded.Header.Status)
	}
}

// ST-IDMP-003: a posted stocktake must reject unit-cost edits like it rejects count edits.
func TestSetUnitCostRejectedAfterPost(t *testing.T) {
	ctx, _, svc, takeID, productA := stocktakeFixture(t)
	if _, err := svc.Post(ctx, takeID, "stocktake-post-guard-001"); err != nil {
		t.Fatalf("post failed: %v", err)
	}
	err := svc.SetUnitCost(ctx, takeID, productA, 15000)
	if err == nil {
		t.Fatal("expected posted stocktake to reject unit cost edit")
	}
	if !domainerrors.Is(err, domainerrors.CodePostedDocImmutable) {
		t.Fatalf("expected posted-doc-immutable code, got %v", err)
	}
}
