package sales_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestSaleReceiptUpdatesSelectedPOSSubledgerOnly(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-SALE-POS", "کالای فروش کارت‌خوان", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed purchase: %v", err)
	}

	pos, err := cash.New(db).CreateAccount(ctx, cash.AccountRequest{
		Name: "کارت‌خوان آزمون", AccountType: "pos",
	})
	if err != nil {
		t.Fatalf("create POS account: %v", err)
	}

	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 1500}},
		PaidTotal:     3000, CashAccountID: pos.ID,
	}); err != nil {
		t.Fatalf("post POS sale: %v", err)
	}

	var posBalance, cashBalance int64
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = ?", pos.ID).Scan(&posBalance); err != nil {
		t.Fatalf("read POS balance: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'").Scan(&cashBalance); err != nil {
		t.Fatalf("read cash balance: %v", err)
	}
	if posBalance != 3000 || cashBalance != 0 {
		t.Fatalf("payment channel misclassified: POS=%d cash=%d, want POS=3000 cash=0", posBalance, cashBalance)
	}

	var movements int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM cash_transactions WHERE cash_account_id = ? AND transaction_type = 'receipt' AND amount = 3000",
		pos.ID).Scan(&movements); err != nil {
		t.Fatalf("count POS subledger movements: %v", err)
	}
	if movements != 1 {
		t.Fatalf("expected one POS receipt movement, got %d", movements)
	}

	if mismatches, err := cash.CheckBalanceConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash subledger consistency: mismatches=%d err=%v", mismatches, err)
	}
	if mismatches, err := cash.CheckLedgerReconciliation(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash-to-GL reconciliation: mismatches=%d err=%v", mismatches, err)
	}
}


func TestCashSaleUpdatesCashSubledgerAndGeneralLedger(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-SALE-CASH", "کالای فروش نقدی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed purchase: %v", err)
	}

	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 1500}},
		PaidTotal:     3000,
	}); err != nil {
		t.Fatalf("post cash sale: %v", err)
	}

	var cashBalance, posBalance int64
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'").Scan(&cashBalance); err != nil {
		t.Fatalf("read cash balance: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = 'pos-main'").Scan(&posBalance); err != nil {
		t.Fatalf("read POS balance: %v", err)
	}
	if cashBalance != 3000 || posBalance != 0 {
		t.Fatalf("cash sale channel mismatch: cash=%d POS=%d, want cash=3000 POS=0", cashBalance, posBalance)
	}
	if mismatches, err := cash.CheckBalanceConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash subledger consistency after cash sale: mismatches=%d err=%v", mismatches, err)
	}
	if mismatches, err := cash.CheckLedgerReconciliation(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash-to-GL reconciliation after cash sale: mismatches=%d err=%v", mismatches, err)
	}
}
