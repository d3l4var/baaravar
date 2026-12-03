package events_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func newEvent(key, hash string) events.BusinessEvent {
	return events.BusinessEvent{
		EventType:        events.EventTypeSalePosted,
		SourceDocumentID: "sale-1",
		SourceDocType:    "sale",
		OccurredAt:       time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC),
		FinancialDate:    testsupport.FinancialDate,
		FiscalPeriodID:   testsupport.PeriodID,
		IdempotencyKey:   key,
		ContentHash:      hash,
	}
}

// IDMP-001: ثبت دوباره همان عملیات نباید اثر مالی تکراری ایجاد کند.
func TestRecordIsIdempotent(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	var first events.RecordResult
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		res, err := events.Record(ctx, tx, newEvent("sale.posted:sale-1", "hash-a"))
		first = res
		return err
	})
	if first.Replayed {
		t.Fatal("first record must not be a replay")
	}
	if first.EventID == "" {
		t.Fatal("event id must be set")
	}

	var second events.RecordResult
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		res, err := events.Record(ctx, tx, newEvent("sale.posted:sale-1", "hash-a"))
		second = res
		return err
	})
	if !second.Replayed {
		t.Fatal("second record with same key and hash must be a replay")
	}
	if second.EventID != first.EventID {
		t.Fatalf("replay must return the original event id: %s != %s", second.EventID, first.EventID)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM business_events`).Scan(&count); err != nil {
		t.Fatalf("cannot count events: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 business event, got %d", count)
	}
}

func TestRecordRejectsSameKeyWithDifferentContent(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		_, err := events.Record(ctx, tx, newEvent("sale.posted:sale-1", "hash-a"))
		return err
	})

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()
	_, err = events.Record(ctx, tx, newEvent("sale.posted:sale-1", "hash-b"))
	if err == nil {
		t.Fatal("expected conflict error for same key with different content")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}
}

func TestRecordRejectsUnknownEventType(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	ev := newEvent("bad:1", "hash")
	ev.EventType = events.EventType("sale.unknown")

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()
	if _, err := events.Record(ctx, tx, ev); err == nil {
		t.Fatal("expected validation error for unknown event type")
	}
}

func TestHashContentDistinguishesInputs(t *testing.T) {
	a := events.HashContent("sale-1", "1200000")
	b := events.HashContent("sale-1", "1200001")
	if a == b {
		t.Fatal("different content must produce different hashes")
	}
	if a != events.HashContent("sale-1", "1200000") {
		t.Fatal("same content must produce the same hash")
	}
}
