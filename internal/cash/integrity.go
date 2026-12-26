package cash

import (
	"context"
	"database/sql"
	"fmt"
)

// CheckBalanceConsistency compares each cash subledger balance with the
// signed sum of its posted cash transactions. Adjustment direction comes
// from the originating business event, not from transaction_type alone.
func CheckBalanceConsistency(ctx context.Context, db *sql.DB) (int, error) {
	const query = `
SELECT COUNT(*)
  FROM cash_accounts ca
 WHERE ca.current_balance <> COALESCE((
       SELECT SUM(CASE
           WHEN t.transaction_type IN ('receipt', 'transfer_in', 'pos_settlement') THEN t.amount
           WHEN t.transaction_type IN ('payment', 'transfer_out') THEN -t.amount
           WHEN t.transaction_type = 'adjustment' AND be.event_type = 'cash.adjustment_increase' THEN t.amount
           WHEN t.transaction_type = 'adjustment' AND be.event_type = 'cash.adjustment_decrease' THEN -t.amount
           ELSE 0
       END)
         FROM cash_transactions t
         LEFT JOIN business_events be ON be.id = t.business_event_id
        WHERE t.cash_account_id = ca.id AND t.status = 'posted'
 ), 0)`
	var mismatches int
	if err := db.QueryRowContext(ctx, query).Scan(&mismatches); err != nil {
		return 0, fmt.Errorf("cash subledger consistency check: %w", err)
	}
	return mismatches, nil
}

// CheckLedgerReconciliation compares the aggregate cash subledger balance
// for each mapped GL account with its debit-normal general-ledger balance.
func CheckLedgerReconciliation(ctx context.Context, db *sql.DB) (int, error) {
	const query = `
SELECT COUNT(*)
  FROM (
       SELECT ca.account_code,
              SUM(ca.current_balance) AS subledger_balance,
              COALESCE((
                  SELECT SUM(jl.debit - jl.credit)
                    FROM journal_lines jl
                    JOIN accounts a ON a.id = jl.account_id
                   WHERE a.code = ca.account_code
              ), 0) AS ledger_balance
         FROM cash_accounts ca
        GROUP BY ca.account_code
       HAVING subledger_balance <> ledger_balance
  )`
	var mismatches int
	if err := db.QueryRowContext(ctx, query).Scan(&mismatches); err != nil {
		return 0, fmt.Errorf("cash-to-ledger reconciliation check: %w", err)
	}
	return mismatches, nil
}
