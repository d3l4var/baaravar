package fiscal_test

import (
	"context"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// PERIOD-003: a closed period must never be marked as the current period.
func TestEnsureYearPeriodDoesNotMarkClosedPeriodCurrent(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	if _, err := db.Exec(
		`UPDATE fiscal_periods SET status = 'closed', is_current = 0 WHERE id = ?`,
		testsupport.PeriodID); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	p, err := fiscal.EnsureYearPeriod(ctx, db, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("EnsureYearPeriod failed: %v", err)
	}
	if p.Status != "closed" {
		t.Fatalf("expected closed period returned, got %s", p.Status)
	}
	var current int
	if err := db.QueryRow(`SELECT is_current FROM fiscal_periods WHERE id = ?`, testsupport.PeriodID).Scan(&current); err != nil {
		t.Fatalf("cannot read is_current: %v", err)
	}
	if current != 0 {
		t.Fatal("closed period must not be marked as current")
	}
}

// PERIOD-004: auto-creating the fiscal-year period must not overlap an existing
// custom period that covers part of that year.
func TestEnsureYearPeriodRejectsOverlapWithCustomPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	// دوره سفارشی بخشی از سال ۱۴۰۶ (2027-03-21..2028-03-20) را پوشش می‌دهد ولی
	// تاریخ 2027-06-15 را نه؛ پس ساخت خودکار سالانه با آن هم‌پوشانی می‌کند.
	if _, err := fiscal.CreatePeriod(ctx, db, "دوره سفارشی", "2027-03-21", "2027-04-01"); err != nil {
		t.Fatalf("cannot create custom period: %v", err)
	}
	_, err := fiscal.EnsureYearPeriod(ctx, db, "2027-06-15")
	if err == nil {
		t.Fatal("auto-creating fiscal year overlapping a custom period must be rejected")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict error, got %v", err)
	}
	// نباید دوره هم‌پوشان ساخته شده باشد.
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM fiscal_periods WHERE start_date = '2027-03-21' AND end_date = '2028-03-20'`).Scan(&count); err != nil {
		t.Fatalf("cannot count periods: %v", err)
	}
	if count != 0 {
		t.Fatal("overlapping year period must not be created")
	}
}
