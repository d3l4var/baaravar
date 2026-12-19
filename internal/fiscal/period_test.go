package fiscal_test

import (
	"context"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestForDateFindsPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	p, err := fiscal.ForDate(context.Background(), db, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.ID != testsupport.PeriodID {
		t.Fatalf("expected period %s, got %s", testsupport.PeriodID, p.ID)
	}
	if !p.IsOpen() {
		t.Fatalf("expected open period, got %s", p.Status)
	}
}

func TestForDateOutsideAnyPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	_, err := fiscal.ForDate(context.Background(), db, "2030-05-05")
	if err == nil {
		t.Fatal("expected error for date outside every period")
	}
	if !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		t.Fatalf("expected period_closed code, got %v", err)
	}
}

func TestRequireOpenRejectsClosedPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed' WHERE id = ?`, testsupport.PeriodID); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	_, err := fiscal.RequireOpen(context.Background(), db, testsupport.FinancialDate)
	if err == nil {
		t.Fatal("expected error for closed period")
	}
	if !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		t.Fatalf("expected period_closed, got %v", err)
	}
}

// PERIOD-001: custom periods can be created and overlaps are rejected.
func TestCreateCustomPeriodAndRejectOverlap(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	p, err := fiscal.CreatePeriod(ctx, db, "سال مالی ۱۴۰۶", "2027-03-21", "2028-03-20")
	if err != nil {
		t.Fatalf("cannot create custom period: %v", err)
	}
	if p.Status != "open" || p.StartDate != "2027-03-21" || p.EndDate != "2028-03-20" {
		t.Fatalf("unexpected period: %+v", p)
	}
	found, err := fiscal.ForDate(ctx, db, "2027-06-01")
	if err != nil {
		t.Fatalf("custom period not found by date: %v", err)
	}
	if found.ID != p.ID {
		t.Fatalf("expected period %s, got %s", p.ID, found.ID)
	}

	// هم‌پوشانی کامل و جزئی باید رد شود
	for _, r := range [][2]string{{"2026-01-01", "2027-03-20"}, {"2027-03-21", "2027-04-01"}, {"2028-03-01", "2028-06-01"}} {
		_, err := fiscal.CreatePeriod(ctx, db, "هم‌پوشان", r[0], r[1])
		if err == nil {
			t.Fatalf("expected overlap rejection for %v", r)
		}
		if !domainerrors.Is(err, domainerrors.CodeConflict) {
			t.Fatalf("expected conflict for %v, got %v", r, err)
		}
	}

	// بازه نامعتبر: پایان قبل از شروع
	if _, err := fiscal.CreatePeriod(ctx, db, "نامعتبر", "2028-03-20", "2028-03-01"); err == nil {
		t.Fatal("expected invalid range rejection")
	}
	// بازه یک‌روزه (پایان = شروع) طبق قید جدول رد می‌شود
	if _, err := fiscal.CreatePeriod(ctx, db, "یک‌روزه", "2028-03-21", "2028-03-21"); err == nil {
		t.Fatal("expected single-day range rejection")
	}
	if _, err := fiscal.CreatePeriod(ctx, db, "  ", "2028-03-21", "2028-09-21"); err == nil {
		t.Fatal("expected empty name rejection")
	}
}

// PERIOD-002: empty periods can be resized; periods with posted documents cannot.
func TestUpdatePeriodRules(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	empty, err := fiscal.CreatePeriod(ctx, db, "دوره خالی", "2028-03-21", "2028-09-21")
	if err != nil {
		t.Fatalf("cannot create empty period: %v", err)
	}
	updated, err := fiscal.UpdatePeriod(ctx, db, empty.ID, "دوره ویرایش‌شده", "2028-03-21", "2028-12-21")
	if err != nil {
		t.Fatalf("cannot resize empty period: %v", err)
	}
	if updated.Name != "دوره ویرایش‌شده" || updated.EndDate != "2028-12-21" {
		t.Fatalf("period not updated: %+v", updated)
	}

	// بازه جدید نباید با دوره دیگر هم‌پوشانی داشته باشد
	if _, err := fiscal.UpdatePeriod(ctx, db, empty.ID, "دوره ویرایش‌شده", "2026-06-01", "2028-12-21"); err == nil {
		t.Fatal("expected overlap rejection on update")
	}

	// دوره دارای سند ثبت‌شده: تغییر بازه ممنوع، تغییر نام مجاز
	if _, err := db.Exec(
		`INSERT INTO business_events (id, event_type, source_document_id, source_document_type,
		   occurred_at, financial_date, fiscal_period_id, idempotency_key, content_hash, status, created_at)
		 VALUES ('evt-test-1', 'cash.received', 'doc-1', 'cash_transaction', 1, ?, ?, 'test-key-1', 'hash-1', 'posted', 1)`,
		testsupport.FinancialDate, testsupport.PeriodID); err != nil {
		t.Fatalf("cannot seed business event: %v", err)
	}
	if _, err := fiscal.UpdatePeriod(ctx, db, testsupport.PeriodID, "سال مالی تست", "2020-01-01", "2030-12-31"); err == nil {
		t.Fatal("expected date change rejection for period with posted documents")
	}
	renamed, err := fiscal.UpdatePeriod(ctx, db, testsupport.PeriodID, "سال مالی تست",
		testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("renaming period with posted documents must be allowed: %v", err)
	}
	if renamed.Name != "سال مالی تست" {
		t.Fatalf("name not updated: %+v", renamed)
	}

	// دوره بسته قابل ویرایش نیست
	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed' WHERE id = ?`, empty.ID); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	if _, err := fiscal.UpdatePeriod(ctx, db, empty.ID, "بسته", "2028-03-21", "2028-12-21"); err == nil {
		t.Fatal("expected closed period edit rejection")
	}
}
