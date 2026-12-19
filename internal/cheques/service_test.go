package cheques_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cheques"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func chequeCounts(t *testing.T, db *sql.DB) (chequesCount, eventsCount, entriesCount, linesCount int) {
	t.Helper()
	pairs := []struct {
		sql  string
		dest *int
	}{
		{`SELECT COUNT(*) FROM cheques`, &chequesCount},
		{`SELECT COUNT(*) FROM business_events`, &eventsCount},
		{`SELECT COUNT(*) FROM journal_entries`, &entriesCount},
		{`SELECT COUNT(*) FROM journal_lines`, &linesCount},
	}
	for _, p := range pairs {
		if err := db.QueryRow(p.sql).Scan(p.dest); err != nil {
			t.Fatalf("cannot count (%s): %v", p.sql, err)
		}
	}
	return
}

func ledgerNet(t *testing.T, db *sql.DB, code string) int64 {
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

// CHQ-IDMP-001: creating the same cheque request twice must produce one cheque and one entry.
func TestCreateChequeIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری چک")
	svc := cheques.New(db)
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	req := cheques.CreateRequest{
		IdempotencyKey: "cheque-create-001",
		Direction:      "received",
		ContactID:      customerID,
		Amount:         50000,
		DueDate:        due,
		ChequeNo:       "123456",
		BankName:       "ملت",
		FinancialDate:  testsupport.FinancialDate,
	}

	beforeC, beforeE, beforeJ, beforeL := chequeCounts(t, db)
	first, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatalf("first cheque failed: %v", err)
	}
	second, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatalf("cheque replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return the original cheque: first=%+v second=%+v", first, second)
	}
	afterC, afterE, afterJ, afterL := chequeCounts(t, db)
	if afterC != beforeC+1 || afterE != beforeE+1 || afterJ != beforeJ+1 || afterL != beforeL+2 {
		t.Fatalf("cheque replay must not duplicate rows: before=%d/%d/%d/%d after=%d/%d/%d/%d",
			beforeC, beforeE, beforeJ, beforeL, afterC, afterE, afterJ, afterL)
	}
	if got := ledgerNet(t, db, "1202"); got != 50000 {
		t.Fatalf("receivable cheque account must be 50000 once, got %d", got)
	}
}

// CHQ-IDMP-002: reusing a create key with a different payload must conflict.
func TestCreateChequeIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری چک")
	svc := cheques.New(db)
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	req := cheques.CreateRequest{
		IdempotencyKey: "cheque-create-conflict-001",
		Direction:      "received",
		ContactID:      customerID,
		Amount:         50000,
		DueDate:        due,
		FinancialDate:  testsupport.FinancialDate,
	}
	if _, err := svc.Create(ctx, req); err != nil {
		t.Fatalf("first cheque failed: %v", err)
	}
	req.Amount = 60000
	_, err := svc.Create(ctx, req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cheques`).Scan(&count); err != nil {
		t.Fatalf("cannot count cheques: %v", err)
	}
	if count != 1 {
		t.Fatalf("conflict must not create another cheque, got %d", count)
	}
}

// CHQ-IDMP-003: replaying a collect request must return the original result and post once.
func TestCollectChequeIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری چک")
	svc := cheques.New(db)
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	c, err := svc.Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: customerID, Amount: 50000,
		DueDate: due, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cannot create cheque: %v", err)
	}
	_, _, beforeJ, beforeL := chequeCounts(t, db)

	first, err := svc.Collect(ctx, c.ID, "cheque-collect-001")
	if err != nil {
		t.Fatalf("first collect failed: %v", err)
	}
	second, err := svc.Collect(ctx, c.ID, "cheque-collect-001")
	if err != nil {
		t.Fatalf("collect replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("collect replay must return the original cheque: first=%+v second=%+v", first, second)
	}
	if first.Status != "collected" {
		t.Fatalf("expected collected status, got %s", first.Status)
	}
	_, _, afterJ, afterL := chequeCounts(t, db)
	if afterJ != beforeJ+1 || afterL != beforeL+2 {
		t.Fatalf("collect replay must post one entry: before=%d/%d after=%d/%d", beforeJ, beforeL, afterJ, afterL)
	}
	if got := ledgerNet(t, db, "1101"); got != 50000 {
		t.Fatalf("cash must be 50000 once after collection, got %d", got)
	}
	if got := ledgerNet(t, db, "1202"); got != 0 {
		t.Fatalf("receivable cheque account must clear after collection, got %d", got)
	}
}

// CHQ-IDMP-004: reusing a transition key for a different cheque must conflict.
func TestCollectChequeIdempotencyRejectsChangedCheque(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری چک")
	svc := cheques.New(db)
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	create := func() cheques.Cheque {
		c, err := svc.Create(ctx, cheques.CreateRequest{
			Direction: "received", ContactID: customerID, Amount: 50000,
			DueDate: due, FinancialDate: testsupport.FinancialDate,
		})
		if err != nil {
			t.Fatalf("cannot create cheque: %v", err)
		}
		return c
	}
	c1, c2 := create(), create()
	if _, err := svc.Collect(ctx, c1.ID, "cheque-collect-conflict-001"); err != nil {
		t.Fatalf("first collect failed: %v", err)
	}
	_, err := svc.Collect(ctx, c2.ID, "cheque-collect-conflict-001")
	if err == nil {
		t.Fatal("expected conflict when reusing key for another cheque")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	reloaded, err := svc.Get(ctx, c2.ID)
	if err != nil {
		t.Fatalf("cannot reload cheque: %v", err)
	}
	if reloaded.Status != "in_hand" {
		t.Fatalf("conflicting collect must not change status, got %s", reloaded.Status)
	}
}
