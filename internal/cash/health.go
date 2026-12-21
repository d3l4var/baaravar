package cash

import (
	"context"
	"database/sql"
)

// ProjectionMismatchCount تعداد حساب‌هایی را برمی‌گرداند که مانده ذخیره‌شده
// (current_balance) با جمع نشانه‌دار تراکنش‌های قطعی‌شان برابر نیست. برای
// تراکنش adjustment جهت از نوع رویداد (increase/decrease) خوانده می‌شود.
func ProjectionMismatchCount(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM cash_accounts ca
		 WHERE ca.current_balance <> COALESCE((
		       SELECT SUM(CASE
		                    WHEN t.transaction_type IN ('receipt', 'transfer_in', 'pos_settlement') THEN t.amount
		                    WHEN t.transaction_type = 'adjustment'
		                         AND e.event_type = 'cash.adjustment_increase' THEN t.amount
		                    ELSE -t.amount END)
		         FROM cash_transactions t
		         JOIN business_events e ON e.id = t.business_event_id
		        WHERE t.cash_account_id = ca.id AND t.status = 'posted'), 0)`).Scan(&n)
	return n, err
}
