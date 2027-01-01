// Package healthcheck — گزارش ساخت‌یافتهٔ سلامت پایگاه‌دادهٔ بارآور (P0-01)
//
// قرارداد کد خروج:
//
//	تمام بررسی‌ها موفق         → ExitCode ۰
//	فقط هشدار غیرمسدودکننده     → ExitCode ۰ (هشدار در گزارش ثبت می‌شود)
//	مغایرت مالی بحرانی          → ExitCode ۱
//	خطای اجرای هر بررسی         → ExitCode ۱ (خطای اجرا هرگز «سالم» تفسیر نمی‌شود)
//
// هیچ بررسی نباید برنامه را متوقف کند؛ همهٔ خطاها در همان بررسی ثبت می‌شوند
// تا خروجی JSON برای CI و ابزارهای عملیاتی کامل بماند.
package healthcheck

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/costing"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/products"
)

// Status وضعیت یک بررسی: ok | warn | fail
type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

// Check نتیجهٔ یک بررسی سلامت
type Check struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status Status `json:"status"`
	Detail string `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Report جمع‌بندی همهٔ بررسی‌ها
type Report struct {
	Checks   []Check `json:"checks"`
	Passed   int     `json:"passed"`
	Failed   int     `json:"failed"`
	Warnings int     `json:"warnings"`
	Healthy  bool    `json:"healthy"`
}

// ExitCode قرارداد کد خروج CLI: فقط شکست بحرانی غیرصفر است.
func (r Report) ExitCode() int {
	if r.Failed > 0 {
		return 1
	}
	return 0
}

// Run همهٔ بررسی‌های سلامت را روی دیتابیس اجرا می‌کند. now مبنای بررسی
// دورهٔ مالی است (تست‌ها تاریخ ثابت می‌دهند؛ CLI از زمان فعلی استفاده می‌کند).
func Run(ctx context.Context, db *sql.DB, now time.Time) Report {
	report := Report{Checks: make([]Check, 0, 10)}

	add := func(c Check) {
		switch c.Status {
		case StatusOK:
			report.Passed++
		case StatusWarn:
			report.Warnings++
		default:
			report.Failed++
		}
		report.Checks = append(report.Checks, c)
	}

	// ۱) Migrationها — دیتابیس بدون شِما اصلاً قابل اعتماد نیست
	var migCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migCount); err != nil {
		add(Check{ID: "schema_migrations", Title: "Migrationها", Status: StatusFail,
			Error: fmt.Sprintf("خواندن وضعیت Migration ناموفق بود: %v", err)})
	} else if migCount == 0 {
		add(Check{ID: "schema_migrations", Title: "Migrationها", Status: StatusFail,
			Error: "هیچ Migration اجرا نشده است"})
	} else {
		add(Check{ID: "schema_migrations", Title: "Migrationها", Status: StatusOK,
			Detail: fmt.Sprintf("%d فایل اجرا شده", migCount)})
	}

	// ۲) کلیدهای خارجی — هشدار غیرمسدودکننده
	var fk int
	if err := db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
		add(Check{ID: "foreign_keys", Title: "کلید خارجی", Status: StatusFail,
			Error: fmt.Sprintf("خواندن PRAGMA ناموفق بود: %v", err)})
	} else if fk == 1 {
		add(Check{ID: "foreign_keys", Title: "کلید خارجی", Status: StatusOK, Detail: "فعال"})
	} else {
		add(Check{ID: "foreign_keys", Title: "کلید خارجی", Status: StatusWarn, Detail: "غیرفعال"})
	}

	// ۳) حالت ژورنال — هشدار غیرمسدودکننده
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		add(Check{ID: "journal_mode", Title: "حالت ژورنال", Status: StatusFail,
			Error: fmt.Sprintf("خواندن PRAGMA ناموفق بود: %v", err)})
	} else if mode == "wal" {
		add(Check{ID: "journal_mode", Title: "حالت ژورنال", Status: StatusOK, Detail: mode})
	} else {
		add(Check{ID: "journal_mode", Title: "حالت ژورنال", Status: StatusWarn, Detail: mode})
	}

	// ۴) ارزش‌گذاری‌های معلق — مانع بستن دوره؛ هشدار غیرمسدودکننده
	var pending int
	if err := db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM valuation_shortfalls WHERE status IN ('pending','partial'))
		       + (SELECT COUNT(*) FROM valuation_pending WHERE status = 'pending')`).Scan(&pending); err != nil {
		add(Check{ID: "pending_valuations", Title: "ارزش‌گذاری معلق", Status: StatusFail,
			Error: fmt.Sprintf("خواندن ارزش‌گذاری‌های معلق ناموفق بود: %v", err)})
	} else if pending == 0 {
		add(Check{ID: "pending_valuations", Title: "ارزش‌گذاری معلق", Status: StatusOK, Detail: "ندارد"})
	} else {
		add(Check{ID: "pending_valuations", Title: "ارزش‌گذاری معلق", Status: StatusWarn,
			Detail: fmt.Sprintf("%d مورد معلق", pending)})
	}

	// ۵) توازن زیرسیستم صندوق با گردش تراکنش‌های ثبت‌شده — مغایرت بحرانی
	add(mismatchCheck(ctx, "cash_subledger", "مانده صندوق با گردش تراکنش‌ها", true,
		func() (int, error) { return cash.CheckBalanceConsistency(ctx, db) }))

	// ۶) تطبیق صندوق/بانک با حساب‌های متناظر دفتر کل — مغایرت بحرانی
	add(mismatchCheck(ctx, "cash_ledger", "صندوق/بانک با دفتر کل", true,
		func() (int, error) { return cash.CheckLedgerReconciliation(ctx, db) }))

	// ۷) تخصیص چک‌ها با مطالبات و پیش‌پرداخت‌ها — مغایرت بحرانی
	add(mismatchCheck(ctx, "cheque_allocations", "تخصیص چک‌ها", true,
		func() (int, error) { return cheques.CheckAllocationConsistency(ctx, db) }))

	// ۸) توازن اسناد حسابداری ثبت‌شده — مغایرت بحرانی
	add(mismatchCheck(ctx, "journal_balance", "توازن اسناد حسابداری", true,
		func() (int, error) {
			const q = `
SELECT COUNT(*)
  FROM journal_entries je
 WHERE je.status = 'posted'
   AND (SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE journal_entry_id = je.id)
   <> (SELECT COALESCE(SUM(credit), 0) FROM journal_lines WHERE journal_entry_id = je.id)`
			var n int
			if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
				return 0, err
			}
			return n, nil
		}))

	// ۹) تطبیق ارزش انبار با مانده حساب ۱۳۰۱ (ناوردای R-02) — مغایرت بحرانی
	add(stockValueCheck(ctx, db))

	// ۱۰) دورهٔ مالی بازِ پوشش‌دهندهٔ امروز — بدون آن هیچ سندی قابل ثبت نیست
	add(periodCheck(ctx, db, now))

	report.Healthy = report.Failed == 0
	return report
}

// mismatchCheck یک بررسی شمارشی را اجرا می‌کند: خطای اجرا = fail؛
// مغایرت در بررسی بحرانی = fail و در بررسی غیربحرانی = warn.
func mismatchCheck(ctx context.Context, id, title string, critical bool, fn func() (int, error)) Check {
	n, err := fn()
	if err != nil {
		return Check{ID: id, Title: title, Status: StatusFail,
			Error: fmt.Sprintf("اجرای بررسی ناموفق بود: %v", err)}
	}
	if n == 0 {
		return Check{ID: id, Title: title, Status: StatusOK, Detail: "هم‌خوان"}
	}
	if critical {
		return Check{ID: id, Title: title, Status: StatusFail, Detail: fmt.Sprintf("%d مغایرت", n)}
	}
	return Check{ID: id, Title: title, Status: StatusWarn, Detail: fmt.Sprintf("%d مورد", n)}
}

// stockValueCheck ارزش انبار همهٔ کالاهای فعال را با مانده حساب ۱۳۰۱ می‌سنجد.
func stockValueCheck(ctx context.Context, db *sql.DB) Check {
	const id, title = "stock_value_1301", "ارزش انبار با حساب ۱۳۰۱"
	fail := func(format string, args ...any) Check {
		return Check{ID: id, Title: title, Status: StatusFail, Error: fmt.Sprintf(format, args...)}
	}
	rows, err := db.QueryContext(ctx, `SELECT id, cost_method FROM products WHERE is_active = 1`)
	if err != nil {
		return fail("خواندن کالاها برای بررسی ارزش انبار ناموفق بود: %v", err)
	}
	type prod struct{ id, method string }
	var list []prod
	for rows.Next() {
		var p prod
		if err := rows.Scan(&p.id, &p.method); err != nil {
			rows.Close()
			return fail("خواندن کالا ناموفق بود: %v", err)
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fail("پیمایش کالاها ناموفق بود: %v", err)
	}
	rows.Close()

	engine := costing.NewWithProvider(db, products.NewCostMethodProvider(db))
	var stockValue int64
	for _, p := range list {
		_, value, err := engine.StockValue(ctx, p.id)
		if err != nil {
			return fail("محاسبه ارزش کالا %s ناموفق بود: %v", p.id, err)
		}
		stockValue += value
	}

	var ledgerValue int64
	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(debit), 0) - COALESCE(SUM(credit), 0)
		   FROM journal_lines WHERE account_code = '1301'`).Scan(&ledgerValue); err != nil {
		return fail("خواندن مانده حساب ۱۳۰۱ ناموفق بود: %v", err)
	}
	if stockValue == ledgerValue {
		return Check{ID: id, Title: title, Status: StatusOK,
			Detail: fmt.Sprintf("برابر: %d ریال", stockValue)}
	}
	return Check{ID: id, Title: title, Status: StatusFail,
		Detail: fmt.Sprintf("ارزش انبار %d ریال، حساب ۱۳۰۱ %d ریال — اختلاف %d ریال",
			stockValue, ledgerValue, stockValue-ledgerValue)}
}

// periodCheck دورهٔ مالی بازِ پوشش‌دهندهٔ تاریخ امروز را بررسی می‌کند.
func periodCheck(ctx context.Context, db *sql.DB, now time.Time) Check {
	const id, title = "fiscal_period", "دورهٔ مالی"
	today := now.Format("2006-01-02")
	p, err := fiscal.ForDate(ctx, db, today)
	if err != nil {
		if domainerrors.Is(err, domainerrors.CodePeriodClosed) {
			return Check{ID: id, Title: title, Status: StatusFail,
				Error: fmt.Sprintf("برای تاریخ %s هیچ دورهٔ مالی تعریف نشده است", today)}
		}
		return Check{ID: id, Title: title, Status: StatusFail,
			Error: fmt.Sprintf("خواندن دورهٔ مالی برای تاریخ %s ناموفق بود: %v", today, err)}
	}
	if !p.IsOpen() {
		return Check{ID: id, Title: title, Status: StatusFail,
			Detail: fmt.Sprintf("دورهٔ پوشش‌دهندهٔ %s در وضعیت «%s» است؛ ثبت سند ممکن نیست", today, p.Status)}
	}
	return Check{ID: id, Title: title, Status: StatusOK,
		Detail: fmt.Sprintf("%s تا %s باز است (%s)", p.StartDate, p.EndDate, p.Name)}
}
