package cash_test

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// A no-op must not try to acquire a second connection while its transaction
// still owns the only connection in the SQLite pool.
func TestNoopCashAccountOperationsWithSingleConnection(t *testing.T) {
	t.Run("empty account update", func(t *testing.T) {
		db := testsupport.OpenDB(t)
		db.SetMaxOpenConns(1)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		if _, err := cash.New(db).UpdateAccount(ctx, "cash-main", cash.AccountRequest{}); err != nil {
			t.Fatalf("no-op account update should return promptly: %v", err)
		}
	})

	t.Run("unchanged balance adjustment", func(t *testing.T) {
		db := testsupport.OpenDB(t)
		db.SetMaxOpenConns(1)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		if _, err := cash.New(db).AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
			ActualBalance: 0,
			FinancialDate: testsupport.FinancialDate,
			Reason:        "no-op regression",
		}); err != nil {
			t.Fatalf("no-op balance adjustment should return promptly: %v", err)
		}
	})
}
