package review

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-044: هزینه، صندوق را کم می‌کند و سند متوازن ثبت می‌شود.
func TestExpenseReducesCashAndBalancesLedger(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 300000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot receive cash: %v", err)
	}

	before := cashBalance(t, db, "cash-main")

	res, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101",
		CashAccountID:      "cash-main",
		Amount:             120000,
		FinancialDate:      testsupport.FinancialDate,
		Description:        "اجاره",
	})
	if err != nil {
		t.Fatalf("cannot create expense: %v", err)
	}
	if res.DocumentNo == "" {
		t.Fatal("expense must have a document number")
	}

	after := cashBalance(t, db, "cash-main")
	if after != before-120000 {
		t.Fatalf("cash must drop by 120000: before=%d after=%d", before, after)
	}

	// سند متوازن و مانده حساب هزینه ۱۲۰٬۰۰۰
	var debit, credit int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0), COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE je.source_event_type = 'expense.recorded'`).Scan(&debit, &credit); err != nil {
		t.Fatalf("cannot sum journal: %v", err)
	}
	if debit != credit || debit != 120000 {
		t.Fatalf("expense entry must balance at 120000: debit=%d credit=%d", debit, credit)
	}

	var accountBalance int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '5101' AND je.status = 'posted'`).Scan(&accountBalance); err != nil {
		t.Fatalf("cannot read expense account: %v", err)
	}
	if accountBalance != 120000 {
		t.Fatalf("expense account 5101 must be 120000, got %d", accountBalance)
	}
}

// REVIEW-045: سود خالص = سود ناخالص − هزینه‌های عملیاتی.
func TestPnLSubtractsOperatingExpenses(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 1500000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot receive cash: %v", err)
	}

	// فروش ساده: خرید ۱۰ × ۱۰۰٬۰۰۰ سپس فروش ۲ × ۱۵۰٬۰۰۰ → سود ناخالص ۱۰۰٬۰۰۰
	productID := testsupport.CreateProduct(t, db, "SKU-RV45", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 100000}},
		PaidTotal: 1000000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 150000}},
		PaidTotal:     300000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5102", CashAccountID: "cash-main",
		Amount: 40000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot create expense: %v", err)
	}

	pnl, err := reporting.New(db).ProfitAndLoss(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute pnl: %v", err)
	}
	if pnl.OperatingExpenses != 40000 {
		t.Fatalf("operating expenses must be 40000, got %d", pnl.OperatingExpenses)
	}
	if pnl.NetProfit != pnl.GrossProfit-40000 {
		t.Fatalf("net profit must be gross-40000: gross=%d net=%d", pnl.GrossProfit, pnl.NetProfit)
	}
}

// REVIEW-046: هزینه بیش از موجودی صندوق و حساب غیرهزینه رد می‌شود.
func TestExpenseValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := expenses.New(db)

	// بدون نقدینگی
	if _, err := svc.Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main",
		Amount: 1000, FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("expense without cash must fail")
	}

	// حساب غیرهزینه
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 100000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot receive cash: %v", err)
	}
	if _, err := svc.Create(ctx, expenses.Request{
		ExpenseAccountCode: "1101", CashAccountID: "cash-main",
		Amount: 1000, FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("non-expense account must be rejected")
	}

	// مبلغ صفر
	if _, err := svc.Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main",
		Amount: 0, FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("zero amount must be rejected")
	}
}

// cashBalance مانده صندوق را از جدول می‌خواند.
func cashBalance(t *testing.T, db *sql.DB, id string) int64 {
	t.Helper()
	var balance int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = ?`, id).Scan(&balance); err != nil {
		t.Fatalf("cannot read cash balance: %v", err)
	}
	return balance
}
