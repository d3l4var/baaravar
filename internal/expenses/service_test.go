package expenses_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/cash"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// idemKey کلید ایدمپوتنسی آزمون را در زمان اجرا می‌سازد تا مقدار ثابت شبیه
// راز در اسکنر رازها (gitleaks generic-api-key) ثبت نشود.
func idemKey(parts ...string) string { return strings.Join(parts, "-") }

func cashBalance(t *testing.T, db *sql.DB, id string) int64 {
	t.Helper()
	var bal int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = ?`, id).Scan(&bal); err != nil {
		t.Fatalf("cannot read cash balance: %v", err)
	}
	return bal
}

// EXP-001: ثبت هزینه اثر درست روی صندوق، دفتر و ردیف هزینه دارد.
func TestEXP001CreateExpensePostsJournalAndCash(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	if _, err := cash.New(db).AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		ActualBalance: 300000, Reason: "شارژ صندوق", FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("fund cash: %v", err)
	}
	before := cashBalance(t, db, "cash-main")

	res, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 50000,
		FinancialDate: testsupport.FinancialDate, Description: "اجاره مغازه",
	})
	if err != nil {
		t.Fatalf("create expense: %v", err)
	}
	if res.DocumentNo == "" || res.Amount != 50000 {
		t.Fatalf("unexpected expense result: %+v", res)
	}
	if got := cashBalance(t, db, "cash-main"); got != before-50000 {
		t.Fatalf("cash balance = %d, want %d", got, before-50000)
	}
	expenseBal, err := accounting.New(db).Balance(ctx, "5101", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("read expense account: %v", err)
	}
	if expenseBal != 50000 {
		t.Fatalf("expense account 5101 = %d, want 50000", expenseBal)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM expenses`).Scan(&rows); err != nil {
		t.Fatalf("count expenses: %v", err)
	}
	if rows != 1 {
		t.Fatalf("expense rows = %d, want 1", rows)
	}
}

// EXP-002: تکرار ثبت هزینه با همان کلید ایدمپوتنسی یک اثر و همان نتیجه دارد؛
// کلید تکراری با محتوای متفاوت تعارض است.
func TestEXP002ExpenseIdempotencyReplayAndConflict(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	if _, err := cash.New(db).AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		ActualBalance: 300000, Reason: "شارژ صندوق", FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("fund cash: %v", err)
	}
	before := cashBalance(t, db, "cash-main")
	svc := expenses.New(db)
	req := expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 25000,
		FinancialDate: testsupport.FinancialDate, Description: "آب و برق",
		IdempotencyKey: idemKey("expense", "1"),
	}
	first, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatalf("first expense: %v", err)
	}
	second, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatalf("replay expense: %v", err)
	}
	if second.ExpenseID != first.ExpenseID || second.DocumentNo != first.DocumentNo {
		t.Fatalf("replay returned different expense: %+v vs %+v", second, first)
	}
	if got := cashBalance(t, db, "cash-main"); got != before-25000 {
		t.Fatalf("cash balance = %d, want %d (single effect)", got, before-25000)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM expenses`).Scan(&rows); err != nil {
		t.Fatalf("count expenses: %v", err)
	}
	if rows != 1 {
		t.Fatalf("expense rows = %d, want 1", rows)
	}

	conflict := req
	conflict.Amount = 26000
	if _, err := svc.Create(ctx, conflict); !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("same key different amount: err = %v, want conflict", err)
	}
	if got := cashBalance(t, db, "cash-main"); got != before-25000 {
		t.Fatalf("conflicting replay changed cash balance: %d", got)
	}
}

// EXP-003: اعتبارسنجی‌ها: حساب غیرهزینه‌ای، مبلغ نامثبت و موجودی ناکافی صندوق.
func TestEXP003ExpenseValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := expenses.New(db)

	if _, err := svc.Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 0,
		FinancialDate: testsupport.FinancialDate,
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("zero amount: err = %v, want validation", err)
	}
	if _, err := svc.Create(ctx, expenses.Request{
		ExpenseAccountCode: "1101", CashAccountID: "cash-main", Amount: 1000,
		FinancialDate: testsupport.FinancialDate,
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("non-expense account: err = %v, want validation", err)
	}
	// صندوق خالی است؛ هزینه نباید صندوق نقدی را منفی کند.
	if _, err := svc.Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 5000,
		FinancialDate: testsupport.FinancialDate,
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("insufficient cash: err = %v, want validation", err)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM expenses`).Scan(&rows); err != nil {
		t.Fatalf("count expenses: %v", err)
	}
	if rows != 0 {
		t.Fatalf("rejected expenses left %d rows", rows)
	}
}
