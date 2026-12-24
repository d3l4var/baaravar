package cheques_test

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestChequeCollectionUpdatesSelectedBankSubledger(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	contactID := testsupport.CreateCustomer(t, db, "طرف حساب چک")
	bank, err := cash.New(db).CreateAccount(ctx, cash.AccountRequest{
		Name: "بانک وصول آزمون", AccountType: "bank",
	})
	if err != nil {
		t.Fatalf("create bank account: %v", err)
	}

	today := time.Now().Format("2006-01-02")
	cheque, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: contactID, Amount: 7000,
		DueDate: today, FinancialDate: today, ChequeNo: "TEST-7000",
	})
	if err != nil {
		t.Fatalf("create received cheque: %v", err)
	}
	if _, err := cheques.New(db).Collect(ctx, cheque.ID, bank.ID); err != nil {
		t.Fatalf("collect cheque: %v", err)
	}

	var bankBalance int64
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = ?", bank.ID).Scan(&bankBalance); err != nil {
		t.Fatalf("read bank balance: %v", err)
	}
	if bankBalance != 7000 {
		t.Fatalf("expected collected cheque to increase bank balance by 7000, got %d", bankBalance)
	}

	var movements int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM cash_transactions WHERE cash_account_id = ? AND transaction_type = 'receipt' AND amount = 7000",
		bank.ID).Scan(&movements); err != nil {
		t.Fatalf("count bank receipt movements: %v", err)
	}
	if movements != 1 {
		t.Fatalf("expected one bank receipt movement, got %d", movements)
	}
	if mismatches, err := cash.CheckBalanceConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash subledger consistency: mismatches=%d err=%v", mismatches, err)
	}
	if mismatches, err := cash.CheckLedgerReconciliation(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash-to-GL reconciliation: mismatches=%d err=%v", mismatches, err)
	}
}
