package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/categories"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-102: مدیریت حساب‌های صندوق/بانک — ایجاد با کد دفتر کل درست،
// تغییر نام، ممنوعیت تغییر نوع حساب دارای مانده، و حذف فقط برای حساب
// بدون مانده و بدون تراکنش.
func TestCashAccountCRUD(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)

	a, err := svc.CreateAccount(ctx, cash.AccountRequest{Name: "بانک ملت", AccountType: "bank"})
	if err != nil {
		t.Fatalf("cannot create account: %v", err)
	}
	if a.Code == "" || a.Code == "1101" || a.Code == "1103" || a.Code == "1104" {
		t.Fatalf("new account must get its own ledger code, got %s", a.Code)
	}
	if a.Balance != 0 || !a.IsActive {
		t.Fatalf("new account must be active with zero balance: %+v", a)
	}

	// نوع نامعتبر
	if _, err := svc.CreateAccount(ctx, cash.AccountRequest{Name: "x", AccountType: "crypto"}); err == nil {
		t.Fatal("invalid account type must be rejected")
	}
	// نام خالی
	if _, err := svc.CreateAccount(ctx, cash.AccountRequest{Name: "  ", AccountType: "cash"}); err == nil {
		t.Fatal("empty name must be rejected")
	}

	// تغییر نام
	upd, err := svc.UpdateAccount(ctx, a.ID, cash.AccountRequest{Name: "بانک ملت مرکزی"})
	if err != nil {
		t.Fatalf("cannot rename account: %v", err)
	}
	if upd.Name != "بانک ملت مرکزی" {
		t.Fatalf("rename not applied: %+v", upd)
	}

	// حساب دارای مانده حذف نمی‌شود
	if _, err := db.Exec(`UPDATE cash_accounts SET current_balance = 5000 WHERE id = ?`, a.ID); err != nil {
		t.Fatalf("cannot set balance: %v", err)
	}
	if err := svc.DeleteAccount(ctx, a.ID); err == nil {
		t.Fatal("deleting an account with balance must fail")
	}

	// مانده صفر شد ولی تراکنش دارد → حذف رد می‌شود
	if _, err := db.Exec(`UPDATE cash_accounts SET current_balance = 0 WHERE id = ?`, a.ID); err != nil {
		t.Fatalf("cannot reset balance: %v", err)
	}
	// یک رویداد واقعی می‌سازیم تا کلید خارجی تراکنش نقدی معتبر باشد
	if _, err := db.Exec(
		`INSERT INTO business_events
		 (id, event_type, source_document_id, source_document_type, occurred_at,
		  financial_date, fiscal_period_id, idempotency_key, content_hash, status, created_at)
		 VALUES ('evt-test-ct', 'cash.received', 'ct-test', 'cash_transaction', 0,
		         '2026-01-01', 'fp-test-2026', 'test:ct', 'hash', 'posted', 0)`); err != nil {
		t.Fatalf("cannot seed business event: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO cash_transactions
		 (id, business_event_id, cash_account_id, transaction_type, amount, transaction_date,
		  fiscal_period_id, status, created_at)
		 VALUES ('ct-test', 'evt-test-ct', ?, 'receipt', 1000, '2026-01-01', 'fp-test-2026', 'posted', 0)`,
		a.ID); err != nil {
		t.Fatalf("cannot seed cash transaction: %v", err)
	}
	if err := svc.DeleteAccount(ctx, a.ID); err == nil {
		t.Fatal("deleting an account with transactions must fail")
	}

	// غیرفعال‌سازی همیشه مجاز است و حساب برای فعال‌سازی دوباره می‌ماند
	if err := svc.DeactivateAccount(ctx, a.ID); err != nil {
		t.Fatalf("deactivation must always succeed: %v", err)
	}
	list, err := svc.Accounts(ctx)
	if err != nil {
		t.Fatalf("cannot list accounts: %v", err)
	}
	found := false
	for _, x := range list {
		if x.ID == a.ID {
			found = true
			if x.IsActive {
				t.Fatal("deactivated account must be inactive")
			}
		}
	}
	if !found {
		t.Fatal("inactive account should stay visible for reactivation")
	}

	// حذف فیزیکی فقط برای حساب بدون تراکنش مجاز است
	b, err := svc.CreateAccount(ctx, cash.AccountRequest{Name: "صندوق دوم", AccountType: "cash"})
	if err != nil {
		t.Fatalf("cannot create second account: %v", err)
	}
	if b.Code == a.Code {
		t.Fatalf("each account needs a unique ledger code, both %s", b.Code)
	}
	if err := svc.DeleteAccount(ctx, b.ID); err != nil {
		t.Fatalf("deleting empty account must succeed: %v", err)
	}
	list, err = svc.Accounts(ctx)
	if err != nil {
		t.Fatalf("cannot list accounts: %v", err)
	}
	for _, x := range list {
		if x.ID == b.ID {
			t.Fatal("hard-deleted account must not appear in the list")
		}
	}
}

// REVIEW-103: کد دسته‌بندی اختیاری است و در صورت خالی‌بودن خودکار ساخته می‌شود.
func TestCategoryAutoCode(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := categories.New(db)

	c1, err := svc.Create(ctx, "", "لبنیات", "")
	if err != nil {
		t.Fatalf("cannot create category without code: %v", err)
	}
	if c1.Code == "" {
		t.Fatal("auto-generated code must not be empty")
	}
	c2, err := svc.Create(ctx, "", "نوشیدنی", "")
	if err != nil {
		t.Fatalf("cannot create second category: %v", err)
	}
	if c2.Code == c1.Code {
		t.Fatalf("auto codes must be unique, both %s", c1.Code)
	}
	// نام خالی رد می‌شود
	if _, err := svc.Create(ctx, "", "  ", ""); err == nil {
		t.Fatal("empty name must be rejected")
	}
}
