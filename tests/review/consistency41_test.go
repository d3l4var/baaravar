// Package review — آزمون تعدیل دستی مانده صندوق/بانک (REVIEW-104)
package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-104: تعدیل مانده باید سند متوازن ثبت کند و مانده نمایشی را به عدد
// واقعی برساند؛ افزایش به سایر درآمدها و کاهش به سایر هزینه‌ها می‌رود.
func TestCashBalanceAdjustment(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)

	acc, err := svc.CreateAccount(ctx, cash.AccountRequest{
		Name: "صندوق آزمون تعدیل", AccountType: "cash",
		BankName: "ملت", AccountNo: "123",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}

	// افزایش: 0 → 50,000
	up, err := svc.AdjustBalance(ctx, acc.ID, cash.AdjustRequest{
		IdempotencyKey: "review-104-adjust-up",
		ActualBalance:  50000, Reason: "شمارش اولیه", FinancialDate: testsupport.CloseDate,
	})
	if err != nil {
		t.Fatalf("adjust up: %v", err)
	}
	if up.Balance != 50000 {
		t.Fatalf("balance after increase = %d, want 50000", up.Balance)
	}
	// حساب درآمدی ماهیت بستانکار دارد و در مانده با علامت منفی گزارش می‌شود
	if got := balanceOf(t, db, "4901"); got != -50000 {
		t.Fatalf("other income balance = %d, want -50000", got)
	}

	// کاهش: 50,000 → 20,000
	down, err := svc.AdjustBalance(ctx, acc.ID, cash.AdjustRequest{
		IdempotencyKey: "review-104-adjust-down",
		ActualBalance:  20000, Reason: "کسری صندوق", FinancialDate: testsupport.CloseDate,
	})
	if err != nil {
		t.Fatalf("adjust down: %v", err)
	}
	if down.Balance != 20000 {
		t.Fatalf("balance after decrease = %d, want 20000", down.Balance)
	}
	if got := balanceOf(t, db, "5199"); got != 30000 {
		t.Fatalf("other expense balance = %d, want 30000", got)
	}

	// مانده دفتری حساب صندوق باید برابر مانده نمایشی باشد
	if got := balanceOf(t, db, down.Code); got != 20000 {
		t.Fatalf("ledger balance = %d, want 20000 (نمایش %d)", got, down.Balance)
	}

	assertLedgerIntact(t, db)
}
