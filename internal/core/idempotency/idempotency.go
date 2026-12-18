// Package idempotency provides transaction-scoped request replay for financial operations.
package idempotency

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
)

// Key scopes a client-supplied key to one operation family.
func Key(scope, clientKey string) string { return scope + ":" + clientKey }

// Hash returns a stable hash of a JSON-serializable request payload.
func Hash(payload any) (string, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("cannot encode idempotency payload: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// Replay returns the previously committed result, or false when the key is new.
// The lookup must run inside the same transaction as the business operation.
func Replay(ctx context.Context, tx *sql.Tx, key, hash string, dst any) (bool, error) {
	if key == "" {
		return false, nil
	}
	var existingHash, raw string
	err := tx.QueryRowContext(ctx,
		`SELECT content_hash, COALESCE(result, '') FROM operation_idempotency WHERE idempotency_key = ?`, key,
	).Scan(&existingHash, &raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cannot read idempotency record: %w", err)
	}
	if existingHash != hash {
		return false, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این کلید ایدمپوتنسی قبلاً برای درخواست دیگری استفاده شده است", key)
	}
	if raw == "" {
		return false, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"نتیجهٔ عملیات قبلی برای بازپخش در دسترس نیست", key)
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return false, fmt.Errorf("cannot decode stored idempotency result: %w", err)
	}
	return true, nil
}

// Complete stores the response in the business transaction before it commits.
func Complete(ctx context.Context, tx *sql.Tx, key string, result any) error {
	if key == "" {
		return nil
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("cannot encode idempotency result: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE operation_idempotency SET result = ? WHERE idempotency_key = ?`, string(raw), key)
	if err != nil {
		return fmt.Errorf("cannot store idempotency result: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot inspect idempotency update: %w", err)
	}
	if n != 1 {
		return domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"رکورد ایدمپوتنسی عملیات ایجاد نشد", key)
	}
	return nil
}
