package cheques_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// CHQ-DATE-001: collection can be posted with a financial date independent from
// the cheque due date; the ledger and cash transaction must use that date.
func TestCollectUsesIndependentFinancialDate(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری چک تاریخ")
	svc := cheques.New(db)

	c, err := svc.Create(ctx, cheques.CreateRequest{
		IdempotencyKey: "chq-date-create",
		Direction:      "received",
		ContactID:      customerID,
		Amount:         75000,
		DueDate:        "2026-07-01",
		ChequeNo:       "900001",
		BankName:       "ملی",
		FinancialDate:  testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("create cheque failed: %v", err)
	}
	if c.DueDate != "2026-07-01" || c.FinancialDate != testsupport.FinancialDate {
		t.Fatalf("due date and financial date must be independent: %+v", c)
	}

	if _, err := svc.CollectOn(ctx, c.ID, "2026-06-20", "chq-date-collect"); err != nil {
		t.Fatalf("collect with explicit financial date failed: %v", err)
	}
	var entryDate string
	if err := db.QueryRow(
		`SELECT financial_date FROM journal_entries WHERE source_event_type = 'cheque.collected'`).Scan(&entryDate); err != nil {
		t.Fatalf("cannot read collection entry date: %v", err)
	}
	if entryDate != "2026-06-20" {
		t.Fatalf("collection entry financial date = %s, want 2026-06-20", entryDate)
	}
	var txDate string
	if err := db.QueryRow(
		`SELECT transaction_date FROM cash_transactions WHERE transaction_type = 'receipt' AND amount = 75000`).Scan(&txDate); err != nil {
		t.Fatalf("cannot read cash transaction date: %v", err)
	}
	if txDate != "2026-06-20" {
		t.Fatalf("cash transaction date = %s, want 2026-06-20", txDate)
	}

	// تاریخ مالی نامعتبر یا خارج از دوره باز باید رد شود.
	c2, err := svc.Create(ctx, cheques.CreateRequest{
		IdempotencyKey: "chq-date-create-2",
		Direction:      "received",
		ContactID:      customerID,
		Amount:         10000,
		DueDate:        "2026-07-02",
		ChequeNo:       "900002",
		BankName:       "ملی",
		FinancialDate:  testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("second cheque create failed: %v", err)
	}
	if _, err := svc.CollectOn(ctx, c2.ID, "not-a-date", "chq-date-bad"); err == nil {
		t.Fatal("invalid financial date must be rejected")
	}
	if _, err := svc.CollectOn(ctx, c2.ID, "2030-01-01", "chq-date-closed"); err == nil {
		t.Fatal("collection in a date outside any open period must be rejected")
	}
}
