package stockadj_test

import (
	"context"
	"database/sql"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func adjCounts(t *testing.T, db *sql.DB) (docs, movements, events, entries int) {
	t.Helper()
	pairs := []struct {
		sql  string
		dest *int
	}{
		{`SELECT COUNT(*) FROM stock_documents`, &docs},
		{`SELECT COUNT(*) FROM stock_movements`, &movements},
		{`SELECT COUNT(*) FROM business_events`, &events},
		{`SELECT COUNT(*) FROM journal_entries`, &entries},
	}
	for _, p := range pairs {
		if err := db.QueryRow(p.sql).Scan(p.dest); err != nil {
			t.Fatalf("cannot count (%s): %v", p.sql, err)
		}
	}
	return
}

func accountNet(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	var v int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code=? AND je.status='posted'`, code).Scan(&v); err != nil {
		t.Fatalf("cannot read %s: %v", code, err)
	}
	return v
}

// ADJ-IDMP-001: replaying an adjustment must not duplicate stock, valuation or journal entry.
func TestCreateAdjustmentIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-ADJ-1", "کالای تعدیل", "moving_average")
	svc := stockadj.New(db)
	req := stockadj.Request{
		IdempotencyKey: "adj-in-001",
		Kind:           stockadj.KindIn,
		ProductID:      productID,
		Quantity:       5,
		UnitCost:       12000,
		FinancialDate:  testsupport.FinancialDate,
		Reason:         "اضافه‌شمارش",
	}

	beforeD, beforeM, beforeE, beforeJ := adjCounts(t, db)
	first, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatalf("first adjustment failed: %v", err)
	}
	second, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatalf("adjustment replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return the original result: first=%+v second=%+v", first, second)
	}
	afterD, afterM, afterE, afterJ := adjCounts(t, db)
	if afterD != beforeD+1 || afterM != beforeM+1 || afterE != beforeE+1 || afterJ != beforeJ+1 {
		t.Fatalf("adjustment replay must not duplicate rows: before=%d/%d/%d/%d after=%d/%d/%d/%d",
			beforeD, beforeM, beforeE, beforeJ, afterD, afterM, afterE, afterJ)
	}
	var qty int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, productID).
		Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 5 {
		t.Fatalf("stock must increase once: expected 5, got %d", qty)
	}
	if got := accountNet(t, db, "1301"); got != 60000 {
		t.Fatalf("inventory account must be 60000 once, got %d", got)
	}
}

// ADJ-IDMP-002: reusing an adjustment key with a different payload must conflict.
func TestCreateAdjustmentIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-ADJ-2", "کالای تعدیل", "moving_average")
	svc := stockadj.New(db)
	req := stockadj.Request{
		IdempotencyKey: "adj-conflict-001",
		Kind:           stockadj.KindIn,
		ProductID:      productID,
		Quantity:       5,
		UnitCost:       12000,
		FinancialDate:  testsupport.FinancialDate,
	}
	if _, err := svc.Create(ctx, req); err != nil {
		t.Fatalf("first adjustment failed: %v", err)
	}
	req.Quantity = 7
	_, err := svc.Create(ctx, req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	var qty int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, productID).
		Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 5 {
		t.Fatalf("conflict must not change stock: expected 5, got %d", qty)
	}
}
