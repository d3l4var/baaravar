package audit_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/audit"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// شماره‌گذاری باید یکتا، پیوسته و مستقل برای هر نوع سند باشد.
func TestNextDocumentNoIsSequentialAndUnique(t *testing.T) {
	db := testsupport.OpenDB(t)

	var numbers []string
	for i := 0; i < 3; i++ {
		tx, err := db.Begin()
		if err != nil {
			t.Fatalf("cannot begin: %v", err)
		}
		no, err := audit.NextDocumentNo(context.Background(), tx, "sale", testsupport.PeriodID, "S-2026", 6)
		if err != nil {
			_ = tx.Rollback()
			t.Fatalf("cannot get document no: %v", err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("cannot commit: %v", err)
		}
		numbers = append(numbers, no)
	}

	want := []string{"S-2026-000001", "S-2026-000002", "S-2026-000003"}
	for i, w := range want {
		if numbers[i] != w {
			t.Fatalf("expected %s at index %d, got %s", w, i, numbers[i])
		}
	}

	// شماره‌گذاری نوع سند دیگر مستقل است
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()
	no, err := audit.NextDocumentNo(context.Background(), tx, "purchase", testsupport.PeriodID, "P-2026", 6)
	if err != nil {
		t.Fatalf("cannot get purchase no: %v", err)
	}
	if no != "P-2026-000001" {
		t.Fatalf("expected independent sequence P-2026-000001, got %s", no)
	}
	_ = sql.ErrNoRows
}
