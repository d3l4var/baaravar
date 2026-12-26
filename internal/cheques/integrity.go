package cheques

import (
	"context"
	"database/sql"
	"fmt"
)

// CheckAllocationConsistency verifies that the allocation totals stored on
// each cheque equal its currently active allocation rows.
func CheckAllocationConsistency(ctx context.Context, db *sql.DB) (int, error) {
	const query = `
SELECT COUNT(*)
  FROM cheques c
 WHERE c.allocation_state = 'legacy_unreconciled'
    OR c.allocated_amount <> COALESCE((
       SELECT SUM(CASE WHEN ca.allocation_type IN ('receivable', 'payable') THEN ca.amount ELSE 0 END)
         FROM cheque_allocations ca WHERE ca.cheque_id = c.id AND ca.status = 'active'
 ), 0)
    OR c.unallocated_amount <> COALESCE((
       SELECT SUM(CASE WHEN ca.allocation_type IN ('customer_prepayment', 'supplier_prepayment') THEN ca.amount ELSE 0 END)
         FROM cheque_allocations ca WHERE ca.cheque_id = c.id AND ca.status = 'active'
 ), 0)`
	var mismatches int
	if err := db.QueryRowContext(ctx, query).Scan(&mismatches); err != nil {
		return 0, fmt.Errorf("cheque allocation consistency check: %w", err)
	}
	return mismatches, nil
}
