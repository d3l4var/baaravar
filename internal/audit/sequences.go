// Package audit — شماره‌گذاری اسناد و ردپای ممیزی
//
// شماره‌گذاری یکتا در هر دوره (REV-005): S-1405-000001
package audit

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/d3l4var/baaravar/internal/core/ids"
	"time"
)

// NextDocumentNo شماره بعدی سند را به‌صورت اتمیک می‌گیرد و شمارنده را جلو می‌برد.
// prefix شامل سال است، مثلاً "S-1405". خروجی: "S-1405-000001".
func NextDocumentNo(ctx context.Context, tx *sql.Tx, documentType, fiscalPeriodID, prefix string, padding int) (string, error) {
	if padding <= 0 {
		padding = 6
	}
	var next int64
	err := tx.QueryRowContext(ctx,
		`SELECT next_number FROM document_sequences WHERE document_type = ? AND fiscal_period_id = ?`,
		documentType, fiscalPeriodID).Scan(&next)
	switch {
	case err == sql.ErrNoRows:
		next = 1
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO document_sequences (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
			 VALUES (?, ?, ?, ?, 2, ?, ?)`,
			ids.New("seq"), documentType, fiscalPeriodID, prefix, padding, time.Now().UTC().UnixMilli(),
		); err != nil {
			return "", fmt.Errorf("cannot create document sequence: %w", err)
		}
	case err != nil:
		return "", fmt.Errorf("cannot read document sequence: %w", err)
	default:
		if _, err := tx.ExecContext(ctx,
			`UPDATE document_sequences SET next_number = next_number + 1
			  WHERE document_type = ? AND fiscal_period_id = ?`,
			documentType, fiscalPeriodID,
		); err != nil {
			return "", fmt.Errorf("cannot advance document sequence: %w", err)
		}
	}
	return fmt.Sprintf("%s-%0*d", prefix, padding, next), nil
}
