package accounting_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func recordEvent(t *testing.T, db *sql.DB, key string, et events.EventType, docType, docID string) string {
	t.Helper()
	var eventID string
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		res, err := events.Record(context.Background(), tx, events.BusinessEvent{
			EventType:        et,
			SourceDocumentID: docID,
			SourceDocType:    docType,
			OccurredAt:       time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC),
			FinancialDate:    testsupport.FinancialDate,
			FiscalPeriodID:   testsupport.PeriodID,
			IdempotencyKey:   key,
			ContentHash:      events.HashContent(key),
		})
		eventID = res.EventID
		return err
	})
	return eventID
}

func seedRule(t *testing.T, db *sql.DB, eventType string, lines []struct {
	Code, Entry, Source string
}) {
	t.Helper()
	now := time.Now().UTC().UnixMilli()
	ruleID := ids.New("pr")
	etID := ids.New("aet")
	if _, err := db.Exec(
		`INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
		 VALUES (?, ?, 'قاعده تست', 1, 1, ?)`, etID, eventType, now); err != nil {
		t.Fatalf("cannot seed event type: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO posting_rules (id, event_type_code, version, effective_from, is_active, created_at)
		 VALUES (?, ?, 1, '2026-01-01', 1, ?)`, ruleID, eventType, now); err != nil {
		t.Fatalf("cannot seed posting rule: %v", err)
	}
	for i, l := range lines {
		if _, err := db.Exec(
			`INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, 100, ?)`,
			ids.New("prl"), ruleID, i+1, l.Code, l.Entry, l.Source, now); err != nil {
			t.Fatalf("cannot seed posting rule line: %v", err)
		}
	}
}

// ACC-001: سند نامتوازن باید رد شود.
func TestACC001UnbalancedEntryIsRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	seedRule(t, db, "test.unbalanced", []struct{ Code, Entry, Source string }{
		{"1101", "debit", "fixed"},
		{"4001", "credit", "fixed"},
	})
	// factor خط fixed به‌عنوان مبلغ ثابت تفسیر می‌شود؛ برای نامتوازن‌سازی
	// از دو خط با منبع event_amount و factor متفاوت استفاده می‌کنیم.
	if _, err := db.Exec(`UPDATE posting_rule_lines SET amount_factor = 100 WHERE entry_type = 'debit'`); err != nil {
		t.Fatalf("cannot update rule: %v", err)
	}
	if _, err := db.Exec(`UPDATE posting_rule_lines SET amount_factor = 80 WHERE entry_type = 'credit'`); err != nil {
		t.Fatalf("cannot update rule: %v", err)
	}

	eventID := recordEvent(t, db, "test.unbalanced:1", events.EventTypeStockAdjusted, "stock_document", "sd-1")
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()
	_, err = engine.Post(context.Background(), tx, accounting.PostRequest{
		EventID:       eventID,
		EventType:     "test.unbalanced",
		FinancialDate: testsupport.FinancialDate,
	})
	if err == nil {
		t.Fatal("expected unbalanced journal error")
	}
	if !domainerrors.Is(err, domainerrors.CodeUnbalancedJournal) {
		t.Fatalf("expected unbalanced_journal code, got %v", err)
	}
}

// ACC-002: فروش نقدی — صندوق بدهکار، درآمد بستانکار.
func TestACC002CashSalePosting(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	eventID := recordEvent(t, db, "sale.posted:sale-1", events.EventTypeSalePosted, "sale", "sale-1")

	var entryID string
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		id, err := engine.Post(context.Background(), tx, accounting.PostRequest{
			EventID:            eventID,
			EventType:          "sale.posted",
			FinancialDate:      testsupport.FinancialDate,
			Description:        "فروش نقدی",
			Amounts:            accounting.Amounts{Subtotal: 1000000, Total: 1000000, Amount: 1000000},
			SourceDocumentID:   "sale-1",
			SourceDocumentType: "sale",
		})
		entryID = id
		return err
	})
	if entryID == "" {
		t.Fatal("journal entry id must be set")
	}

	cash, err := engine.Balance(context.Background(), "1101", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read cash balance: %v", err)
	}
	if cash != 1000000 {
		t.Fatalf("expected cash debit 1000000, got %d", cash)
	}
	revenue, err := engine.Balance(context.Background(), "4001", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read revenue balance: %v", err)
	}
	if revenue != -1000000 {
		t.Fatalf("expected revenue credit 1000000 (balance -1000000), got %d", revenue)
	}
	debit, credit, err := engine.TrialBalance(context.Background(), testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance must be equal: %d != %d", debit, credit)
	}
}

// ACC-003: فروش نسیه — دریافتنی مشتری بدهکار می‌شود.
func TestACC003CreditSalePosting(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	// قاعده sale.credit_posted در Migration 0015 وارد شده است.
	eventID := recordEvent(t, db, "sale.posted:sale-2", events.EventTypeSalePosted, "sale", "sale-2")

	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		_, err := engine.Post(context.Background(), tx, accounting.PostRequest{
			EventID:       eventID,
			EventType:     "sale.credit_posted",
			FinancialDate: testsupport.FinancialDate,
			Amounts:       accounting.Amounts{Subtotal: 500000, Total: 500000, Amount: 500000},
		})
		return err
	})

	recv, err := engine.Balance(context.Background(), "1201", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read receivable balance: %v", err)
	}
	if recv != 500000 {
		t.Fatalf("expected receivable 500000, got %d", recv)
	}
	cash, err := engine.Balance(context.Background(), "1101", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read cash balance: %v", err)
	}
	if cash != 0 {
		t.Fatalf("credit sale must not touch cash, got %d", cash)
	}
}

// ثبت در دوره بسته باید رد شود.
func TestPostingIntoClosedPeriodIsRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed' WHERE id = ?`, testsupport.PeriodID); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	eventID := recordEvent(t, db, "sale.posted:sale-3", events.EventTypeSalePosted, "sale", "sale-3")

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()
	_, err = engine.Post(context.Background(), tx, accounting.PostRequest{
		EventID:       eventID,
		EventType:     "sale.posted",
		FinancialDate: testsupport.FinancialDate,
		Amounts:       accounting.Amounts{Subtotal: 1000, Total: 1000, Amount: 1000},
	})
	if err == nil {
		t.Fatal("expected period closed error")
	}
	if !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		t.Fatalf("expected period_closed code, got %v", err)
	}
}

// سند قطعی تغییرناپذیر است: خطوط آن قابل ویرایش یا حذف نیستند.
func TestPostedJournalLinesAreImmutable(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	eventID := recordEvent(t, db, "sale.posted:sale-4", events.EventTypeSalePosted, "sale", "sale-4")

	var entryID string
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		id, err := engine.Post(context.Background(), tx, accounting.PostRequest{
			EventID:       eventID,
			EventType:     "sale.posted",
			FinancialDate: testsupport.FinancialDate,
			Amounts:       accounting.Amounts{Subtotal: 2000, Total: 2000, Amount: 2000},
		})
		entryID = id
		return err
	})

	if _, err := db.Exec(`UPDATE journal_lines SET debit = 1 WHERE journal_entry_id = ?`, entryID); err == nil {
		t.Fatal("expected trigger to block update of posted journal lines")
	}
	if _, err := db.Exec(`DELETE FROM journal_lines WHERE journal_entry_id = ?`, entryID); err == nil {
		t.Fatal("expected trigger to block delete of posted journal lines")
	}
}
