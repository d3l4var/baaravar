// Package tax — نرخ مالیات قابل تنظیم و محاسبه مالیات سطر
package tax

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/d3l4var/baaravar/internal/core/money"
)

// Config تنظیمات مالیات
type Config struct {
	Enabled bool
	RateBP  int64 // پایه یک‌ده‌هزارم (۹۰۰ = ۹٪)
}

// Load تنظیمات مالیات را از جدول settings می‌خواند. اگر تنظیمی نباشد،
// مالیات غیرفعال است.
func Load(ctx context.Context, tx *sql.Tx) (Config, error) {
	cfg := Config{}
	rows, err := tx.QueryContext(ctx,
		`SELECT key, value FROM settings WHERE category = 'tax'`)
	if err != nil {
		return cfg, fmt.Errorf("cannot read tax settings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return cfg, fmt.Errorf("cannot scan tax setting: %w", err)
		}
		switch key {
		case "enabled":
			cfg.Enabled = value == "1"
		case "rate_bp":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 && n <= 10000 {
				cfg.RateBP = n
			}
		}
	}
	if err := rows.Err(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Compute مالیات یک مبلغ را با نرخ پایه یک‌ده‌هزارم محاسبه می‌کند (گرد به ریال).
func Compute(amount, rateBP int64) (int64, error) {
	if amount <= 0 || rateBP <= 0 {
		return 0, nil
	}
	return money.MulDiv(amount, rateBP, 10000)
}

// LineTax مالیات یک سطر را برمی‌گرداند: مبلغ صریح کاربر مقدم است، وگرنه
// نرخ تنظیمات روی مبلغ خالص سطر (پس از تخفیف) اعمال می‌شود.
func LineTax(explicit, netAmount int64, cfg Config) (int64, error) {
	if explicit > 0 {
		return explicit, nil
	}
	if !cfg.Enabled {
		return 0, nil
	}
	return Compute(netAmount, cfg.RateBP)
}
