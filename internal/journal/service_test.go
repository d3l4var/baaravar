package journal_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/journal"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestCreateJournalEntryPostsBalancedEntry(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	res, err := journal.New(db).Create(ctx, journal.Request{
		IdempotencyKey: "jv-1",
		FinancialDate:  testsupport.FinancialDate,
		Description:    "اصلاح سرمایه",
		Lines: []journal.Line{
			{AccountCode: "5101", Debit: 50000},
			{AccountCode: "3001", Credit: 50000},
		},
	})
	if err != nil {
		t.Fatalf("create journal entry failed: %v", err)
	}
	if res.DocumentNo == "" || res.TotalDebit != 50000 || res.TotalCredit != 50000 {
		t.Fatalf("unexpected result: %+v", res)
	}
	acc := accounting.New(db)
	bal5101, err := acc.Balance(ctx, "5101", testsupport.CloseDate)
	if err != nil {
		t.Fatal(err)
	}
	bal3001, err := acc.Balance(ctx, "3001", testsupport.CloseDate)
	if err != nil {
		t.Fatal(err)
	}
	if bal5101 != 50000 || bal3001 != -50000 {
		t.Fatalf("balances 5101/3001 = %d/%d, want 50000/-50000", bal5101, bal3001)
	}
	debit, credit, err := acc.TrialBalance(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatal(err)
	}
	if debit != credit {
		t.Fatalf("trial balance unbalanced: %d/%d", debit, credit)
	}
	var eventType string
	if err := db.QueryRow(`SELECT event_type FROM business_events WHERE source_document_type = 'journal_entry'`).Scan(&eventType); err != nil {
		t.Fatal(err)
	}
	if eventType != "journal.adjustment" {
		t.Fatalf("event type = %s, want journal.adjustment", eventType)
	}
	var auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'journal_entry' AND entity_id = ?`, res.EntryID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit rows = %d, want 1", auditCount)
	}
}

func TestJournalEntryIdempotencyReplayAndConflict(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := journal.New(db)
	req := journal.Request{
		IdempotencyKey: "jv-idem",
		FinancialDate:  testsupport.FinancialDate,
		Description:    "اصلاح",
		Lines: []journal.Line{
			{AccountCode: "5101", Debit: 10000},
			{AccountCode: "3001", Credit: 10000},
		},
	}
	first, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if first.EntryID != second.EntryID || first.DocumentNo != second.DocumentNo {
		t.Fatalf("replay mismatch: %+v vs %+v", first, second)
	}
	var entries int
	if err := db.QueryRow(`SELECT COUNT(*) FROM journal_entries`).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 1 {
		t.Fatalf("journal entries = %d, want 1 after replay", entries)
	}
	changed := req
	changed.Description = "اصلاح دیگر"
	if _, err := svc.Create(ctx, changed); err == nil {
		t.Fatal("same key with changed payload must be rejected")
	}
}

func TestJournalEntryValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := journal.New(db)
	cases := []struct {
		name string
		req  journal.Request
	}{
		{"missing key", journal.Request{FinancialDate: testsupport.FinancialDate, Description: "x",
			Lines: []journal.Line{{AccountCode: "5101", Debit: 100}, {AccountCode: "3001", Credit: 100}}}},
		{"unbalanced", journal.Request{IdempotencyKey: "v1", FinancialDate: testsupport.FinancialDate, Description: "x",
			Lines: []journal.Line{{AccountCode: "5101", Debit: 100}, {AccountCode: "3001", Credit: 90}}}},
		{"single line", journal.Request{IdempotencyKey: "v2", FinancialDate: testsupport.FinancialDate, Description: "x",
			Lines: []journal.Line{{AccountCode: "5101", Debit: 100}}}},
		{"both sides", journal.Request{IdempotencyKey: "v3", FinancialDate: testsupport.FinancialDate, Description: "x",
			Lines: []journal.Line{{AccountCode: "5101", Debit: 100, Credit: 100}, {AccountCode: "3001", Credit: 100}}}},
		{"negative", journal.Request{IdempotencyKey: "v4", FinancialDate: testsupport.FinancialDate, Description: "x",
			Lines: []journal.Line{{AccountCode: "5101", Debit: -100}, {AccountCode: "3001", Credit: -100}}}},
		{"unknown account", journal.Request{IdempotencyKey: "v5", FinancialDate: testsupport.FinancialDate, Description: "x",
			Lines: []journal.Line{{AccountCode: "9999", Debit: 100}, {AccountCode: "3001", Credit: 100}}}},
		{"no open period", journal.Request{IdempotencyKey: "v6", FinancialDate: "2030-01-01", Description: "x",
			Lines: []journal.Line{{AccountCode: "5101", Debit: 100}, {AccountCode: "3001", Credit: 100}}}},
		{"empty description", journal.Request{IdempotencyKey: "v7", FinancialDate: testsupport.FinancialDate, Description: " ",
			Lines: []journal.Line{{AccountCode: "5101", Debit: 100}, {AccountCode: "3001", Credit: 100}}}},
	}
	for _, tc := range cases {
		if _, err := svc.Create(ctx, tc.req); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func TestJournalEntryRejectsSubledgerAccounts(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := journal.New(db)
	// حساب‌های دارای زیردفتر (صندوق، انبار، مطالبات/بدهی‌ها، چک) نباید از سند
	// دستی تغییر کنند؛ وگرنه projection صندوق/ارزش انبار/زیردفترها با دفتر کل
	// واگرا می‌شوند.
	cases := [][2]string{
		{"1101", "3001"}, // صندوق فروش
		{"1301", "3001"}, // موجودی کالا
		{"1201", "3001"}, // مطالبات
		{"3001", "2101"}, // بدهی تأمین‌کنندگان
		{"1202", "3001"}, // چک‌های دریافتنی
		{"3001", "2102"}, // چک‌های پرداختنی
	}
	for i, c := range cases {
		req := journal.Request{
			IdempotencyKey: "sub-" + string(rune('a'+i)),
			FinancialDate:  testsupport.FinancialDate,
			Description:    "سند روی حساب زیردفتری",
		}
		if c[0] == "3001" {
			req.Lines = []journal.Line{{AccountCode: c[0], Debit: 1000}, {AccountCode: c[1], Credit: 1000}}
		} else {
			req.Lines = []journal.Line{{AccountCode: c[0], Debit: 1000}, {AccountCode: c[1], Credit: 1000}}
		}
		if _, err := svc.Create(ctx, req); err == nil {
			t.Errorf("account %s must be rejected for manual journal entry", c[0])
		}
	}
}
