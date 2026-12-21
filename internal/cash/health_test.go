package cash_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestProjectionMismatchCountHandlesAdjustments(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)
	acc, err := svc.CreateAccount(ctx, cash.AccountRequest{Name: "صندوق آزمون", AccountType: "cash"})
	if err != nil {
		t.Fatal(err)
	}
	customerID := testsupport.CreateCustomer(t, db, "مشتری آزمون")
	if _, err := svc.Receive(ctx, cash.Request{
		IdempotencyKey: "h-1", CashAccountID: acc.ID, ContactID: customerID,
		Amount: 100000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdjustBalance(ctx, acc.ID, cash.AdjustRequest{
		IdempotencyKey: "adj-up", ActualBalance: 150000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdjustBalance(ctx, acc.ID, cash.AdjustRequest{
		IdempotencyKey: "adj-down", ActualBalance: 120000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatal(err)
	}
	mismatch, err := cash.ProjectionMismatchCount(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if mismatch != 0 {
		t.Fatalf("projection mismatch accounts = %d, want 0 after increase/decrease adjustments", mismatch)
	}
}
