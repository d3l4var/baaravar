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

type ruleLineSpec struct {
	Code, Entry, Source string
	Factor              int64
	Dimension           string
}

// seedRuleSpec یک قاعده ثبت با نسخه/بازهٔ اعتبار/ضریب/بُعد دلخواه می‌سازد.
func seedRuleSpec(t *testing.T, db *sql.DB, eventType string, version int64, from, until string, lines []ruleLineSpec) string {
	t.Helper()
	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(
		`INSERT OR IGNORE INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
		 VALUES (?, ?, 'قاعده تست', 1, 1, ?)`, ids.New("aet"), eventType, now); err != nil {
		t.Fatalf("seed event type: %v", err)
	}
	ruleID := ids.New("pr")
	var untilArg any
	if until != "" {
		untilArg = until
	}
	if _, err := db.Exec(
		`INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
		 VALUES (?, ?, ?, ?, ?, 1, ?)`, ruleID, eventType, version, from, untilArg, now); err != nil {
		t.Fatalf("seed rule: %v", err)
	}
	for i, l := range lines {
		factor := l.Factor
		if factor == 0 {
			factor = 100
		}
		var dim any
		if l.Dimension != "" {
			dim = l.Dimension
		}
		if _, err := db.Exec(
			`INSERT INTO posting_rule_lines
			 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.New("prl"), ruleID, i+1, l.Code, l.Entry, l.Source, factor, dim, now); err != nil {
			t.Fatalf("seed rule line %d: %v", i+1, err)
		}
	}
	return ruleID
}

// postLines در یک تراکنش سند خطی ثبت می‌کند و خطای برگشتی را برمی‌گرداند؛
// در صورت خطا تراکنش rollback می‌شود (هیچ نوشتنی باقی نمی‌ماند).
func postLines(t *testing.T, db *sql.DB, e *accounting.Engine, req accounting.PostLinesRequest) (string, error) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	entryID, postErr := e.PostLines(context.Background(), tx, req)
	if postErr == nil {
		if err := tx.Commit(); err != nil {
			t.Fatalf("cannot commit: %v", err)
		}
	}
	return entryID, postErr
}

// postRule در یک تراکنش سند قاعده‌محور ثبت می‌کند.
func postRule(t *testing.T, db *sql.DB, e *accounting.Engine, req accounting.PostRequest) (string, error) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	entryID, postErr := e.Post(context.Background(), tx, req)
	if postErr == nil {
		if err := tx.Commit(); err != nil {
			t.Fatalf("cannot commit: %v", err)
		}
	}
	return entryID, postErr
}

// ACC-010: PostLines — سند متوازن با خطوط صریح، شماره دستی و دورهٔ صریح.
func TestACC010PostLinesBalanced(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	eventID := recordEvent(t, db, "journal.adjustment:1", events.EventTypeJournalAdjustment, "journal_entry", "jv-1")

	entryID, err := postLines(t, db, engine, accounting.PostLinesRequest{
		EventID: eventID, EventType: "journal.adjustment", FinancialDate: testsupport.FinancialDate,
		PeriodID: testsupport.PeriodID, DocumentNo: "J-TEST-000001", Description: "سند دستی",
		Lines: []accounting.LineSpec{
			{AccountCode: "1101", Debit: 5000},
			{AccountCode: "3001", Credit: 5000},
		},
		SourceDocumentID: "jv-1", SourceDocumentType: "journal_entry",
	})
	if err != nil {
		t.Fatalf("balanced PostLines failed: %v", err)
	}
	if entryID == "" {
		t.Fatal("entry id must be set")
	}
	var status, docNo string
	var lines int
	if err := db.QueryRow(`SELECT status, document_no FROM journal_entries WHERE id = ?`, entryID).Scan(&status, &docNo); err != nil {
		t.Fatalf("read entry: %v", err)
	}
	if status != "posted" || docNo != "J-TEST-000001" {
		t.Fatalf("entry = %s/%s, want posted/J-TEST-000001", status, docNo)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM journal_lines WHERE journal_entry_id = ?`, entryID).Scan(&lines); err != nil {
		t.Fatalf("count lines: %v", err)
	}
	if lines != 2 {
		t.Fatalf("lines = %d, want 2", lines)
	}
	if bal, err := engine.Balance(context.Background(), "1101", testsupport.CloseDate); err != nil || bal != 5000 {
		t.Fatalf("1101 balance = %d (%v), want 5000", bal, err)
	}
	if bal, err := engine.Balance(context.Background(), "3001", testsupport.CloseDate); err != nil || bal != -5000 {
		t.Fatalf("3001 balance = %d (%v), want -5000", bal, err)
	}
}

// ACC-011: PostLines — همهٔ مسیرهای اعتبارسنجی و خطاها.
func TestACC011PostLinesValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	ctx := context.Background()
	eventID := recordEvent(t, db, "journal.adjustment:2", events.EventTypeJournalAdjustment, "journal_entry", "jv-2")

	base := func() accounting.PostLinesRequest {
		return accounting.PostLinesRequest{
			EventID: eventID, EventType: "journal.adjustment", FinancialDate: testsupport.FinancialDate,
			Lines: []accounting.LineSpec{
				{AccountCode: "1101", Debit: 1000},
				{AccountCode: "3001", Credit: 1000},
			},
		}
	}
	cases := []struct {
		name   string
		mutate func(*accounting.PostLinesRequest)
		code   domainerrors.Code
	}{
		{"empty event id", func(r *accounting.PostLinesRequest) { r.EventID = "" }, domainerrors.CodeValidationFailed},
		{"empty date", func(r *accounting.PostLinesRequest) { r.FinancialDate = "" }, domainerrors.CodeValidationFailed},
		{"empty lines", func(r *accounting.PostLinesRequest) { r.Lines = nil }, domainerrors.CodeValidationFailed},
		{"negative debit", func(r *accounting.PostLinesRequest) { r.Lines[0].Debit = -1 }, domainerrors.CodeValidationFailed},
		{"negative credit", func(r *accounting.PostLinesRequest) { r.Lines[1].Credit = -1 }, domainerrors.CodeValidationFailed},
		{"both sides", func(r *accounting.PostLinesRequest) { r.Lines[0].Credit = 1000 }, domainerrors.CodeValidationFailed},
		{"neither side", func(r *accounting.PostLinesRequest) { r.Lines[0].Debit = 0 }, domainerrors.CodeValidationFailed},
		{"unknown account", func(r *accounting.PostLinesRequest) { r.Lines[1].AccountCode = "9999" }, domainerrors.CodeAccountNotFound},
		{"unbalanced", func(r *accounting.PostLinesRequest) { r.Lines[1].Credit = 900 }, domainerrors.CodeUnbalancedJournal},
		{"unknown period", func(r *accounting.PostLinesRequest) { r.PeriodID = "fp-missing" }, domainerrors.CodeNotFound},
		// تاریخی که هیچ دورهٔ seeded آن را پوشش نمی‌دهد؛ ثابت نگه‌داشتن این
		// تاریخ روی مرز سال شمسی/میلادی می‌شکند (بمب زمانی ۲۰۲۷-۰۱-۰۱).
		{"date outside period", func(r *accounting.PostLinesRequest) { r.FinancialDate = "2099-06-15" }, domainerrors.CodePeriodClosed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := base()
			tc.mutate(&req)
			_, err := postLines(t, db, engine, req)
			if err == nil {
				t.Fatalf("expected error with code %s", tc.code)
			}
			if !domainerrors.Is(err, tc.code) {
				t.Fatalf("expected code %s, got %v", tc.code, err)
			}
		})
	}

	// حساب غیرفعال باید رد شود.
	if _, err := db.Exec(`UPDATE accounts SET is_active = 0 WHERE code = '5401'`); err != nil {
		t.Fatalf("deactivate account: %v", err)
	}
	req := base()
	req.Lines = []accounting.LineSpec{{AccountCode: "5401", Debit: 1000}, {AccountCode: "1101", Credit: 1000}}
	if _, err := postLines(t, db, engine, req); !domainerrors.Is(err, domainerrors.CodeAccountNotFound) {
		t.Fatalf("inactive account: expected account_not_found, got %v", err)
	}
	if _, err := db.Exec(`UPDATE accounts SET is_active = 1 WHERE code = '5401'`); err != nil {
		t.Fatalf("reactivate account: %v", err)
	}

	// دورهٔ بسته با PeriodID صریح باید رد شود.
	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed' WHERE id = ?`, testsupport.PeriodID); err != nil {
		t.Fatalf("close period: %v", err)
	}
	if _, err := postLines(t, db, engine, base()); !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		t.Fatalf("closed period: expected period_closed, got %v", err)
	}
	_ = ctx
}

// ACC-012: Post — اعتبارسنجی ورودی، قاعدهٔ ناموجود/منقضی و انتخاب نسخهٔ جدیدتر.
func TestACC012PostValidationAndRuleSelection(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	eventID := recordEvent(t, db, "stock.adjusted:acc12", events.EventTypeStockAdjusted, "stock_document", "sd-12")

	// ورودی ناقص
	if _, err := postRule(t, db, engine, accounting.PostRequest{
		EventType: "sale.posted", FinancialDate: testsupport.FinancialDate,
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("empty event id: got %v", err)
	}
	if _, err := postRule(t, db, engine, accounting.PostRequest{
		EventID: eventID, EventType: "sale.posted",
		Amounts: accounting.Amounts{Subtotal: 1000, Total: 1000},
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("empty date: got %v", err)
	}
	// قاعدهٔ ناموجود
	if _, err := postRule(t, db, engine, accounting.PostRequest{
		EventID: eventID, EventType: "no.such.rule", FinancialDate: testsupport.FinancialDate,
		Amounts: accounting.Amounts{Subtotal: 1000, Total: 1000},
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("missing rule: got %v", err)
	}

	// همهٔ مبالغ صفر → هیچ خط ثبتی تولید نمی‌شود
	seedRuleSpec(t, db, "test.zero", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "subtotal"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	if _, err := postRule(t, db, engine, accounting.PostRequest{
		EventID: eventID, EventType: "test.zero", FinancialDate: testsupport.FinancialDate,
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("all-zero amounts: got %v", err)
	}

	// قاعدهٔ منقضی نباید استفاده شود
	seedRuleSpec(t, db, "test.expired", 1, "2025-01-01", "2025-12-31", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "subtotal"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	if _, err := postRule(t, db, engine, accounting.PostRequest{
		EventID: eventID, EventType: "test.expired", FinancialDate: testsupport.FinancialDate,
		Amounts: accounting.Amounts{Subtotal: 1000, Total: 1000},
	}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("expired rule: got %v", err)
	}

	// دو نسخهٔ فعال: نسخهٔ بالاتر انتخاب می‌شود
	seedRuleSpec(t, db, "test.versioned", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "subtotal"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	seedRuleSpec(t, db, "test.versioned", 2, "2026-01-01", "", []ruleLineSpec{
		{Code: "1104", Entry: "debit", Source: "subtotal"},
		{Code: "4901", Entry: "credit", Source: "subtotal"},
	})
	entryID, err := postRule(t, db, engine, accounting.PostRequest{
		EventID: eventID, EventType: "test.versioned", FinancialDate: testsupport.FinancialDate,
		Amounts: accounting.Amounts{Subtotal: 2000, Total: 2000},
	})
	if err != nil {
		t.Fatalf("versioned rule post: %v", err)
	}
	var version int64
	if err := db.QueryRow(`SELECT posting_rule_version FROM journal_entries WHERE id = ?`, entryID).Scan(&version); err != nil {
		t.Fatalf("read rule version: %v", err)
	}
	if version != 2 {
		t.Fatalf("rule version = %d, want 2 (newest active)", version)
	}
	if bal, err := engine.Balance(context.Background(), "1104", testsupport.CloseDate); err != nil || bal != 2000 {
		t.Fatalf("1104 balance = %d (%v), want 2000 from v2 rule", bal, err)
	}
	if bal, err := engine.Balance(context.Background(), "1101", testsupport.CloseDate); err != nil || bal != 0 {
		t.Fatalf("1101 balance = %d (%v), want 0 (v1 rule must not be used)", bal, err)
	}
}

// ACC-013: منابع مبلغ (subtotal/discount/tax/cost/total/event_amount/fixed)،
// ضریب درصدی، Override حساب، بُعد و جابه‌جایی مبالغ منفی.
func TestACC013AmountSourcesOverrideAndDimensions(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	ctx := context.Background()

	post := func(key, eventType string, amounts accounting.Amounts, dims map[string]string, override map[string]string) (string, error) {
		eventID := recordEvent(t, db, "acc13:"+key, events.EventTypeJournalAdjustment, "journal_entry", "jv-"+key)
		return postRule(t, db, engine, accounting.PostRequest{
			EventID: eventID, EventType: eventType, FinancialDate: testsupport.FinancialDate,
			Amounts: amounts, Dimensions: dims, Override: override,
		})
	}

	// subtotal / discount / tax / cost / total / event_amount / fixed
	seedRuleSpec(t, db, "test.subtotal", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "subtotal"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	seedRuleSpec(t, db, "test.tax", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "tax"},
		{Code: "2200", Entry: "credit", Source: "tax"},
	})
	seedRuleSpec(t, db, "test.discount", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "4102", Entry: "debit", Source: "discount"},
		{Code: "1101", Entry: "credit", Source: "discount"},
	})
	seedRuleSpec(t, db, "test.cost", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "5001", Entry: "debit", Source: "cost"},
		{Code: "1301", Entry: "credit", Source: "cost"},
	})
	seedRuleSpec(t, db, "test.total", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "total"},
		{Code: "4001", Entry: "credit", Source: "total"},
	})
	seedRuleSpec(t, db, "test.eventamount", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "event_amount"},
		{Code: "1401", Entry: "credit", Source: "event_amount"},
	})
	seedRuleSpec(t, db, "test.fixed", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "fixed", Factor: 12345},
		{Code: "4901", Entry: "credit", Source: "fixed", Factor: 12345},
	})
	seedRuleSpec(t, db, "test.factor", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "subtotal", Factor: 90},
		{Code: "4001", Entry: "credit", Source: "subtotal", Factor: 90},
	})

	amounts := accounting.Amounts{Subtotal: 100000, Discount: 5000, Tax: 9000, Cost: 40000, Amount: 7000, Total: 104000}
	for _, et := range []string{"test.subtotal", "test.tax", "test.discount", "test.cost", "test.total", "test.eventamount", "test.fixed", "test.factor"} {
		if _, err := post("src-"+et, et, amounts, nil, nil); err != nil {
			t.Fatalf("post %s: %v", et, err)
		}
	}
	expect := map[string]int64{
		"1101": 100000 + 9000 - 5000 + 104000 + 7000 + 12345 + 90000, // subtotal + tax − discount + total + event_amount + fixed + 90%
		"4001": -(100000 + 104000 + 90000),
		"2200": -9000,
		"4102": 5000,
		"5001": 40000,
		"1301": -40000,
		"1401": -7000,
		"4901": -12345,
	}
	for code, want := range expect {
		got, err := engine.Balance(ctx, code, testsupport.CloseDate)
		if err != nil {
			t.Fatalf("balance %s: %v", code, err)
		}
		if got != want {
			t.Fatalf("balance %s = %d, want %d", code, got, want)
		}
	}

	// total خالی از Subtotal − Discount + Tax محاسبه می‌شود
	entryID, err := post("total-fallback", "test.total", accounting.Amounts{Subtotal: 10000, Discount: 1000, Tax: 900}, nil, nil)
	if err != nil {
		t.Fatalf("total fallback: %v", err)
	}
	var debit int64
	if err := db.QueryRow(`SELECT total_debit FROM journal_entries WHERE id = ?`, entryID).Scan(&debit); err != nil {
		t.Fatalf("read total: %v", err)
	}
	if debit != 9900 {
		t.Fatalf("total fallback debit = %d, want 9900", debit)
	}
	// event_amount خالی از Total استفاده می‌کند
	entryID, err = post("amount-fallback", "test.eventamount", accounting.Amounts{Total: 3300}, nil, nil)
	if err != nil {
		t.Fatalf("event_amount fallback: %v", err)
	}
	if err := db.QueryRow(`SELECT total_debit FROM journal_entries WHERE id = ?`, entryID).Scan(&debit); err != nil {
		t.Fatalf("read total: %v", err)
	}
	if debit != 3300 {
		t.Fatalf("event_amount fallback debit = %d, want 3300", debit)
	}

	// Override: قاعده 1101/4001 را به 1104/4901 می‌نگارد
	seedRuleSpec(t, db, "test.override", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "subtotal"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	before1104, _ := engine.Balance(ctx, "1104", testsupport.CloseDate)
	before4901, _ := engine.Balance(ctx, "4901", testsupport.CloseDate)
	if _, err := post("override", "test.override", accounting.Amounts{Subtotal: 1500}, nil,
		map[string]string{"1101": "1104", "4001": "4901"}); err != nil {
		t.Fatalf("override post: %v", err)
	}
	if after, _ := engine.Balance(ctx, "1104", testsupport.CloseDate); after-before1104 != 1500 {
		t.Fatalf("override debit: 1104 delta = %d, want 1500", after-before1104)
	}
	if after, _ := engine.Balance(ctx, "4901", testsupport.CloseDate); before4901-after != 1500 {
		t.Fatalf("override credit: 4901 delta = %d, want -1500", after-before4901)
	}

	// بُعد: قاعده با بُعد contact و قاعده بدون بُعد با سند بُعددار
	seedRuleSpec(t, db, "test.dimrule", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1201", Entry: "debit", Source: "subtotal", Dimension: "contact"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	dimEntry, err := post("dimrule", "test.dimrule", accounting.Amounts{Subtotal: 800},
		map[string]string{"contact": "cnt-1"}, nil)
	if err != nil {
		t.Fatalf("dimension rule post: %v", err)
	}
	var dimType, dimRef string
	if err := db.QueryRow(`SELECT COALESCE(dimension_type,''), COALESCE(dimension_ref_id,'') FROM journal_lines
		WHERE journal_entry_id = ? AND account_code = '1201'`, dimEntry).Scan(&dimType, &dimRef); err != nil {
		t.Fatalf("read dimension: %v", err)
	}
	if dimType != "contact" || dimRef != "cnt-1" {
		t.Fatalf("rule dimension = %s/%s, want contact/cnt-1", dimType, dimRef)
	}
	// قاعده بدون بُعد اما سند بُعددار: بُعد روی خط ثبت می‌شود
	nodimEntry, err := post("nodim", "test.subtotal", accounting.Amounts{Subtotal: 400},
		map[string]string{"contact": "cnt-2"}, nil)
	if err != nil {
		t.Fatalf("doc dimension post: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(dimension_type,''), COALESCE(dimension_ref_id,'') FROM journal_lines
		WHERE journal_entry_id = ? AND account_code = '1101'`, nodimEntry).Scan(&dimType, &dimRef); err != nil {
		t.Fatalf("read doc dimension: %v", err)
	}
	if dimType != "contact" || dimRef != "cnt-2" {
		t.Fatalf("doc dimension = %s/%s, want contact/cnt-2", dimType, dimRef)
	}

	// مبلغ منفی: جای بدهکار/بستانکار عوض می‌شود و سند متوازن می‌ماند
	seedRuleSpec(t, db, "test.negative", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "subtotal"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	b1101, _ := engine.Balance(ctx, "1101", testsupport.CloseDate)
	b4001, _ := engine.Balance(ctx, "4001", testsupport.CloseDate)
	negEntry, err := post("negative", "test.negative", accounting.Amounts{Subtotal: -1000}, nil, nil)
	if err != nil {
		t.Fatalf("negative amounts post: %v", err)
	}
	var d1101, c1101, d4001, c4001 int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(debit),0), COALESCE(SUM(credit),0) FROM journal_lines
		WHERE journal_entry_id = ? AND account_code = '1101'`, negEntry).Scan(&d1101, &c1101); err != nil {
		t.Fatalf("read negative lines: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(debit),0), COALESCE(SUM(credit),0) FROM journal_lines
		WHERE journal_entry_id = ? AND account_code = '4001'`, negEntry).Scan(&d4001, &c4001); err != nil {
		t.Fatalf("read negative lines: %v", err)
	}
	if d1101 != 0 || c1101 != 1000 || d4001 != 1000 || c4001 != 0 {
		t.Fatalf("negative swap: 1101=%d/%d 4001=%d/%d, want 0/1000 and 1000/0", d1101, c1101, d4001, c4001)
	}
	if after, _ := engine.Balance(ctx, "1101", testsupport.CloseDate); after-b1101 != -1000 {
		t.Fatalf("negative swap 1101 delta = %d, want -1000", after-b1101)
	}
	if after, _ := engine.Balance(ctx, "4001", testsupport.CloseDate); after-b4001 != 1000 {
		t.Fatalf("negative swap 4001 delta = %d, want 1000", after-b4001)
	}

	// منبع remainder و منبع نامعتبر خطا می‌دهند
	seedRuleSpec(t, db, "test.remainder", 1, "2026-01-01", "", []ruleLineSpec{
		{Code: "1101", Entry: "debit", Source: "remainder"},
		{Code: "4001", Entry: "credit", Source: "subtotal"},
	})
	if _, err := post("remainder", "test.remainder", accounting.Amounts{Subtotal: 1000}, nil, nil); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("remainder source: got %v", err)
	}
	// منبع نامعتبر فقط با SQL مستقیم قابل ساخت است (CHECK دیتابیس) — با
	// غیرفعال‌کردن حساب قاعده، مسیر account_not_found در buildLines آزموده می‌شود.
	if _, err := db.Exec(`UPDATE accounts SET is_active = 0 WHERE code = '4901'`); err != nil {
		t.Fatalf("deactivate 4901: %v", err)
	}
	if _, err := post("inactive-rule-account", "test.fixed", accounting.Amounts{}, nil, nil); !domainerrors.Is(err, domainerrors.CodeAccountNotFound) {
		t.Fatalf("inactive rule account: got %v", err)
	}
	if _, err := db.Exec(`UPDATE accounts SET is_active = 1 WHERE code = '4901'`); err != nil {
		t.Fatalf("reactivate 4901: %v", err)
	}
}

// ACC-014: Balance و TrialBalance فقط اسناد قطعی تا تاریخ داده‌شده را می‌شمارند.
func TestACC014BalanceAndTrialBalanceAsOf(t *testing.T) {
	db := testsupport.OpenDB(t)
	engine := accounting.New(db)
	ctx := context.Background()
	eventID := recordEvent(t, db, "sale.posted:acc14", events.EventTypeSalePosted, "sale", "sale-14")
	if _, err := postRule(t, db, engine, accounting.PostRequest{
		EventID: eventID, EventType: "sale.posted", FinancialDate: testsupport.FinancialDate,
		Amounts: accounting.Amounts{Subtotal: 3000, Total: 3000, Amount: 3000},
	}); err != nil {
		t.Fatalf("post: %v", err)
	}
	if bal, err := engine.Balance(ctx, "1101", "2026-06-14"); err != nil || bal != 0 {
		t.Fatalf("balance before date = %d (%v), want 0", bal, err)
	}
	if bal, err := engine.Balance(ctx, "1101", testsupport.FinancialDate); err != nil || bal != 3000 {
		t.Fatalf("balance on date = %d (%v), want 3000", bal, err)
	}
	if d, c, err := engine.TrialBalance(ctx, "2026-06-14"); err != nil || d != 0 || c != 0 {
		t.Fatalf("trial before date = %d/%d (%v), want 0/0", d, c, err)
	}
	if d, c, err := engine.TrialBalance(ctx, testsupport.CloseDate); err != nil || d != c || d != 3000 {
		t.Fatalf("trial on close = %d/%d (%v), want 3000/3000", d, c, err)
	}
}
