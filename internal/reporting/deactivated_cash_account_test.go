package reporting_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestCashFlowRetainsHistoryForDeactivatedCashAccounts(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	bank, err := cash.New(db).CreateAccount(ctx, cash.AccountRequest{
		Name: "حساب بانکی غیرفعال‌شونده", AccountType: "bank",
	})
	if err != nil {
		t.Fatalf("create bank account: %v", err)
	}
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: bank.ID, ContactID: testsupport.CreateCustomer(t, db, "مشتری واریز بانکی"),
		Amount: 1000, FinancialDate: testsupport.FinancialDate,
		Description: "historic bank receipt",
	}); err != nil {
		t.Fatalf("record bank receipt: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE cash_accounts SET is_active = 0 WHERE id = ?", bank.ID); err != nil {
		t.Fatalf("deactivate bank account: %v", err)
	}

	report, err := reporting.New(db).CashFlow(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("read cash flow: %v", err)
	}
	if report.ClosingCash != 1000 {
		t.Fatalf("deactivated account history must remain in cash flow; expected closing cash 1000, got %d", report.ClosingCash)
	}
}
