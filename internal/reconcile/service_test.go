package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/reconcile"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestReconcileMatchesExactAndDateShiftedLines(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	cashSvc := cash.New(db)
	bank, err := cashSvc.CreateAccount(ctx, cash.AccountRequest{Name: "بانک مغایرت", AccountType: "bank"})
	if err != nil {
		t.Fatalf("cannot create bank account: %v", err)
	}
	customerID := testsupport.CreateCustomer(t, db, "مشتری مغایرت")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده مغایرت")

	// +100,000 receipt and -40,000 payment on the book, plus +20,000 not on the statement.
	if _, err := cashSvc.Receive(ctx, cash.Request{
		IdempotencyKey: "rec-1", CashAccountID: bank.ID, ContactID: customerID,
		Amount: 100000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("receive failed: %v", err)
	}
	if _, err := cashSvc.Pay(ctx, cash.Request{
		IdempotencyKey: "rec-2", CashAccountID: bank.ID, ContactID: supplierID,
		Amount: 40000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("pay failed: %v", err)
	}
	if _, err := cashSvc.Receive(ctx, cash.Request{
		IdempotencyKey: "rec-3", CashAccountID: bank.ID, ContactID: customerID,
		Amount: 20000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("receive 2 failed: %v", err)
	}

	closing := int64(65000)
	res, err := reconcile.New(db).Reconcile(ctx, bank.ID, reconcile.Request{
		StatementDate:  testsupport.FinancialDate,
		ClosingBalance: &closing,
		Lines: []reconcile.StatementLine{
			{Date: testsupport.FinancialDate, Amount: 100000, Description: "واریز"},
			{Date: "2026-06-16", Amount: -40000, Description: "برداشت با تأخیر بانکی"},
			{Date: testsupport.FinancialDate, Amount: 5000, Description: "کارمزد؟"},
		},
	})
	if err != nil {
		t.Fatalf("reconcile failed: %v", err)
	}
	if len(res.Matched) != 2 {
		t.Fatalf("matched = %d, want 2: %+v", len(res.Matched), res)
	}
	if len(res.StatementOnly) != 1 || res.StatementOnly[0].Amount != 5000 {
		t.Fatalf("statementOnly = %+v, want one 5000 line", res.StatementOnly)
	}
	if len(res.BookOnly) != 1 || res.BookOnly[0].Amount != 20000 {
		t.Fatalf("bookOnly = %+v, want one 20000 line", res.BookOnly)
	}
	if res.BookBalance != 80000 {
		t.Fatalf("bookBalance = %d, want 80000", res.BookBalance)
	}
	if res.StatementTotal != 65000 || res.BookTotal != 80000 {
		t.Fatalf("totals statement/book = %d/%d, want 65000/80000", res.StatementTotal, res.BookTotal)
	}
	if !res.HasClosingBalance || res.StatementClosingBalance != 65000 || res.Difference != -15000 {
		t.Fatalf("closing/difference = %d/%d, want 65000/-15000", res.StatementClosingBalance, res.Difference)
	}
}

func TestReconcileSignedAdjustmentDirection(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	cashSvc := cash.New(db)
	bank, err := cashSvc.CreateAccount(ctx, cash.AccountRequest{Name: "بانک تعدیل", AccountType: "bank"})
	if err != nil {
		t.Fatal(err)
	}
	customerID := testsupport.CreateCustomer(t, db, "مشتری تعدیل")
	if _, err := cashSvc.Receive(ctx, cash.Request{
		IdempotencyKey: "adj-1", CashAccountID: bank.ID, ContactID: customerID,
		Amount: 50000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := cashSvc.AdjustBalance(ctx, bank.ID, cash.AdjustRequest{
		IdempotencyKey: "adj-2", ActualBalance: 40000, Reason: "شمارش",
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatal(err)
	}
	res, err := reconcile.New(db).Reconcile(ctx, bank.ID, reconcile.Request{
		StatementDate: testsupport.FinancialDate,
		Lines: []reconcile.StatementLine{
			{Date: testsupport.FinancialDate, Amount: 50000},
			{Date: testsupport.FinancialDate, Amount: -10000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Matched) != 2 || len(res.BookOnly) != 0 || len(res.StatementOnly) != 0 {
		t.Fatalf("adjustment direction mismatch: %+v", res)
	}
}

func TestReconcileRejectsInvalidInput(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := reconcile.New(db)
	if _, err := svc.Reconcile(ctx, "missing", reconcile.Request{
		StatementDate: testsupport.FinancialDate,
		Lines:         []reconcile.StatementLine{{Date: testsupport.FinancialDate, Amount: 1000}},
	}); err == nil {
		t.Fatal("expected missing account error")
	}
	if _, err := svc.Reconcile(ctx, "cash-main", reconcile.Request{
		StatementDate: "not-a-date",
		Lines:         []reconcile.StatementLine{{Date: testsupport.FinancialDate, Amount: 1000}},
	}); err == nil {
		t.Fatal("expected invalid statement date error")
	}
	if _, err := svc.Reconcile(ctx, "cash-main", reconcile.Request{
		StatementDate: testsupport.FinancialDate,
		Lines:         []reconcile.StatementLine{{Date: testsupport.FinancialDate, Amount: 0}},
	}); err == nil {
		t.Fatal("expected zero amount rejection")
	}
}

func TestReconcileBookBalanceIsAsOfStatementDate(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	cashSvc := cash.New(db)
	bank, err := cashSvc.CreateAccount(ctx, cash.AccountRequest{Name: "بانک تاریخ", AccountType: "bank"})
	if err != nil {
		t.Fatal(err)
	}
	customerID := testsupport.CreateCustomer(t, db, "مشتری تاریخ")
	if _, err := cashSvc.Receive(ctx, cash.Request{
		IdempotencyKey: "date-1", CashAccountID: bank.ID, ContactID: customerID,
		Amount: 100000, FinancialDate: "2026-06-15",
	}); err != nil {
		t.Fatal(err)
	}
	// تراکنش بعد از تاریخ صورت‌حساب نباید در مانده/اختلاف آن تاریخ اثر کند.
	if _, err := cashSvc.Receive(ctx, cash.Request{
		IdempotencyKey: "date-2", CashAccountID: bank.ID, ContactID: customerID,
		Amount: 50000, FinancialDate: "2026-06-20",
	}); err != nil {
		t.Fatal(err)
	}
	closing := int64(100000)
	res, err := reconcile.New(db).Reconcile(ctx, bank.ID, reconcile.Request{
		StatementDate:  "2026-06-15",
		ClosingBalance: &closing,
		Lines:          []reconcile.StatementLine{{Date: "2026-06-15", Amount: 100000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.BookBalance != 100000 || res.Difference != 0 {
		t.Fatalf("bookBalance/difference = %d/%d, want 100000/0", res.BookBalance, res.Difference)
	}
	if len(res.Matched) != 1 || len(res.BookOnly) != 0 {
		t.Fatalf("matched/bookOnly = %d/%d, want 1/0", len(res.Matched), len(res.BookOnly))
	}
}
