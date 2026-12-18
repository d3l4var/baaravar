// Package fiscal — دوره مالی (مالکیت: ماژول Fiscal)
//
// قاعده REV-001: fiscal_periods منحصراً تحت مالکیت Fiscal است؛ ماژول‌های دیگر
// فقط از طریق این قرارداد به آن دسترسی دارند.
package fiscal

import (
	"context"
	"database/sql"
	"fmt"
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
		// اطمینان از اینکه دقیقاً یک دوره «جاری» علامت خورده است؛ در غیر این
		// صورت رابط کاربری هیچ دوره جاری نشان نمی‌دهد.
		if _, err := db.ExecContext(ctx,
			`UPDATE fiscal_periods SET is_current = CASE WHEN id = ? THEN 1 ELSE 0 END`, p.ID); err != nil {
			return Period{}, fmt.Errorf("cannot mark current period: %w", err)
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
	if _, err := db.ExecContext(ctx,
		`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES (?, ?, ?, ?, 'open', 1, ?)`,
		p.ID, p.Name, p.StartDate, p.EndDate, now); err != nil {
		return Period{}, fmt.Errorf("cannot create fiscal period: %w", err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE fiscal_periods SET is_current = CASE WHEN id = ? THEN 1 ELSE 0 END`, p.ID); err != nil {
		return Period{}, fmt.Errorf("cannot mark current period: %w", err)
	}
	return p, nil
}
