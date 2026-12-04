// Package audit — ثبت ردپای ممیزی عملیات مالی
package audit

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/core/ids"
)

// Entry یک ردیف ردپای ممیزی
type Entry struct {
	User       string // نام کاربر (اختیاری)
	Action     string // posted | returned | created | updated | deleted | closed | reopened | adjusted
	EntityType string // sale | purchase | cash_transaction | expense | stock_document | product | contact | settings
	EntityID   string
	Reason     string // توضیح/دلیل (اختیاری)
}

// Record ردپای ممیزی را در همان تراکنش عملیات مالی می‌نویسد؛ اگر نوشتن
// ردپا شکست بخورد، کل عملیات برمی‌گردد تا هیچ سند مالی بی‌ردپا نماند.
func Record(ctx context.Context, tx *sql.Tx, e Entry) error {
	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO audit_logs (id, timestamp, user_name, action, entity_type, entity_id, reason, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.New("aud"), now, nullString(e.User), e.Action, e.EntityType, e.EntityID,
		nullString(e.Reason), now,
	); err != nil {
		return fmt.Errorf("cannot insert audit log: %w", err)
	}
	return nil
}

// RecordDB نسخه غیرتراکنشی Record برای عملیات ساده (ایجاد/ویرایش کالا و طرف حساب).
func RecordDB(ctx context.Context, db *sql.DB, e Entry) error {
	now := time.Now().UnixMilli()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO audit_logs (id, timestamp, user_name, action, entity_type, entity_id, reason, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.New("aud"), now, nullString(e.User), e.Action, e.EntityType, e.EntityID,
		nullString(e.Reason), now,
	); err != nil {
		return fmt.Errorf("cannot insert audit log: %w", err)
	}
	return nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
