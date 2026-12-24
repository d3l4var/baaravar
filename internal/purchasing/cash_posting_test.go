package purchasing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestPurchasePaymentUpdatesSelectedBankSubledgerAndPayableAllocation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-PURCHASE-BANK", "کالای خرید بانکی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	bank, err := cash.New(db).CreateAccount(ctx, cash.AccountRequest{
		Name: "حساب بانکی آزمون", AccountType: "bank",
	})
	if err != nil {
		t.Fatalf("create bank account: %v", err)
	}

	result, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 1000}},
		PaidTotal: 2000, CashAccountID: bank.ID,
	})
	if err != nil {
		t.Fatalf("post purchase: %v", err)
	}
	if result.Due != 3000 {
		t.Fatalf("expected payable balance 3000, got %d", result.Due)
	}

	var bankBalance, cashBalance int64
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = ?", bank.ID).Scan(&bankBalance); err != nil {
		t.Fatalf("read bank balance: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'").Scan(&cashBalance); err != nil {
		t.Fatalf("read cash balance: %v", err)
	}
	if bankBalance != -2000 || cashBalance != 0 {
		t.Fatalf("payment channel misclassified: bank=%d cash=%d, want bank=-2000 cash=0", bankBalance, cashBalance)
	}

	var allocations int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM payable_allocations pa JOIN payables p ON p.id = pa.payable_id WHERE p.source_document_id = ? AND pa.allocated_amount = 2000",
		result.PurchaseID).Scan(&allocations); err != nil {
		t.Fatalf("count payable allocations: %v", err)
	}
	if allocations != 1 {
		t.Fatalf("expected one allocation for the same-purchase payment, got %d", allocations)
	}

	if mismatches, err := cash.CheckBalanceConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash subledger consistency: mismatches=%d err=%v", mismatches, err)
	}
	if mismatches, err := cash.CheckLedgerReconciliation(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash-to-GL reconciliation: mismatches=%d err=%v", mismatches, err)
	}
}
