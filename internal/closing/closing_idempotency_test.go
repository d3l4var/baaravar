package closing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// FISC-010: closing with an idempotency key replays the stored result and does
// not create a second closing entry.
func TestCloseWithKeyReplaysWithoutDuplicateEntry(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	runProfitableFlow(t, db)
	svc := closing.New(db)

	first, err := svc.CloseWithKey(ctx, testsupport.PeriodID, "پایان دوره", "مدیر", "close-key-1")
	if err != nil {
		t.Fatalf("first close failed: %v", err)
	}
	var entries int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM journal_entries WHERE source_event_type = 'fiscal_period.closed'`).Scan(&entries); err != nil {
		t.Fatalf("cannot count closing entries: %v", err)
	}
	if entries != 1 {
		t.Fatalf("expected 1 closing entry, got %d", entries)
	}

	replay, err := svc.CloseWithKey(ctx, testsupport.PeriodID, "پایان دوره", "مدیر", "close-key-1")
	if err != nil {
		t.Fatalf("replayed close failed: %v", err)
	}
	if replay != first {
		t.Fatalf("replay result mismatch: first=%+v replay=%+v", first, replay)
	}
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM journal_entries WHERE source_event_type = 'fiscal_period.closed'`).Scan(&entries); err != nil {
		t.Fatalf("cannot count closing entries: %v", err)
	}
	if entries != 1 {
		t.Fatalf("replay must not create another closing entry, got %d", entries)
	}

	// همان کلید با دلیل متفاوت باید تعارض محتوا بدهد.
	if _, err := svc.CloseWithKey(ctx, testsupport.PeriodID, "دلیل دیگر", "مدیر", "close-key-1"); err == nil {
		t.Fatal("same key with changed payload must be rejected")
	}
}

// FISC-011: reopen is idempotent with a key and keeps exactly one current period.
func TestReopenWithKeyReplaysAndKeepsSingleCurrentPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	runProfitableFlow(t, db)
	svc := closing.New(db)

	if _, err := svc.CloseWithKey(ctx, testsupport.PeriodID, "پایان دوره", "مدیر", "close-2"); err != nil {
		t.Fatalf("close failed: %v", err)
	}
	if _, err := fiscal.CreatePeriod(ctx, db, "سال بعد", "2027-03-21", "2028-03-20"); err != nil {
		t.Fatalf("cannot create next period: %v", err)
	}
	// دوره بعدی را جاری علامت می‌زنیم تا بررسی کنیم بازگشایی دوره قدیمی آن را
	// هم‌زمان جاری نگه نمی‌دارد.
	if _, err := db.Exec(`UPDATE fiscal_periods SET is_current = CASE WHEN name = 'سال بعد' THEN 1 ELSE 0 END`); err != nil {
		t.Fatalf("cannot mark next period current: %v", err)
	}

	if err := svc.ReopenWithKey(ctx, testsupport.PeriodID, "اصلاح سند", "مدیر", "reopen-2"); err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	// تکرار همان درخواست نباید خطای «فقط دوره بسته قابل بازگشایی است» بدهد.
	if err := svc.ReopenWithKey(ctx, testsupport.PeriodID, "اصلاح سند", "مدیر", "reopen-2"); err != nil {
		t.Fatalf("replayed reopen failed: %v", err)
	}
	var currentCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM fiscal_periods WHERE is_current = 1`).Scan(&currentCount); err != nil {
		t.Fatalf("cannot count current periods: %v", err)
	}
	if currentCount != 1 {
		t.Fatalf("expected exactly one current period, got %d", currentCount)
	}
	var isCurrent int
	if err := db.QueryRow(`SELECT is_current FROM fiscal_periods WHERE id = ?`, testsupport.PeriodID).Scan(&isCurrent); err != nil {
		t.Fatalf("cannot read is_current: %v", err)
	}
	if isCurrent != 1 {
		t.Fatal("reopened period must become the current period")
	}
}
