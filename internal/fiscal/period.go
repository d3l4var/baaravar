// Package fiscal — دوره مالی (مالکیت: ماژول Fiscal)
//
// قاعده REV-001: fiscal_periods منحصراً تحت مالکیت Fiscal است؛ ماژول‌های دیگر
// فقط از طریق این قرارداد به آن دسترسی دارند.
package fiscal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/jalali"
)

// Period دوره مالی
type Period struct {
	ID        string
	Name      string
	StartDate string // ISO-8601 میلادی
	EndDate   string
	Status    string // open | closing | closed | reopened
}

// IsOpen آیا ثبت سند در این دوره مجاز است
func (p Period) IsOpen() bool {
	return p.Status == "open" || p.Status == "reopened"
}

// Querier حداقل قرارداد دسترسی به دیتابیس (تا در تراکنش هم قابل استفاده باشد)
type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ForDate دوره‌ای را که تاریخ داده‌شده در آن قرار می‌گیرد برمی‌گرداند.
func ForDate(ctx context.Context, q Querier, date string) (Period, error) {
	var p Period
	err := q.QueryRowContext(ctx,
		`SELECT id, name, start_date, end_date, status
		   FROM fiscal_periods
		  WHERE start_date <= ? AND end_date >= ?
		  ORDER BY start_date DESC
		  LIMIT 1`, date, date).
		Scan(&p.ID, &p.Name, &p.StartDate, &p.EndDate, &p.Status)
	if err == sql.ErrNoRows {
		return Period{}, domainerrors.NewWithDetail(domainerrors.CodePeriodClosed,
			"برای تاریخ مالی هیچ دوره مالی تعریف نشده است", date)
	}
	if err != nil {
		return Period{}, fmt.Errorf("cannot load fiscal period: %w", err)
	}
	return p, nil
}

// RequireOpen دوره تاریخ داده‌شده را برمی‌گرداند و باز بودن آن را الزام می‌کند.
func RequireOpen(ctx context.Context, q Querier, date string) (Period, error) {
	p, err := ForDate(ctx, q, date)
	if err != nil {
		return Period{}, err
	}
	if !p.IsOpen() {
		return Period{}, domainerrors.ErrPeriodClosed(p.ID)
	}
	return p, nil
}

// EnsureYearPeriod اگر هیچ دوره مالی فعالی برای تاریخ داده‌شده وجود نداشته
// باشد، دوره سال شمسی آن تاریخ را می‌سازد. نصب تازه بدون این کار هیچ سندی
// قابل ثبت نیست («هیچ دوره مالی تعریف نشده است»).
func EnsureYearPeriod(ctx context.Context, db *sql.DB, today string) (Period, error) {
	if p, err := ForDate(ctx, db, today); err == nil {
		// دورهٔ بسته هرگز نباید «جاری» علامت بخورد؛ وگرنه ثبت سند روی دورهٔ
		// بسته انتظار می‌رود و کاربر گمان می‌کند دوره فعال است.
		if p.IsOpen() {
			if _, err := db.ExecContext(ctx,
				`UPDATE fiscal_periods SET is_current = CASE WHEN id = ? THEN 1 ELSE 0 END`, p.ID); err != nil {
				return Period{}, fmt.Errorf("cannot mark current period: %w", err)
			}
		}
		return p, nil
	} else if !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		return Period{}, err
	}

	jy, _, _, err := jalali.FromGregorian(today)
	if err != nil {
		return Period{}, err
	}
	start, err := jalali.ToGregorian(jy, 1, 1)
	if err != nil {
		return Period{}, err
	}
	lastDay, err := jalali.LastDayOfYear(jy)
	if err != nil {
		return Period{}, err
	}
	end, err := jalali.ToGregorian(jy, 12, lastDay)
	if err != nil {
		return Period{}, err
	}

	now := time.Now().UTC().UnixMilli()
	p := Period{
		ID:        ids.New("fp"),
		Name:      fmt.Sprintf("سال مالی %d", jy),
		StartDate: start,
		EndDate:   end,
		Status:    "open",
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Period{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()
	// اگر دورهٔ سفارشی بخشی از این سال را پوشش داده باشد، ساخت خودکار دورهٔ
	// سالانه هم‌پوشانی ایجاد می‌کند؛ باید صریحاً جلوگیری شود.
	var overlapID string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM fiscal_periods WHERE start_date <= ? AND end_date >= ? LIMIT 1`,
		end, start).Scan(&overlapID)
	if err == nil {
		return Period{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"بازهٔ سال مالی با دورهٔ موجود هم‌پوشانی دارد", overlapID)
	} else if err != sql.ErrNoRows {
		return Period{}, fmt.Errorf("cannot check period overlap: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES (?, ?, ?, ?, 'open', 1, ?)`,
		p.ID, p.Name, p.StartDate, p.EndDate, now); err != nil {
		return Period{}, fmt.Errorf("cannot create fiscal period: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE fiscal_periods SET is_current = CASE WHEN id = ? THEN 1 ELSE 0 END`, p.ID); err != nil {
		return Period{}, fmt.Errorf("cannot mark current period: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Period{}, fmt.Errorf("cannot commit fiscal period: %w", err)
	}
	return p, nil
}

// validatePeriodRange بازهٔ دوره را اعتبارسنجی می‌کند: تاریخ‌ها ISO-8601 میلادی
// و پایان باید اکیداً بعد از شروع باشد (قید جدول fiscal_periods).
func validatePeriodRange(start, end string) error {
	if _, err := time.Parse("2006-01-02", start); err != nil {
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"تاریخ شروع دوره نامعتبر است", start)
	}
	if _, err := time.Parse("2006-01-02", end); err != nil {
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"تاریخ پایان دوره نامعتبر است", end)
	}
	if end <= start {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"تاریخ پایان دوره باید بعد از تاریخ شروع باشد")
	}
	return nil
}

// CreatePeriod یک دوره مالی سفارشی می‌سازد. بازه نباید با هیچ دورهٔ موجود
// هم‌پوشانی داشته باشد. اگر هیچ دورهٔ جاری وجود نداشته باشد، این دوره جاری
// علامت می‌خورد.
func CreatePeriod(ctx context.Context, db *sql.DB, name, start, end string) (Period, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Period{}, domainerrors.New(domainerrors.CodeValidationFailed, "نام دوره مالی الزامی است")
	}
	if err := validatePeriodRange(start, end); err != nil {
		return Period{}, err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Period{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var overlapID string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM fiscal_periods WHERE start_date <= ? AND end_date >= ? LIMIT 1`,
		end, start).Scan(&overlapID)
	if err == nil {
		return Period{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"بازهٔ دوره با دورهٔ موجود هم‌پوشانی دارد", overlapID)
	} else if err != sql.ErrNoRows {
		return Period{}, fmt.Errorf("cannot check period overlap: %w", err)
	}

	var currentCount int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM fiscal_periods WHERE is_current = 1 AND status IN ('open', 'reopened')`).Scan(&currentCount); err != nil {
		return Period{}, fmt.Errorf("cannot count current periods: %w", err)
	}
	isCurrent := 0
	if currentCount == 0 {
		isCurrent = 1
	}

	p := Period{
		ID:        ids.New("fp"),
		Name:      name,
		StartDate: start,
		EndDate:   end,
		Status:    "open",
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES (?, ?, ?, ?, 'open', ?, ?)`,
		p.ID, p.Name, p.StartDate, p.EndDate, isCurrent, time.Now().UTC().UnixMilli()); err != nil {
		return Period{}, fmt.Errorf("cannot create fiscal period: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Period{}, fmt.Errorf("cannot commit fiscal period: %w", err)
	}
	return p, nil
}

// UpdatePeriod نام و/یا بازهٔ یک دوره را ویرایش می‌کند.
//
// قواعد:
//   - دورهٔ بسته قابل ویرایش نیست.
//   - اگر دوره دارای سند ثبت‌شده باشد (رویداد کسب‌وکار یا سند حسابداری)، بازهٔ
//     آن قابل تغییر نیست و فقط نام قابل ویرایش است.
//   - بازهٔ جدید نباید با دورهٔ دیگری هم‌پوشانی داشته باشد.
func UpdatePeriod(ctx context.Context, db *sql.DB, id, name, start, end string) (Period, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Period{}, domainerrors.New(domainerrors.CodeValidationFailed, "نام دوره مالی الزامی است")
	}
	if err := validatePeriodRange(start, end); err != nil {
		return Period{}, err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Period{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var current Period
	err = tx.QueryRowContext(ctx,
		`SELECT id, name, start_date, end_date, status FROM fiscal_periods WHERE id = ?`, id).
		Scan(&current.ID, &current.Name, &current.StartDate, &current.EndDate, &current.Status)
	if err == sql.ErrNoRows {
		return Period{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
			"دوره مالی یافت نشد", id)
	}
	if err != nil {
		return Period{}, fmt.Errorf("cannot load fiscal period: %w", err)
	}
	if current.Status == "closed" {
		return Period{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"دوره مالی بسته قابل ویرایش نیست", id)
	}

	datesChanged := start != current.StartDate || end != current.EndDate
	if datesChanged {
		var posted int
		if err := tx.QueryRowContext(ctx,
			`SELECT (SELECT COUNT(*) FROM business_events WHERE fiscal_period_id = ?) +
			        (SELECT COUNT(*) FROM journal_entries WHERE fiscal_period_id = ?)`,
			id, id).Scan(&posted); err != nil {
			return Period{}, fmt.Errorf("cannot count posted documents: %w", err)
		}
		if posted > 0 {
			return Period{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
				"این دوره سند ثبت‌شده دارد؛ بازهٔ آن قابل تغییر نیست", id)
		}
		var overlapID string
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM fiscal_periods WHERE start_date <= ? AND end_date >= ? AND id <> ? LIMIT 1`,
			end, start, id).Scan(&overlapID)
		if err == nil {
			return Period{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
				"بازهٔ دوره با دورهٔ موجود هم‌پوشانی دارد", overlapID)
		} else if err != sql.ErrNoRows {
			return Period{}, fmt.Errorf("cannot check period overlap: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE fiscal_periods SET name = ?, start_date = ?, end_date = ? WHERE id = ?`,
		name, start, end, id); err != nil {
		return Period{}, fmt.Errorf("cannot update fiscal period: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Period{}, fmt.Errorf("cannot commit fiscal period: %w", err)
	}
	current.Name, current.StartDate, current.EndDate = name, start, end
	return current, nil
}
