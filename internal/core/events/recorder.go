// Package events — ثبت ایدمپوتنت رویدادهای کسب‌وکار
//
// قاعده REV-010: وضعیت processing به‌عنوان وضعیت پایدار ذخیره نمی‌شود.
// ایجاد رویداد، اعمال اثرات و قطعی‌سازی در یک تراکنش انجام می‌شوند؛
// اگر شکست بخورد کل تراکنش Rollback می‌شود و رویداد ناقص باقی نمی‌ماند.
package events

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
)

// RecordResult نتیجه ثبت رویداد
type RecordResult struct {
	EventID  string
	Replayed bool // true یعنی همان کلید با همان محتوا قبلاً پردازش شده و اثر جدیدی نباید ایجاد شود
}

// HashContent هش محتوای درخواست را برای تشخیص تکرار واقعی از تعارض محتوا می‌سازد.
func HashContent(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Record رویداد کسب‌وکار را با کنترل ایدمپوتنسی ثبت می‌کند.
//
// رفتار:
//   - اگر idempotency_key قبلاً با همان content_hash ثبت شده باشد: Replayed=true و
//     شناسه رویداد قبلی برگردانده می‌شود؛ هیچ اثر مالی جدیدی نباید ایجاد شود.
//   - اگر همان کلید با محتوای متفاوت ثبت شده باشد: خطای تعارض (CodeConflict).
//   - در غیر این صورت رویداد و رکورد ایدمپوتنسی در همان تراکنش درج می‌شوند.
func Record(ctx context.Context, tx *sql.Tx, ev BusinessEvent) (RecordResult, error) {
	if ev.ID == "" {
		ev.ID = ids.New("evt")
	}
	if ev.IdempotencyKey == "" {
		return RecordResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"کلید ایدمپوتنسی رویداد الزامی است")
	}
	if ev.ContentHash == "" {
		return RecordResult{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"هش محتوای رویداد الزامی است")
	}
	if !ev.EventType.IsValid() {
		return RecordResult{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"نوع رویداد نامعتبر است", string(ev.EventType))
	}
	if ev.Status == "" {
		ev.Status = EventStatusPosted
	}

	var (
		existingEventID string
		existingHash    string
	)
	err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(event_id, ''), content_hash FROM operation_idempotency WHERE idempotency_key = ?`,
		ev.IdempotencyKey).Scan(&existingEventID, &existingHash)
	switch {
	case err == nil:
		if existingHash != ev.ContentHash {
			return RecordResult{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
				"همین کلید ایدمپوتنسی با محتوای متفاوت قبلاً ثبت شده است",
				ev.IdempotencyKey)
		}
		return RecordResult{EventID: existingEventID, Replayed: true}, nil
	case err != sql.ErrNoRows:
		return RecordResult{}, fmt.Errorf("cannot lookup idempotency key: %w", err)
	}

	now := ev.OccurredAt
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO business_events
		 (id, event_type, source_document_id, source_document_type, occurred_at,
		  financial_date, fiscal_period_id, idempotency_key, content_hash, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, string(ev.EventType), ev.SourceDocumentID, ev.SourceDocType,
		now.UnixMilli(), ev.FinancialDate, ev.FiscalPeriodID,
		ev.IdempotencyKey, ev.ContentHash, string(ev.Status), time.Now().UTC().UnixMilli(),
	); err != nil {
		return RecordResult{}, fmt.Errorf("cannot insert business event: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO operation_idempotency (id, idempotency_key, content_hash, event_id, result, processed_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		ids.New("idem"), ev.IdempotencyKey, ev.ContentHash, ev.ID, "", time.Now().UTC().UnixMilli(),
	); err != nil {
		return RecordResult{}, fmt.Errorf("cannot insert idempotency record: %w", err)
	}

	return RecordResult{EventID: ev.ID, Replayed: false}, nil
}

// MarkReversed رویداد را معکوس‌شده علامت می‌زند و رویداد معکوس را به آن متصل می‌کند.
func MarkReversed(ctx context.Context, tx *sql.Tx, eventID, reversedByEventID string) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE business_events SET status = 'reversed', reversed_by_event_id = ? WHERE id = ?`,
		reversedByEventID, eventID)
	if err != nil {
		return fmt.Errorf("cannot mark event reversed: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot read affected rows: %w", err)
	}
	if n == 0 {
		return domainerrors.NewWithDetail(domainerrors.CodeNotFound, "رویداد یافت نشد", eventID)
	}
	return nil
}

// LogAttempt تلاش ناموفق را در operation_attempt_logs ثبت می‌کند
// (رویداد ناقص ساخته نمی‌شود؛ فقط ردپای تلاش باقی می‌ماند).
func LogAttempt(ctx context.Context, tx *sql.Tx, idempotencyKey, operationType, contentHash string, err error) {
	if tx == nil {
		return
	}
	code, msg := "", ""
	if de, ok := err.(*domainerrors.DomainError); ok {
		code, msg = string(de.Code), de.Message
	} else if err != nil {
		msg = err.Error()
	}
	_, _ = tx.ExecContext(ctx,
		`INSERT INTO operation_attempt_logs
		 (id, idempotency_key, operation_type, attempt_at, success, error_code, error_message, content_hash, duration_ms)
		 VALUES (?, ?, ?, ?, 0, ?, ?, ?, 0)`,
		ids.New("att"), idempotencyKey, operationType, time.Now().UTC().UnixMilli(),
		nullIfEmpty(code), nullIfEmpty(msg), contentHash)
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
