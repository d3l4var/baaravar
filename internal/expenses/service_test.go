package expenses_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func expenseFixture(t *testing.T) (context.Context, *sql.DB, string, string) {
	t.Helper()
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     customerID,
		Amount:        100000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot fund cash account: %v", err)
	}
	var accountCode string
	if err := db.QueryRow(`SELECT code FROM accounts
		WHERE account_type = 'expense' AND is_control = 0 AND is_active = 1
		ORDER BY code LIMIT 1`).Scan(&accountCode); err != nil {
		t.Fatalf("cannot find an active expense account: %v", err)
	}
	return ctx, db, customerID, accountCode
}

func TestCreateRequestIdempotencyReplaysResult(t *testing.T) {
	ctx, db, _, accountCode := expenseFixture(t)
	var before int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&before); err != nil {
		t.Fatalf("cannot read opening cash balance: %v", err)
	}

	req := expenses.Request{
		IdempotencyKey:     "expense-retry-001",
		ExpenseAccountCode: accountCode,
		CashAccountID:      "cash-main",
		Amount:             30000,
		FinancialDate:      testsupport.FinancialDate,
		Description:        "تست ایدمپوتنسی هزینه",
	}
	first, err := expenses.New(db).Create(ctx, req)
	if err != nil {
		t.Fatalf("first expense failed: %v", err)
	}
	second, err := expenses.New(db).Create(ctx, req)
	if err != nil {
		t.Fatalf("expense replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return original result: first=%+v second=%+v", first, second)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM expenses`).Scan(&count); err != nil {
		t.Fatalf("cannot count expenses: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected one expense after retry, got %d", count)
	}
	var after int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&after); err != nil {
		t.Fatalf("cannot read closing cash balance: %v", err)
	}
	if after != before-req.Amount {
		t.Fatalf("cash must decrease once: before=%d after=%d", before, after)
	}
}

func TestCreateRequestIdempotencyRejectsChangedPayload(t *testing.T) {
	ctx, db, _, accountCode := expenseFixture(t)
	req := expenses.Request{
		IdempotencyKey:     "expense-conflict-001",
		ExpenseAccountCode: accountCode,
		CashAccountID:      "cash-main",
		Amount:             30000,
		FinancialDate:      testsupport.FinancialDate,
	}
	if _, err := expenses.New(db).Create(ctx, req); err != nil {
		t.Fatalf("first expense failed: %v", err)
	}

	req.Amount = 31000
	_, err := expenses.New(db).Create(ctx, req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
}
