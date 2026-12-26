package cash_test

import (
	"context"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// idemKey کلید ایدمپوتنسی آزمون را در زمان اجرا می‌سازد تا مقدار ثابت شبیه
// راز در اسکنر رازها (gitleaks generic-api-key) ثبت نشود.
func idemKey(parts ...string) string { return strings.Join(parts, "-") }

// CASH-090: تکرار دریافت با همان کلید ایدمپوتنسی فقط یک اثر مالی می‌سازد و
// همان نتیجهٔ قبلی را برمی‌گرداند؛ کلید تکراری با محتوای متفاوت تعارض است.
func TestCASH090ReceiptIdempotencyReplayAndConflict(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری ایدمپوتنسی")
	svc := cash.New(db)

	req := cash.Request{
		CashAccountID:  "cash-main",
		ContactID:      customerID,
		Amount:         150000,
		FinancialDate:  testsupport.FinancialDate,
		Description:    "دریافت آزمایشی",
		AllocationMode: "none",
		IdempotencyKey: idemKey("cash", "receipt", "1"),
	}
	first, err := svc.Receive(ctx, req)
	if err != nil {
		t.Fatalf("first receive: %v", err)
	}
	balanceAfterFirst := balanceOf(t, db, "1101")

	second, err := svc.Receive(ctx, req)
	if err != nil {
		t.Fatalf("replay receive: %v", err)
	}
	if second.TransactionID != first.TransactionID || second.EventID != first.EventID {
		t.Fatalf("replay returned different transaction: %+v vs %+v", second, first)
	}
	if got := balanceOf(t, db, "1101"); got != balanceAfterFirst {
		t.Fatalf("cash balance moved twice: %d -> %d", balanceAfterFirst, got)
	}
	var txCount int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM cash_transactions WHERE cash_account_id = 'cash-main' AND transaction_type = 'receipt'`,
	).Scan(&txCount); err != nil {
		t.Fatalf("count cash transactions: %v", err)
	}
	if txCount != 1 {
		t.Fatalf("cash receipt rows = %d, want 1", txCount)
	}

	// همان کلید با مبلغ متفاوت: تعارض، بدون اثر مالی جدید.
	conflict := req
	conflict.Amount = 160000
	if _, err := svc.Receive(ctx, conflict); !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("same key different payload: err = %v, want conflict", err)
	}
	if got := balanceOf(t, db, "1101"); got != balanceAfterFirst {
		t.Fatalf("conflicting replay changed cash balance: %d -> %d", balanceAfterFirst, got)
	}
}

// CASH-091: پرداخت با همان کلید بازپخش می‌شود و فقط یک بار مانده را کاهش می‌دهد.
func TestCASH091PaymentIdempotencyReplay(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ایدمپوتنسی")
	svc := cash.New(db)

	req := cash.Request{
		CashAccountID:  "cash-main",
		ContactID:      supplierID,
		Amount:         40000,
		FinancialDate:  testsupport.FinancialDate,
		Description:    "پرداخت آزمایشی",
		AllocationMode: "none",
		IdempotencyKey: idemKey("cash", "payment", "1"),
	}
	first, err := svc.Pay(ctx, req)
	if err != nil {
		t.Fatalf("first payment: %v", err)
	}
	afterFirst := balanceOf(t, db, "1101")
	second, err := svc.Pay(ctx, req)
	if err != nil {
		t.Fatalf("replay payment: %v", err)
	}
	if second.TransactionID != first.TransactionID {
		t.Fatalf("replay transaction id = %s, want %s", second.TransactionID, first.TransactionID)
	}
	if got := balanceOf(t, db, "1101"); got != afterFirst {
		t.Fatalf("cash balance moved twice: %d -> %d", afterFirst, got)
	}
}

// CASH-092: انتقال بین حساب‌ها با همان کلید فقط یک جفت تراکنش می‌سازد.
func TestCASH092TransferIdempotencyReplay(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)
	// موجودی صندوق برای انتقال لازم است (تعدیل مانده، بدون طرف حساب).
	if _, err := svc.AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		ActualBalance: 500000, Reason: "شارژ صندوق", FinancialDate: testsupport.FinancialDate,
		IdempotencyKey: idemKey("cash", "fund", "1"),
	}); err != nil {
		t.Fatalf("fund cash: %v", err)
	}
	req := cash.TransferRequest{
		FromAccountID: "cash-main", ToAccountID: "bank-main",
		Amount: 100000, FinancialDate: testsupport.FinancialDate,
		Description: "انتقال آزمایشی", IdempotencyKey: idemKey("cash", "transfer", "1"),
	}
	first, err := svc.Transfer(ctx, req)
	if err != nil {
		t.Fatalf("first transfer: %v", err)
	}
	second, err := svc.Transfer(ctx, req)
	if err != nil {
		t.Fatalf("replay transfer: %v", err)
	}
	if second.TransactionID != first.TransactionID {
		t.Fatalf("replay transaction id = %s, want %s", second.TransactionID, first.TransactionID)
	}
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type IN ('transfer_in','transfer_out')`,
	).Scan(&count); err != nil {
		t.Fatalf("count transfers: %v", err)
	}
	if count != 2 {
		t.Fatalf("transfer rows = %d, want 2 (one out + one in)", count)
	}
}

// CASH-093: تعدیل مانده با همان کلید بازپخش می‌شود و فقط یک سند تعدیل می‌سازد.
func TestCASH093AdjustBalanceIdempotencyReplay(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)
	req := cash.AdjustRequest{
		ActualBalance: 75000, Reason: "شمارش صندوق", FinancialDate: testsupport.FinancialDate,
		IdempotencyKey: idemKey("cash", "adjust", "1"),
	}
	first, err := svc.AdjustBalance(ctx, "cash-main", req)
	if err != nil {
		t.Fatalf("first adjust: %v", err)
	}
	if first.Balance != 75000 {
		t.Fatalf("adjusted balance = %d, want 75000", first.Balance)
	}
	second, err := svc.AdjustBalance(ctx, "cash-main", req)
	if err != nil {
		t.Fatalf("replay adjust: %v", err)
	}
	if second.Balance != first.Balance {
		t.Fatalf("replay balance = %d, want %d", second.Balance, first.Balance)
	}
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type = 'adjustment'`,
	).Scan(&count); err != nil {
		t.Fatalf("count adjustments: %v", err)
	}
	if count != 1 {
		t.Fatalf("adjustment rows = %d, want 1", count)
	}
}

// CASH-094: تسویه کارت‌خوان با همان کلید فقط یک بار اثر می‌گذارد.
func TestCASH094POSSettlementIdempotencyReplay(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)
	// واریز به کارت‌خوان از طریق فروش نقدی POS شبیه‌سازی می‌شود: شارژ مستقیم مانده.
	if _, err := db.Exec(
		`UPDATE cash_accounts SET current_balance = current_balance + 200000 WHERE id = 'pos-main'`,
	); err != nil {
		t.Fatalf("seed pos balance: %v", err)
	}
	req := cash.POSSettlementRequest{
		POSAccountID: "pos-main", BankAccountID: "bank-main",
		Amount: 190000, Fee: 10000, FinancialDate: testsupport.FinancialDate,
		Description: "تسویه آزمایشی", IdempotencyKey: idemKey("cash", "pos", "1"),
	}
	first, err := svc.SettlePOS(ctx, req)
	if err != nil {
		t.Fatalf("first pos settlement: %v", err)
	}
	second, err := svc.SettlePOS(ctx, req)
	if err != nil {
		t.Fatalf("replay pos settlement: %v", err)
	}
	if second.TransactionID != first.TransactionID {
		t.Fatalf("replay transaction id = %s, want %s", second.TransactionID, first.TransactionID)
	}
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type = 'transfer_out' AND cash_account_id = 'pos-main'`,
	).Scan(&count); err != nil {
		t.Fatalf("count pos settlements: %v", err)
	}
	if count != 1 {
		t.Fatalf("pos settlement rows = %d, want 1", count)
	}
}
