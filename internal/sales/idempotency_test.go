package sales_test

import (
	"context"
	"database/sql"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func salesCounts(t *testing.T, db *sql.DB) (salesRows, events, entries, movements int) {
	t.Helper()
	pairs := []struct {
		sql  string
		dest *int
	}{
		{`SELECT COUNT(*) FROM sales`, &salesRows},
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

// SALE-IDMP-001: retrying the same sale request replays the result with one effect.
func TestPostSaleIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-SI1", "کالای فروش", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-IDMP-1")
	svc := sales.New(db)
	req := sales.SaleRequest{
		IdempotencyKey: "sale-post-001",
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
		PaidTotal:      300000,
	}

	beforeS, beforeE, beforeJ, beforeM := salesCounts(t, db)
	first, err := svc.Post(context.Background(), req)
	if err != nil {
		t.Fatalf("first sale failed: %v", err)
	}
	second, err := svc.Post(context.Background(), req)
	if err != nil {
		t.Fatalf("sale replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return original result: first=%+v second=%+v", first, second)
	}
	afterS, afterE, afterJ, afterM := salesCounts(t, db)
	if afterS != beforeS+1 || afterE != beforeE+1 || afterJ != beforeJ+2 || afterM != beforeM+1 {
		t.Fatalf("sale replay must not duplicate rows: before=%d/%d/%d/%d after=%d/%d/%d/%d",
			beforeS, beforeE, beforeJ, beforeM, afterS, afterE, afterJ, afterM)
	}
	if got := stockOf(t, db, productID); got != 7 {
		t.Fatalf("stock must decrease once: expected 7, got %d", got)
	}
	if got := balanceOf(t, db, "1101"); got != 300000 {
		t.Fatalf("cash must increase once: expected 300000, got %d", got)
	}
}

// SALE-IDMP-002: reusing a sale key with a different payload must conflict.
func TestPostSaleIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-SI2", "کالای فروش", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-IDMP-2")
	svc := sales.New(db)
	req := sales.SaleRequest{
		IdempotencyKey: "sale-post-conflict-001",
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
		PaidTotal:      200000,
	}
	if _, err := svc.Post(context.Background(), req); err != nil {
		t.Fatalf("first sale failed: %v", err)
	}
	req.Items[0].Quantity = 4
	req.PaidTotal = 400000
	_, err := svc.Post(context.Background(), req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	if got := stockOf(t, db, productID); got != 8 {
		t.Fatalf("conflict must not change stock: expected 8, got %d", got)
	}
}

// SALE-IDMP-003: replaying a draft posting returns the original result and posts once.
func TestPostDraftIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-SI3", "کالای فروش", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-IDMP-3")
	svc := sales.New(db)
	saleID, _, err := svc.CreateDraft(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
		PaidTotal:     200000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	_, _, beforeJ, beforeM := salesCounts(t, db)

	first, err := svc.PostDraft(context.Background(), saleID, "sale-post-draft-001")
	if err != nil {
		t.Fatalf("first post draft failed: %v", err)
	}
	second, err := svc.PostDraft(context.Background(), saleID, "sale-post-draft-001")
	if err != nil {
		t.Fatalf("post draft replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return original result: first=%+v second=%+v", first, second)
	}
	_, _, afterJ, afterM := salesCounts(t, db)
	if afterJ != beforeJ+2 || afterM != beforeM+1 {
		t.Fatalf("post draft replay must post once: before=%d/%d after=%d/%d", beforeJ, beforeM, afterJ, afterM)
	}
	if got := stockOf(t, db, productID); got != 8 {
		t.Fatalf("stock must decrease once: expected 8, got %d", got)
	}
}

// SALE-IDMP-004: reusing a post-draft key for another draft must conflict.
func TestPostDraftIdempotencyRejectsChangedDocument(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-SI4", "کالای فروش", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-IDMP-4")
	svc := sales.New(db)
	newDraft := func() string {
		id, _, err := svc.CreateDraft(context.Background(), sales.SaleRequest{
			FinancialDate: testsupport.FinancialDate,
			Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
			PaidTotal:     100000,
		})
		if err != nil {
			t.Fatalf("cannot create draft: %v", err)
		}
		return id
	}
	d1, d2 := newDraft(), newDraft()
	if _, err := svc.PostDraft(context.Background(), d1, "sale-post-draft-conflict-001"); err != nil {
		t.Fatalf("first post draft failed: %v", err)
	}
	_, err := svc.PostDraft(context.Background(), d2, "sale-post-draft-conflict-001")
	if err == nil {
		t.Fatal("expected conflict when reusing key for another draft")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	var status string
	if err := db.QueryRow(`SELECT document_status FROM sales WHERE id = ?`, d2).Scan(&status); err != nil {
		t.Fatalf("cannot read status: %v", err)
	}
	if status != "draft" {
		t.Fatalf("conflicting post must leave draft untouched, got %s", status)
	}
}

// SALE-IDMP-005: replaying a sale return returns the original result and returns stock once.
func TestReturnSaleIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-SI5", "کالای فروش", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-IDMP-5")
	svc := sales.New(db)
	sale, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal:     500000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	req := sales.ReturnRequest{
		IdempotencyKey: "sale-return-001",
		SaleID:         sale.SaleID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
	}
	_, _, beforeJ, beforeM := salesCounts(t, db)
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
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales_returns`).Scan(&returnRows); err != nil {
		t.Fatalf("cannot count returns: %v", err)
	}
	if returnRows != 1 {
		t.Fatalf("expected one return row after replay, got %d", returnRows)
	}
	_, _, afterJ, afterM := salesCounts(t, db)
	if afterJ != beforeJ+2 || afterM != beforeM+1 {
		t.Fatalf("return replay must post once: before=%d/%d after=%d/%d", beforeJ, beforeM, afterJ, afterM)
	}
	if got := stockOf(t, db, productID); got != 7 {
		t.Fatalf("stock must be 10-5+2 once, got %d", got)
	}
	var returned int64
	if err := db.QueryRow(`SELECT returned_quantity FROM sale_items WHERE id = ?`, saleItemID).Scan(&returned); err != nil {
		t.Fatalf("cannot read returned quantity: %v", err)
	}
	if returned != 2 {
		t.Fatalf("returned_quantity must be 2 once, got %d", returned)
	}
}

// SALE-IDMP-006: reusing a return key with a different payload must conflict.
func TestReturnSaleIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-SI6", "کالای فروش", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-IDMP-6")
	svc := sales.New(db)
	sale, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal:     500000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	req := sales.ReturnRequest{
		IdempotencyKey: "sale-return-conflict-001",
		SaleID:         sale.SaleID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}
	if _, err := svc.Return(context.Background(), req); err != nil {
		t.Fatalf("first return failed: %v", err)
	}
	req.Items[0].Quantity = 2
	_, err = svc.Return(context.Background(), req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	if got := stockOf(t, db, productID); got != 6 {
		t.Fatalf("conflict must not return more stock: expected 6, got %d", got)
	}
}
