package healthcheck

import (
	"context"
	"encoding/json"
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

func TestHealthyFreshDatabaseExitsZero(t *testing.T) {
	db := testsupport.OpenDB(t)
	rep := Run(context.Background(), db, testDate)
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
	rep := Run(context.Background(), db, testDate)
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
	rep := Run(context.Background(), db, testDate)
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
	// تاریخ بیرون از دورهٔ seeded — هیچ دوره‌ای آن را پوشش نمی‌دهد
	rep := Run(context.Background(), db, time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC))
	if rep.ExitCode() != 1 {
		t.Fatalf("بدون دورهٔ پوشش‌دهندهٔ امروز، کد خروج باید ۱ باشد: %d", rep.ExitCode())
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
