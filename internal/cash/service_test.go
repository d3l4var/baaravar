package cash_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/cash"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func balanceOf(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	bal, err := accounting.New(db).Balance(context.Background(), code, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read account %s: %v", code, err)
	}
	return bal
}

func creditSale(t *testing.T, db *sql.DB, customerID string, amount int64) (saleID, receivableID string) {
	t.Helper()
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CASH", "کالای نقدی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("cannot seed stock: %v", err)
	}
	qty := amount / 1000
	res, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: qty, UnitPrice: 1000}},
	})
	if err != nil {
		t.Fatalf("cannot post credit sale: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM receivables WHERE source_document_id = ?`, res.SaleID).Scan(&receivableID); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	return res.SaleID, receivableID
}

// CASH-001: دریافت و تخصیص کامل به مطالبه
func TestReceiveSettlesReceivable(t *testing.T) {
	db := testsupport.OpenDB(t)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 300000)

	res, err := cash.New(db).Receive(context.Background(), cash.Request{
		CashAccountID: "cash-main",
		ContactID:     customerID,
		Amount:        300000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 300000}},
	})
	if err != nil {
		t.Fatalf("cannot receive: %v", err)
	}
	if res.Allocated != 300000 || res.Unallocated != 0 {
		t.Fatalf("unexpected allocation result: %+v", res)
	}

	var balance int64
	var status string
	if err := db.QueryRow(`SELECT balance, status FROM receivables WHERE id = ?`, receivableID).
		Scan(&balance, &status); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	if balance != 0 || status != "settled" {
		t.Fatalf("expected settled receivable, got %d/%s", balance, status)
	}
	if got := balanceOf(t, db, "1101"); got != 300000 {
		t.Fatalf("expected cash 300000, got %d", got)
	}
	// دریافتنی: ۳۰۰٬۰۰۰ بدهکار (فروش) − ۳۰۰٬۰۰۰ بستانکار (دریافت) = ۰
	if got := balanceOf(t, db, "1201"); got != 0 {
		t.Fatalf("expected net receivable 0, got %d", got)
	}
}

// CASH-002: دریافت بدون فاکتور → پیش‌دریافت مشتری (نه درآمد)
func TestReceiveWithoutAllocationIsPrepayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	res, err := cash.New(db).Receive(context.Background(), cash.Request{
		CashAccountID: "cash-main",
		ContactID:     customerID,
		Amount:        150000,
		FinancialDate: testsupport.FinancialDate,
		Description:   "پیش‌دریافت",
	})
	if err != nil {
		t.Fatalf("cannot receive prepayment: %v", err)
	}
	if res.Unallocated != 150000 || res.PrepaymentID == "" {
		t.Fatalf("expected prepayment of 150000, got %+v", res)
	}
	if got := balanceOf(t, db, "2300"); got != -150000 {
		t.Fatalf("expected prepayment liability 150000 (credit), got %d", got)
	}
	if got := balanceOf(t, db, "4001"); got != 0 {
		t.Fatalf("prepayment must not create revenue, got %d", got)
	}
}

// CASH-003: تخصیص بیش از مبلغ تراکنش باید رد شود
func TestAllocationExceedingAmountRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 300000)

	_, err := cash.New(db).Receive(context.Background(), cash.Request{
		CashAccountID: "cash-main",
		ContactID:     customerID,
		Amount:        100000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 150000}},
	})
	if err == nil {
		t.Fatal("expected allocation-exceeds error")
	}
	if !domainerrors.Is(err, domainerrors.CodeAllocationExceeds) {
		t.Fatalf("expected allocation_exceeds, got %v", err)
	}
}

// CASH-004: پرداخت بدهی تأمین‌کننده
func TestPaySettlesPayable(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CASH2", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 90000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	var payableID string
	if err := db.QueryRow(`SELECT id FROM payables`).Scan(&payableID); err != nil {
		t.Fatalf("cannot read payable: %v", err)
	}

	res, err := cash.New(db).Pay(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     supplierID,
		Amount:        450000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{PayableID: payableID, Amount: 450000}},
	})
	if err != nil {
		t.Fatalf("cannot pay: %v", err)
	}
	if res.Allocated != 450000 {
		t.Fatalf("expected 450000 allocated, got %d", res.Allocated)
	}
	// پرداختنی: ۴۵۰٬۰۰۰ بستانکار (خرید) − ۴۵۰٬۰۰۰ بدهکار (پرداخت) = ۰
	if got := balanceOf(t, db, "2101"); got != 0 {
		t.Fatalf("expected net payable 0, got %d", got)
	}
	if got := balanceOf(t, db, "1101"); got != -450000 {
		t.Fatalf("expected cash -450000, got %d", got)
	}
}

// CASH-005: تخصیص به مطالبه تسویه‌شده باید رد شود
func TestAllocationToSettledReceivableRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 300000)

	svc := cash.New(db)
	if _, err := svc.Receive(context.Background(), cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 300000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 300000}},
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}

	_, err := svc.Receive(context.Background(), cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 1000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 1000}},
	})
	if err == nil {
		t.Fatal("expected conflict for settled receivable")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
}

// CASH-006: کارت‌خوان به حساب «وجوه در راه» ثبت می‌شود
func TestPosAccountPostsToInTransitAccount(t *testing.T) {
	db := testsupport.OpenDB(t)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 200000)

	if _, err := cash.New(db).Receive(context.Background(), cash.Request{
		CashAccountID: "pos-main", ContactID: customerID, Amount: 200000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 200000}},
	}); err != nil {
		t.Fatalf("cannot receive via pos: %v", err)
	}
	if got := balanceOf(t, db, "1103"); got != 200000 {
		t.Fatalf("expected in-transit POS balance 200000, got %d", got)
	}
	if got := balanceOf(t, db, "1101"); got != 0 {
		t.Fatalf("cash must stay untouched for POS receipt, got %d", got)
	}
}

// CASH-007: تسویه کارت‌خوان با کسر کارمزد — «وجوه در راه» صفر می‌شود.
func TestPOSSettlementWithFee(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 1000000)

	svc := cash.New(db)
	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "pos-main", ContactID: customerID, Amount: 1000000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 1000000}},
	}); err != nil {
		t.Fatalf("cannot receive via pos: %v", err)
	}
	if got := balanceOf(t, db, "1103"); got != 1000000 {
		t.Fatalf("expected in-transit 1000000, got %d", got)
	}

	res, err := svc.SettlePOS(ctx, cash.POSSettlementRequest{
		POSAccountID: "pos-main", BankAccountID: "bank-main",
		Amount: 995000, Fee: 5000,
		FinancialDate: testsupport.FinancialDate,
		Description:   "تسویه کارت‌خوان",
	})
	if err != nil {
		t.Fatalf("cannot settle pos: %v", err)
	}
	if res.TransactionID == "" {
		t.Fatal("settlement must create a transaction")
	}

	if got := balanceOf(t, db, "1103"); got != 0 {
		t.Fatalf("in-transit must be zero after settlement, got %d", got)
	}
	if got := balanceOf(t, db, "1104"); got != 995000 {
		t.Fatalf("expected bank 995000, got %d", got)
	}
	if got := balanceOf(t, db, "5201"); got != 5000 {
		t.Fatalf("expected bank fee expense 5000, got %d", got)
	}

	var posBal, bankBal int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'pos-main'`).Scan(&posBal); err != nil {
		t.Fatalf("cannot read pos balance: %v", err)
	}
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'bank-main'`).Scan(&bankBal); err != nil {
		t.Fatalf("cannot read bank balance: %v", err)
	}
	if posBal != 0 || bankBal != 995000 {
		t.Fatalf("expected pos 0 / bank 995000, got %d/%d", posBal, bankBal)
	}
}

// CASH-008: انتقال بین صندوق و بانک
func TestTransferBetweenCashAccounts(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 400000)

	svc := cash.New(db)
	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 400000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 400000}},
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}

	if _, err := svc.Transfer(ctx, cash.TransferRequest{
		FromAccountID: "cash-main", ToAccountID: "bank-main",
		Amount: 300000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot transfer: %v", err)
	}

	if got := balanceOf(t, db, "1101"); got != 100000 {
		t.Fatalf("expected cash 100000, got %d", got)
	}
	if got := balanceOf(t, db, "1104"); got != 300000 {
		t.Fatalf("expected bank 300000, got %d", got)
	}

	// انتقال به همان حساب باید رد شود
	if _, err := svc.Transfer(ctx, cash.TransferRequest{
		FromAccountID: "cash-main", ToAccountID: "cash-main",
		Amount: 1000, FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("expected error for same-account transfer")
	}
}

// CASH-IDMP-001: retrying the same receipt request replays the original result.
func TestReceiveRequestIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	req := cash.Request{
		IdempotencyKey: "receipt-retry-001",
		CashAccountID:  "cash-main",
		ContactID:      customerID,
		Amount:         50000,
		FinancialDate:  testsupport.FinancialDate,
		Description:    "تست ایدمپوتنسی",
	}

	first, err := cash.New(db).Receive(ctx, req)
	if err != nil {
		t.Fatalf("first receipt failed: %v", err)
	}
	second, err := cash.New(db).Receive(ctx, req)
	if err != nil {
		t.Fatalf("receipt replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return the original result: first=%+v second=%+v", first, second)
	}

	var transactionCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type = 'receipt'`).Scan(&transactionCount); err != nil {
		t.Fatalf("cannot count receipts: %v", err)
	}
	if transactionCount != 1 {
		t.Fatalf("expected one cash transaction after retry, got %d", transactionCount)
	}
	if got := balanceOf(t, db, "1101"); got != 50000 {
		t.Fatalf("expected cash balance 50000 after retry, got %d", got)
	}
}

// CASH-IDMP-002: reusing a request key with a different payload must conflict.
func TestReceiveRequestIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	req := cash.Request{
		IdempotencyKey: "receipt-conflict-001",
		CashAccountID:  "cash-main",
		ContactID:      customerID,
		Amount:         50000,
		FinancialDate:  testsupport.FinancialDate,
	}
	if _, err := cash.New(db).Receive(ctx, req); err != nil {
		t.Fatalf("first receipt failed: %v", err)
	}

	req.Amount = 60000
	_, err := cash.New(db).Receive(ctx, req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
}

// CASH-IDMP-003: retrying a transfer request replays the result and moves money once.
func TestTransferRequestIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 400000)

	svc := cash.New(db)
	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 400000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 400000}},
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}
	req := cash.TransferRequest{
		IdempotencyKey: "transfer-retry-001",
		FromAccountID:  "cash-main", ToAccountID: "bank-main",
		Amount: 300000, FinancialDate: testsupport.FinancialDate,
		Description: "انتقال تکراری",
	}
	first, err := svc.Transfer(ctx, req)
	if err != nil {
		t.Fatalf("first transfer failed: %v", err)
	}
	second, err := svc.Transfer(ctx, req)
	if err != nil {
		t.Fatalf("transfer replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return the original result: first=%+v second=%+v", first, second)
	}

	var txCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type IN ('transfer_out','transfer_in')`).Scan(&txCount); err != nil {
		t.Fatalf("cannot count transfer transactions: %v", err)
	}
	if txCount != 2 {
		t.Fatalf("expected one transfer (2 rows: out+in) after retry, got %d", txCount)
	}
	if got := balanceOf(t, db, "1101"); got != 100000 {
		t.Fatalf("expected cash 100000 after retry, got %d", got)
	}
	if got := balanceOf(t, db, "1104"); got != 300000 {
		t.Fatalf("expected bank 300000 after retry, got %d", got)
	}
}

// CASH-IDMP-004: reusing a transfer key with a different payload must conflict.
func TestTransferRequestIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 400000)

	svc := cash.New(db)
	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 400000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 400000}},
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}
	req := cash.TransferRequest{
		IdempotencyKey: "transfer-conflict-001",
		FromAccountID:  "cash-main", ToAccountID: "bank-main",
		Amount: 100000, FinancialDate: testsupport.FinancialDate,
	}
	if _, err := svc.Transfer(ctx, req); err != nil {
		t.Fatalf("first transfer failed: %v", err)
	}
	req.Amount = 150000
	_, err := svc.Transfer(ctx, req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	if got := balanceOf(t, db, "1104"); got != 100000 {
		t.Fatalf("conflict must not move money: expected bank 100000, got %d", got)
	}
}

// CASH-IDMP-005: retrying a POS settlement replays the result and settles once.
func TestPOSSettlementRequestIdempotencyReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 1000000)

	svc := cash.New(db)
	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "pos-main", ContactID: customerID, Amount: 1000000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 1000000}},
	}); err != nil {
		t.Fatalf("cannot receive via pos: %v", err)
	}
	req := cash.POSSettlementRequest{
		IdempotencyKey: "pos-settle-retry-001",
		POSAccountID:   "pos-main", BankAccountID: "bank-main",
		Amount: 995000, Fee: 5000,
		FinancialDate: testsupport.FinancialDate,
		Description:   "تسویه تکراری",
	}
	first, err := svc.SettlePOS(ctx, req)
	if err != nil {
		t.Fatalf("first settlement failed: %v", err)
	}
	second, err := svc.SettlePOS(ctx, req)
	if err != nil {
		t.Fatalf("settlement replay failed: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return the original result: first=%+v second=%+v", first, second)
	}

	var txCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type IN ('transfer_out','transfer_in')`).Scan(&txCount); err != nil {
		t.Fatalf("cannot count settlement transactions: %v", err)
	}
	if txCount != 2 {
		t.Fatalf("expected one settlement (2 rows: out+in) after retry, got %d", txCount)
	}
	if got := balanceOf(t, db, "1103"); got != 0 {
		t.Fatalf("in-transit must be zero after replay, got %d", got)
	}
	if got := balanceOf(t, db, "1104"); got != 995000 {
		t.Fatalf("expected bank 995000 after replay, got %d", got)
	}
	if got := balanceOf(t, db, "5201"); got != 5000 {
		t.Fatalf("expected bank fee 5000 once, got %d", got)
	}
}

// CASH-IDMP-006: reusing a settlement key with a different payload must conflict.
func TestPOSSettlementRequestIdempotencyRejectsChangedPayload(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	_, receivableID := creditSale(t, db, customerID, 1000000)

	svc := cash.New(db)
	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "pos-main", ContactID: customerID, Amount: 1000000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 1000000}},
	}); err != nil {
		t.Fatalf("cannot receive via pos: %v", err)
	}
	req := cash.POSSettlementRequest{
		IdempotencyKey: "pos-settle-conflict-001",
		POSAccountID:   "pos-main", BankAccountID: "bank-main",
		Amount: 990000, Fee: 10000,
		FinancialDate: testsupport.FinancialDate,
	}
	if _, err := svc.SettlePOS(ctx, req); err != nil {
		t.Fatalf("first settlement failed: %v", err)
	}
	req.Fee = 5000
	req.Amount = 995000
	_, err := svc.SettlePOS(ctx, req)
	if err == nil {
		t.Fatal("expected conflict when reusing key with changed payload")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
	if got := balanceOf(t, db, "1104"); got != 990000 {
		t.Fatalf("conflict must not settle again: expected bank 990000, got %d", got)
	}
}


// CASH-IDMP-007: retrying a balance adjustment after later activity must replay,
// not re-apply the old target balance.
func TestAdjustBalanceIdempotencyReplaysAfterSubsequentMovement(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)
	req := cash.AdjustRequest{
		IdempotencyKey: "cash-adjust-retry-001",
		ActualBalance:  100000,
		Reason:         "شمارش صندوق",
		FinancialDate:  testsupport.FinancialDate,
	}
	first, err := svc.AdjustBalance(ctx, "cash-main", req)
	if err != nil {
		t.Fatalf("first adjustment failed: %v", err)
	}
	if first.Balance != 100000 {
		t.Fatalf("expected adjustment snapshot 100000, got %d", first.Balance)
	}
	if _, err := svc.Transfer(ctx, cash.TransferRequest{
		IdempotencyKey: "cash-adjust-follow-up-transfer",
		FromAccountID:  "cash-main",
		ToAccountID:    "bank-main",
		Amount:         30000,
		FinancialDate:  testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("follow-up transfer failed: %v", err)
	}

	replay, err := svc.AdjustBalance(ctx, "cash-main", req)
	if err != nil {
		t.Fatalf("adjustment replay failed: %v", err)
	}
	if replay.Balance != first.Balance {
		t.Fatalf("replay must return original result: first=%+v replay=%+v", first, replay)
	}
	var current int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&current); err != nil {
		t.Fatalf("cannot read cash balance: %v", err)
	}
	if current != 70000 {
		t.Fatalf("retry must not re-apply old target balance; expected 70000, got %d", current)
	}
	var adjustments int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type = 'adjustment'`).Scan(&adjustments); err != nil {
		t.Fatalf("cannot count adjustments: %v", err)
	}
	if adjustments != 1 {
		t.Fatalf("expected one adjustment after replay, got %d", adjustments)
	}
}


// CASH-REBUILD-001: adjustment direction must survive a cash-balance rebuild.
func TestRebuildBalancesPreservesAdjustmentDirection(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := cash.New(db)
	if _, err := svc.AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		IdempotencyKey: "rebuild-adjust-in",
		ActualBalance:  50000,
		FinancialDate:  testsupport.FinancialDate,
		Reason:         "افزایش",
	}); err != nil {
		t.Fatalf("increase adjustment failed: %v", err)
	}
	if _, err := svc.AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		IdempotencyKey: "rebuild-adjust-out",
		ActualBalance:  20000,
		FinancialDate:  testsupport.FinancialDate,
		Reason:         "کاهش",
	}); err != nil {
		t.Fatalf("decrease adjustment failed: %v", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("cannot begin rebuild transaction: %v", err)
	}
	mismatches, err := svc.RebuildBalances(ctx, tx)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("rebuild failed: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("cannot commit rebuild: %v", err)
	}
	if mismatches != 0 {
		t.Fatalf("expected no mismatch before rebuild, got %d", mismatches)
	}
	var got int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&got); err != nil {
		t.Fatalf("cannot read rebuilt balance: %v", err)
	}
	if got != 20000 {
		t.Fatalf("expected rebuilt balance 20000 after +50000/-30000, got %d", got)
	}
}
