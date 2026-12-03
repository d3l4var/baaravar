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
