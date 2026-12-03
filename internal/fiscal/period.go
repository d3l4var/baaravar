// Package fiscal — دوره مالی (مالکیت: ماژول Fiscal)
//
// قاعده REV-001: fiscal_periods منحصراً تحت مالکیت Fiscal است؛ ماژول‌های دیگر
// فقط از طریق این قرارداد به آن دسترسی دارند.
package fiscal

import (
	"context"
	"database/sql"
	"fmt"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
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
