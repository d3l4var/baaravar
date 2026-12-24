package review

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-091: چک دریافتی به ۱۲۰۲ می‌رود (نه صندوق)؛ وصول آن را به ۱۱۰۱
// منتقل می‌کند و برگشت به ۱۲۰۱ برمی‌گرداند.
func TestChequeReceivedCollectAndBounce(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۹۱")
	svc := cheques.New(db)

	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	c, err := svc.Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: customerID, Amount: 50000,
		DueDate: due, ChequeNo: "123456", BankName: "ملت",
		FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cannot create cheque: %v", err)
	}
	if c.Status != "in_hand" {
		t.Fatalf("new cheque must be in_hand, got %s", c.Status)
	}

	net := func(code string) int64 {
		var v int64
		if err := db.QueryRow(
			`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
			   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
			  WHERE jl.account_code=? AND je.status='posted'`, code).Scan(&v); err != nil {
			t.Fatalf("cannot read %s: %v", code, err)
		}
		return v
	}

	if net("1202") != 50000 {
		t.Fatalf("1202 must be 50000 after receiving cheque, got %d", net("1202"))
	}
	// بدون مطالبهٔ باز برای این مشتری، کل مبلغ چک مازاد است و به بستانکاری
	// مشتری (۲۳۰۰) می‌رود؛ ۱۲۰۱ ابتدا بستانکار و سپس با سند پیش‌دریافت
	// بدهکار می‌شود، پس مانده‌اش صفر می‌ماند.
	if net("1201") != 0 {
		t.Fatalf("1201 must be 0 for a prepayment cheque, got %d", net("1201"))
	}
	if net("2300") != -50000 {
		t.Fatalf("2300 (customer prepayment) must be credited 50000, got %d", net("2300"))
	}
	if net("1101") != 0 {
		t.Fatalf("cash must not change before collection, got %d", net("1101"))
	}

	// وصول
	if _, err := svc.Collect(ctx, c.ID, "cash-main"); err != nil {
		t.Fatalf("cannot collect: %v", err)
	}
	if net("1101") != 50000 {
		t.Fatalf("cash must be 50000 after collection, got %d", net("1101"))
	}
	if net("1202") != 0 {
		t.Fatalf("1202 must be cleared after collection, got %d", net("1202"))
	}
	// تعیین تکلیف دوباره رد می‌شود
	if _, err := svc.Collect(ctx, c.ID); err == nil {
		t.Fatal("collecting twice must be rejected")
	}

	// چک دوم: برگشت
	c2, err := svc.Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: customerID, Amount: 20000,
		DueDate: due, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cannot create second cheque: %v", err)
	}
	if _, err := svc.Bounce(ctx, c2.ID); err != nil {
		t.Fatalf("cannot bounce: %v", err)
	}
	if net("1202") != 0 {
		t.Fatalf("1202 must be zero after bounce, got %d", net("1202"))
	}
	// چک اول وصول شده (پیش‌دریافت ۵۰٬۰۰۰ باقی است) و چک دوم برگشت خورده و
	// سند پیش‌دریافتش معکوس شده؛ پس ۱۲۰۱ همچنان صفر و ۲۳۰۰ برابر -۵۰٬۰۰۰ است.
	if net("1201") != 0 {
		t.Fatalf("1201 must be 0 after bounce, got %d", net("1201"))
	}
	if net("2300") != -50000 {
		t.Fatalf("2300 (customer prepayment) must stay -50000, got %d", net("2300"))
	}
}

// REVIEW-092: چک پرداختی به ۲۱۰۲ می‌رود و تسویه آن را از ۱۱۰۱ می‌پردازد.
func TestChequePaidSettle(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۹۲")
	svc := cheques.New(db)

	due := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	c, err := svc.Create(ctx, cheques.CreateRequest{
		Direction: "paid", ContactID: supplierID, Amount: 30000,
		DueDate: due, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cannot create paid cheque: %v", err)
	}

	net := func(code string) int64 {
		var v int64
		if err := db.QueryRow(
			`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
			   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
			  WHERE jl.account_code=? AND je.status='posted'`, code).Scan(&v); err != nil {
			t.Fatalf("cannot read %s: %v", code, err)
		}
		return v
	}
	if net("2102") != -30000 {
		t.Fatalf("2102 must be credited 30000, got %d", net("2102"))
	}
	// بدون بدهی باز نزد این تأمین‌کننده، کل مبلغ چک پیش‌پرداخت است (۱۴۰۱)؛
	// ۲۱۰۱ ابتدا بدهکار و با سند پیش‌پرداخت بستانکار می‌شود، پس صفر می‌ماند.
	if net("2101") != 0 {
		t.Fatalf("2101 must be 0 for a prepayment cheque, got %d", net("2101"))
	}
	if net("1401") != 30000 {
		t.Fatalf("1401 (supplier prepayment) must be debited 30000, got %d", net("1401"))
	}

	if _, err := svc.Settle(ctx, c.ID, "cash-main"); err != nil {
		t.Fatalf("cannot settle: %v", err)
	}
	if net("2102") != 0 {
		t.Fatalf("2102 must be cleared after settle, got %d", net("2102"))
	}
	if net("1101") != -30000 {
		t.Fatalf("cash must be -30000 after settle, got %d", net("1101"))
	}
}

// REVIEW-093: هشدار سررسید چک‌های در جریان (شامل معوق) را برمی‌گرداند.
func TestChequeUpcoming(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۹۳")
	svc := cheques.New(db)

	soon := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	far := time.Now().AddDate(0, 0, 60).Format("2006-01-02")
	overdue := time.Now().AddDate(0, 0, -3).Format("2006-01-02")

	for _, due := range []string{soon, far, overdue} {
		if _, err := svc.Create(ctx, cheques.CreateRequest{
			Direction: "received", ContactID: customerID, Amount: 10000,
			DueDate: due, FinancialDate: testsupport.FinancialDate,
		}); err != nil {
			t.Fatalf("cannot create cheque due %s: %v", due, err)
		}
	}

	rows, err := svc.Upcoming(ctx, 7)
	if err != nil {
		t.Fatalf("cannot list upcoming: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("upcoming must include soon + overdue (2), got %d", len(rows))
	}
}
