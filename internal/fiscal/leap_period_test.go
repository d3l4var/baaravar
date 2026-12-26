package fiscal_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestEnsureYearPeriodIncludesEsfand30InLeapYear(t *testing.T) {
	db := testsupport.OpenDB(t)
	period, err := fiscal.EnsureYearPeriod(context.Background(), db, "2030-03-20")
	if err != nil {
		t.Fatalf("ensure 1408 fiscal period: %v", err)
	}
	if period.EndDate != "2030-03-20" {
		t.Fatalf("leap-year period end = %s, want 2030-03-20", period.EndDate)
	}
}
