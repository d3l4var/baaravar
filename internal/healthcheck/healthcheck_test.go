package healthcheck

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// testDate داخل دورهٔ مالی است که testsupport.OpenDB می‌کارد
// (بازهٔ ۲۰۲۶-۰۱-۰۱ تا ۲۰۲۶-۱۲-۳۱ با وضعیت باز).
var testDate = time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)

func checkByID(t *testing.T, rep Report, id string) Check {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("بررسی %s در گزارش نیست", id)
	return Check{}
}

// findMigrationsDir پوشه migrations مخزن را از دایرکتوری تست به سمت بالا می‌یابد.
func findMigrationsDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("cannot resolve working directory: %v", err)
	}
	for i := 0; i < 6; i++ {
		candidate := filepath.Join(dir, "migrations")
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("migrations directory not found")
	return ""
}

// copyMigrationsDir نسخهٔ قابل دستکاری از فایل‌های *.sql می‌سازد تا سناریوهای
// فایل حذف‌شده، checksum تغییرکرده و مایگریشن معوق بدون آسیب به مخزن آزموده شوند.
func copyMigrationsDir(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("cannot read migrations dir: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatalf("cannot read %s: %v", e.Name(), err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			t.Fatalf("cannot write %s: %v", e.Name(), err)
		}
	}
	return dst
}

func TestHealthyFreshDatabaseExitsZero(t *testing.T) {
	db := testsupport.OpenDB(t)
	rep := Run(context.Background(), db, findMigrationsDir(t), testDate)
	if rep.Failed != 0 {
		for _, c := range rep.Checks {
			if c.Status == StatusFail {
				t.Errorf("بررسی %s شکست خورد: error=%q detail=%q", c.ID, c.Error, c.Detail)
			}
		}
		t.Fatalf("دیتابیس سالم تازه باید گزارش بدون شکست بدهد")
	}
	if !rep.Healthy || rep.ExitCode() != 0 {
		t.Fatalf("Healthy=%v ExitCode=%d", rep.Healthy, rep.ExitCode())
	}
	if rep.Passed != len(rep.Checks) {
		t.Fatalf("شمارش بررسی‌ها ناسازگار است: passed=%d total=%d", rep.Passed, len(rep.Checks))
	}
	if len(rep.Checks) < 9 {
		t.Fatalf("تعداد بررسی‌ها کمتر از قرارداد است: %d", len(rep.Checks))
	}
	if c := checkByID(t, rep, "fiscal_period"); c.Status != StatusOK {
		t.Fatalf("دورهٔ مالی seeded باید باز گزارش شود: status=%s detail=%q", c.Status, c.Detail)
	}
	if c := checkByID(t, rep, "stock_value_1301"); c.Status != StatusOK {
		t.Fatalf("ارزش انبار خالی باید با حساب ۱۳۰۱ برابر باشد: status=%s detail=%q", c.Status, c.Detail)
	}
}

func TestCashLedgerMismatchFailsHealth(t *testing.T) {
	db := testsupport.OpenDB(t)
	if _, err := db.Exec(`UPDATE cash_accounts SET current_balance = current_balance + 100000`); err != nil {
		t.Fatalf("خلل در ماندهٔ صندوق ممکن نشد: %v", err)
	}
	rep := Run(context.Background(), db, findMigrationsDir(t), testDate)
	if rep.ExitCode() != 1 || rep.Healthy {
		t.Fatalf("مغایرت صندوق باید سلامت را بشکند: exit=%d healthy=%v", rep.ExitCode(), rep.Healthy)
	}
	if c := checkByID(t, rep, "cash_ledger"); c.Status != StatusFail {
		t.Fatalf("cash_ledger=%s", c.Status)
	}
	if c := checkByID(t, rep, "cash_subledger"); c.Status != StatusFail {
		t.Fatalf("cash_subledger=%s", c.Status)
	}
}

func TestCheckExecutionErrorIsFailureNotHealthy(t *testing.T) {
	db := testsupport.OpenDB(t)
	if _, err := db.Exec(`DROP TABLE cheque_allocations`); err != nil {
		t.Fatalf("حذف جدول آزمایشی ممکن نشد: %v", err)
	}
	rep := Run(context.Background(), db, findMigrationsDir(t), testDate)
	if rep.ExitCode() != 1 || rep.Healthy {
		t.Fatalf("خطای اجرای بررسی هرگز نباید «سالم» تفسیر شود: exit=%d healthy=%v",
			rep.ExitCode(), rep.Healthy)
	}
	c := checkByID(t, rep, "cheque_allocations")
	if c.Status != StatusFail || c.Error == "" {
		t.Fatalf("شکست اجرای بررسی باید با Error ثبت شود: status=%s error=%q", c.Status, c.Error)
	}
}

func TestNoOpenPeriodForTodayFails(t *testing.T) {
	db := testsupport.OpenDB(t)
	// همهٔ دوره‌ها بسته می‌شوند تا هیچ دورهٔ بازِ پوشش‌دهندهٔ تاریخ آزمون نماند؛
	// این روش مستقل از seedهای سال جاری testsupport در هر سالی قطعی است.
	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed'`); err != nil {
		t.Fatalf("cannot close periods: %v", err)
	}
	rep := Run(context.Background(), db, findMigrationsDir(t), testDate)
	if rep.ExitCode() != 1 {
		t.Fatalf("بدون دورهٔ بازِ پوشش‌دهندهٔ امروز، کد خروج باید ۱ باشد: %d", rep.ExitCode())
	}
	if c := checkByID(t, rep, "fiscal_period"); c.Status != StatusFail {
		t.Fatalf("fiscal_period=%s", c.Status)
	}
}

func TestPeriodLookupDatabaseErrorIsNotReportedAsMissingPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	if err := db.Close(); err != nil {
		t.Fatalf("بستن دیتابیس آزمایشی ناموفق بود: %v", err)
	}

	c := periodCheck(context.Background(), db, testDate)
	if c.Status != StatusFail {
		t.Fatalf("خطای دیتابیس باید شکست باشد: status=%s", c.Status)
	}
	if !strings.Contains(c.Error, "خواندن دورهٔ مالی") {
		t.Fatalf("خطای دیتابیس باید از نبود دوره تفکیک شود: %q", c.Error)
	}
	if strings.Contains(c.Error, "هیچ دورهٔ مالی تعریف نشده") {
		t.Fatalf("خطای دیتابیس نباید به‌اشتباه نبود دوره گزارش شود: %q", c.Error)
	}
}

func TestExitCodeContract(t *testing.T) {
	cases := []struct {
		name   string
		report Report
		want   int
	}{
		{"همه بررسی‌ها موفق", Report{Healthy: true}, 0},
		{"هشدار تنها", Report{Warnings: 1, Healthy: true}, 0},
		{"شکست بحرانی", Report{Failed: 1}, 1},
		{"هشدار و شکست هم‌زمان", Report{Warnings: 2, Failed: 1}, 1},
	}
	for _, tc := range cases {
		if got := tc.report.ExitCode(); got != tc.want {
			t.Fatalf("%s: ExitCode=%d want=%d", tc.name, got, tc.want)
		}
	}
}

func TestReportJSONRoundTrip(t *testing.T) {
	rep := Report{
		Checks: []Check{
			{ID: "fiscal_period", Title: "دورهٔ مالی", Status: StatusOK, Detail: "باز"},
			{ID: "cash_ledger", Title: "صندوق", Status: StatusFail, Error: "خطا"},
			{ID: "journal_mode", Title: "ژورنال", Status: StatusWarn, Detail: "delete"},
		},
		Passed: 1, Failed: 1, Warnings: 1,
	}
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Report
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.Checks) != 3 || back.Checks[1].ID != "cash_ledger" ||
		back.Checks[1].Status != StatusFail || back.Checks[1].Error != "خطا" {
		t.Fatalf("roundtrip ناسازگار: %+v", back)
	}
	if back.Failed != 1 || back.Warnings != 1 || back.Healthy {
		t.Fatalf("شمارنده‌ها ناسازگار: %+v", back)
	}
}

func TestModifiedMigrationChecksumFailsHealth(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := copyMigrationsDir(t, findMigrationsDir(t))
	target := filepath.Join(dir, "0001_settings_units_fiscal_periods.sql")
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("cannot read migration: %v", err)
	}
	if err := os.WriteFile(target, append(content, []byte("\n-- tampered after apply")...), 0o644); err != nil {
		t.Fatalf("cannot tamper migration: %v", err)
	}

	rep := Run(context.Background(), db, dir, testDate)
	if rep.ExitCode() != 1 || rep.Healthy {
		t.Fatalf("تغییر مایگریشن اجراشده باید سلامت را بشکند: exit=%d healthy=%v",
			rep.ExitCode(), rep.Healthy)
	}
	c := checkByID(t, rep, "schema_migrations")
	if c.Status != StatusFail || !strings.Contains(c.Error, "تغییر کرده") {
		t.Fatalf("باید checksum drift گزارش شود: status=%s error=%q", c.Status, c.Error)
	}
}

func TestMissingMigrationFileFailsHealth(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := copyMigrationsDir(t, findMigrationsDir(t))
	if err := os.Remove(filepath.Join(dir, "0002_business_events_idempotency.sql")); err != nil {
		t.Fatalf("cannot remove migration file: %v", err)
	}

	rep := Run(context.Background(), db, dir, testDate)
	if rep.ExitCode() != 1 || rep.Healthy {
		t.Fatalf("حذف فایل مایگریشن اجراشده باید سلامت را بشکند: exit=%d healthy=%v",
			rep.ExitCode(), rep.Healthy)
	}
	c := checkByID(t, rep, "schema_migrations")
	if c.Status != StatusFail || !strings.Contains(c.Error, "فایل ندارد") {
		t.Fatalf("باید مایگریشن بدون فایل گزارش شود: status=%s error=%q", c.Status, c.Error)
	}
}

func TestPendingMigrationFailsHealth(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := copyMigrationsDir(t, findMigrationsDir(t))
	if err := os.WriteFile(filepath.Join(dir, "0099_future.sql"), []byte("-- pending migration"), 0o644); err != nil {
		t.Fatalf("cannot add pending migration: %v", err)
	}

	rep := Run(context.Background(), db, dir, testDate)
	if rep.ExitCode() != 1 || rep.Healthy {
		t.Fatalf("مایگریشن اجرانشده باید سلامت را بشکند: exit=%d healthy=%v",
			rep.ExitCode(), rep.Healthy)
	}
	c := checkByID(t, rep, "schema_migrations")
	if c.Status != StatusFail || !strings.Contains(c.Error, "اجرا نشده") {
		t.Fatalf("باید مایگریشن معوق گزارش شود: status=%s error=%q", c.Status, c.Error)
	}
}

func TestDraftJournalLinesDoNotBreakStockLedgerInvariant(t *testing.T) {
	db := testsupport.OpenDB(t)
	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(`INSERT INTO business_events
		(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		 fiscal_period_id, idempotency_key, content_hash, status, created_at)
		VALUES ('be-draft-hc02', 'stock.adjusted', 'doc-draft-hc02', 'stock_document',
		 ?, '2026-06-15', ?, 'hc02-idem-key', 'hc02-hash', 'posted', ?)`,
		now, testsupport.PeriodID, now); err != nil {
		t.Fatalf("cannot seed business event: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO journal_entries
		(id, business_event_id, document_no, fiscal_period_id, financial_date, total_debit, total_credit,
		 status, source_event_type, posting_rule_version, created_at)
		VALUES ('je-draft-hc02', 'be-draft-hc02', 'JE-HC02-1', ?, '2026-06-15', 500, 500,
		 'draft', 'stock.adjusted', 1, ?)`,
		testsupport.PeriodID, now); err != nil {
		t.Fatalf("cannot seed draft journal entry: %v", err)
	}
	var invID string
	if err := db.QueryRow(`SELECT id FROM accounts WHERE code = '1301'`).Scan(&invID); err != nil {
		t.Fatalf("cannot find account 1301: %v", err)
	}
	var counterID, counterCode string
	if err := db.QueryRow(`SELECT id, code FROM accounts WHERE code <> '1301' LIMIT 1`).Scan(&counterID, &counterCode); err != nil {
		t.Fatalf("cannot find counter account: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO journal_lines
		(id, journal_entry_id, line_order, account_id, account_code, debit, credit, created_at)
		VALUES
		('jl-draft-hc02-1', 'je-draft-hc02', 1, ?, '1301', 500, 0, ?),
		('jl-draft-hc02-2', 'je-draft-hc02', 2, ?, ?, 0, 500, ?)`,
		invID, now, counterID, counterCode, now); err != nil {
		t.Fatalf("cannot seed draft journal lines: %v", err)
	}

	rep := Run(context.Background(), db, findMigrationsDir(t), testDate)
	c := checkByID(t, rep, "stock_value_1301")
	if c.Status != StatusOK {
		t.Fatalf("خطوط سند پیش‌نویس نباید ناوردا ۱۳۰۱ را بشکنند: status=%s detail=%q error=%q",
			c.Status, c.Detail, c.Error)
	}
}
