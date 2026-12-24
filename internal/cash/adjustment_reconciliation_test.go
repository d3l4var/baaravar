package cash_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestCashAdjustmentDirectionsReconcileToSubledgerAndLedger(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	service := cash.New(db)
	if _, err := service.AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		ActualBalance: 1000, FinancialDate: testsupport.FinancialDate, Reason: "positive count difference",
	}); err != nil {
		t.Fatalf("record positive adjustment: %v", err)
	}
	if _, err := service.AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		ActualBalance: 400, FinancialDate: testsupport.FinancialDate, Reason: "negative count difference",
	}); err != nil {
		t.Fatalf("record negative adjustment: %v", err)
	}
	if mismatches, err := cash.CheckBalanceConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("adjustment sign must match cash balance: mismatches=%d err=%v", mismatches, err)
	}
	if mismatches, err := cash.CheckLedgerReconciliation(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("adjustments must reconcile to GL: mismatches=%d err=%v", mismatches, err)
	}
}
