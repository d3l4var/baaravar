package cheques_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestReceivedChequeAllocatesReceivableAndBounceRestoresIt(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CHEQUE-AR", "کالای چک دریافتی", costing.MethodMovingAverage)
	seedChequeSaleInventory(t, db, productID, 2)
	contactID := testsupport.CreateCustomer(t, db, "مشتری چک")
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: contactID, FinancialDate: testsupport.FinancialDate,
		Items:     []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 5000}},
		PaidTotal: 0,
	})
	if err != nil {
		t.Fatalf("post credit sale: %v", err)
	}

	cheque, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: contactID, Amount: 6000,
		DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("create received cheque: %v", err)
	}
	if cheque.AllocatedAmount != 6000 || cheque.UnallocatedAmount != 0 {
		t.Fatalf("cheque allocation totals: allocated=%d unallocated=%d", cheque.AllocatedAmount, cheque.UnallocatedAmount)
	}
	assertReceivableBalance(t, db, sale.SaleID, 4000, 6000, "partial")

	bounced, err := cheques.New(db).Bounce(ctx, cheque.ID)
	if err != nil {
		t.Fatalf("bounce received cheque: %v", err)
	}
	if bounced.AllocatedAmount != 0 || bounced.UnallocatedAmount != 0 {
		t.Fatalf("bounced cheque retained active allocation totals: %d/%d", bounced.AllocatedAmount, bounced.UnallocatedAmount)
	}
	assertReceivableBalance(t, db, sale.SaleID, 10000, 0, "open")
	if mismatches, err := cheques.CheckAllocationConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cheque allocation integrity after bounce: mismatches=%d err=%v", mismatches, err)
	}
}

func TestReceivedChequeExcessIsPrepaymentAndBounceReversesIt(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CHEQUE-AR-EXCESS", "کالای مازاد چک", costing.MethodMovingAverage)
	seedChequeSaleInventory(t, db, productID, 1)
	contactID := testsupport.CreateCustomer(t, db, "مشتری چک مازاد")
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: contactID, FinancialDate: testsupport.FinancialDate,
		Items:     []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
		PaidTotal: 0,
	})
	if err != nil {
		t.Fatalf("post credit sale: %v", err)
	}
	cheque, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: contactID, Amount: 12000,
		DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("create excess received cheque: %v", err)
	}
	if cheque.AllocatedAmount != 10000 || cheque.UnallocatedAmount != 2000 {
		t.Fatalf("excess cheque allocation totals: allocated=%d unallocated=%d", cheque.AllocatedAmount, cheque.UnallocatedAmount)
	}
	assertReceivableBalance(t, db, sale.SaleID, 0, 10000, "settled")
	if got := contactLedgerBalance(t, db, "2300", contactID, false); got != 2000 {
		t.Fatalf("customer prepayment GL balance = %d, want 2000", got)
	}

	if _, err := cheques.New(db).Bounce(ctx, cheque.ID); err != nil {
		t.Fatalf("bounce excess received cheque: %v", err)
	}
	assertReceivableBalance(t, db, sale.SaleID, 10000, 0, "open")
	if got := contactLedgerBalance(t, db, "2300", contactID, false); got != 0 {
		t.Fatalf("customer prepayment after bounce = %d, want 0", got)
	}
	if mismatches, err := cheques.CheckAllocationConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cheque allocation integrity after bounce: mismatches=%d err=%v", mismatches, err)
	}
}

func TestPaidChequeAllocatesPayableAndExcessAsSupplierPrepayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CHEQUE-AP", "کالای چک پرداختی", costing.MethodMovingAverage)
	contactID := testsupport.CreateSupplier(t, db, "تأمین‌کننده چک")
	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: contactID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
	})
	if err != nil {
		t.Fatalf("post credit purchase: %v", err)
	}
	cheque, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
		Direction: "paid", ContactID: contactID, Amount: 12000,
		DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("create paid cheque: %v", err)
	}
	if cheque.AllocatedAmount != 10000 || cheque.UnallocatedAmount != 2000 {
		t.Fatalf("paid cheque allocation totals: allocated=%d unallocated=%d", cheque.AllocatedAmount, cheque.UnallocatedAmount)
	}
	assertPayableBalance(t, db, purchase.PurchaseID, 0, 10000, "settled")
	if got := contactLedgerBalance(t, db, "1401", contactID, true); got != 2000 {
		t.Fatalf("supplier prepayment GL balance = %d, want 2000", got)
	}

	settledCheque, err := cheques.New(db).Settle(ctx, cheque.ID, "cash-main")
	if err != nil {
		t.Fatalf("settle paid cheque: %v", err)
	}
	if settledCheque.AllocatedAmount != 10000 || settledCheque.UnallocatedAmount != 2000 {
		t.Fatalf("settled cheque allocation totals: allocated=%d unallocated=%d", settledCheque.AllocatedAmount, settledCheque.UnallocatedAmount)
	}
	assertPayableBalance(t, db, purchase.PurchaseID, 0, 10000, "settled")
	if mismatches, err := cheques.CheckAllocationConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cheque allocation integrity after settlement: mismatches=%d err=%v", mismatches, err)
	}
}

func TestAllocationHealthCheckFlagsLegacyChequeForReconciliation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	contactID := testsupport.CreateCustomer(t, db, "مشتری قدیمی")
	cheque, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: contactID, Amount: 1000,
		DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("create cheque: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE cheques SET allocation_state = 'legacy_unreconciled' WHERE id = ?", cheque.ID); err != nil {
		t.Fatalf("mark legacy cheque: %v", err)
	}
	if mismatches, err := cheques.CheckAllocationConsistency(ctx, db); err != nil || mismatches != 1 {
		t.Fatalf("legacy cheque must be flagged for reconciliation: mismatches=%d err=%v", mismatches, err)
	}
	if _, err := cheques.New(db).Bounce(ctx, cheque.ID); err == nil {
		t.Fatal("legacy cheque transition must be blocked until allocation reconciliation")
	}
}

func assertReceivableBalance(t *testing.T, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, saleID string, wantBalance, wantAllocated int64, wantStatus string) {
	t.Helper()
	var balance, allocated int64
	var status string
	if err := db.QueryRowContext(context.Background(),
		"SELECT balance, allocated_amount, status FROM receivables WHERE source_document_id = ?", saleID,
	).Scan(&balance, &allocated, &status); err != nil {
		t.Fatalf("read receivable: %v", err)
	}
	if balance != wantBalance || allocated != wantAllocated || status != wantStatus {
		t.Fatalf("receivable state: balance=%d allocated=%d status=%s; want %d/%d/%s",
			balance, allocated, status, wantBalance, wantAllocated, wantStatus)
	}
}

func assertPayableBalance(t *testing.T, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, purchaseID string, wantBalance, wantAllocated int64, wantStatus string) {
	t.Helper()
	var balance, allocated int64
	var status string
	if err := db.QueryRowContext(context.Background(),
		"SELECT balance, allocated_amount, status FROM payables WHERE source_document_id = ?", purchaseID,
	).Scan(&balance, &allocated, &status); err != nil {
		t.Fatalf("read payable: %v", err)
	}
	if balance != wantBalance || allocated != wantAllocated || status != wantStatus {
		t.Fatalf("payable state: balance=%d allocated=%d status=%s; want %d/%d/%s",
			balance, allocated, status, wantBalance, wantAllocated, wantStatus)
	}
}

func contactLedgerBalance(t *testing.T, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, accountCode, contactID string, debitNormal bool) int64 {
	t.Helper()
	sign := "jl.credit - jl.debit"
	if debitNormal {
		sign = "jl.debit - jl.credit"
	}
	var balance int64
	query := "SELECT COALESCE(SUM(" + sign + "), 0) FROM journal_lines jl JOIN accounts a ON a.id = jl.account_id WHERE a.code = ? AND jl.dimension_type = 'contact' AND jl.dimension_ref_id = ?"
	if err := db.QueryRowContext(context.Background(), query, accountCode, contactID).Scan(&balance); err != nil {
		t.Fatalf("read contact ledger balance: %v", err)
	}
	return balance
}

func seedChequeSaleInventory(t *testing.T, db *sql.DB, productID string, quantity int64) {
	t.Helper()
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده موجودی آزمون")
	if _, err := purchasing.New(db).Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: quantity, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed sale inventory: %v", err)
	}
}

func TestBounceRejectsMismatchedReceivableAllocationWithoutPartialReversal(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CHEQUE-AR-CORRUPT", "کالای تخصیص ناسازگار", costing.MethodMovingAverage)
	seedChequeSaleInventory(t, db, productID, 1)
	contactID := testsupport.CreateCustomer(t, db, "مشتری تخصیص ناسازگار")
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: contactID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
	})
	if err != nil {
		t.Fatalf("post credit sale: %v", err)
	}
	cheque, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: contactID, Amount: 5000,
		DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("create received cheque: %v", err)
	}
	// شبیه‌سازی خرابی projection: سابقه تخصیص ۵۰۰۰ است، اما allocated_amount
	// دریافتنی صفر شده است. Bounce نباید این ناسازگاری را بی‌صدا نادیده بگیرد.
	if _, err := db.ExecContext(ctx,
		"UPDATE receivables SET allocated_amount = 0, balance = original_amount, status = 'open' WHERE source_document_id = ?", sale.SaleID); err != nil {
		t.Fatalf("corrupt receivable projection for test: %v", err)
	}
	if _, err := cheques.New(db).Bounce(ctx, cheque.ID); err == nil {
		t.Fatal("bounce must reject mismatched receivable allocation")
	}
	var status, allocationStatus string
	if err := db.QueryRowContext(ctx, "SELECT status FROM cheques WHERE id = ?", cheque.ID).Scan(&status); err != nil {
		t.Fatalf("read cheque status: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT status FROM cheque_allocations WHERE cheque_id = ?", cheque.ID).Scan(&allocationStatus); err != nil {
		t.Fatalf("read allocation status: %v", err)
	}
	if status != "in_hand" || allocationStatus != "active" {
		t.Fatalf("failed bounce must roll back atomically; cheque=%s allocation=%s", status, allocationStatus)
	}
}
