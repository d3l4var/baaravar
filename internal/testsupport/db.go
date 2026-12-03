// Package testsupport — ابزار مشترک تست‌های یکپارچه با SQLite واقعی
//
// تست‌ها روی دیتابیس موقت و Migrationهای واقعی اجرا می‌شوند؛ هیچ Mock
// برای لایه داده استفاده نمی‌شود (REPOSITORY_STRUCTURE §5).
package testsupport

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/core/ids"
)

// مقادیر ثابت محیط تست
const (
	PeriodID      = "fp-test-2026"
	LocationID    = "loc-main"
	FinancialDate = "2026-06-15"
	OpenDate      = "2026-01-01"
	CloseDate     = "2026-12-31"
)

// OpenDB دیتابیس موقت را می‌سازد، Migrationها را اجرا می‌کند و
// دوره مالی باز و کالاهای پایه را وارد می‌کند.
func OpenDB(t *testing.T) *sql.DB {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "baravar-test.db")
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("cannot open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	migDir := findMigrationsDir(t)
	if err := sqlite.NewMigrator(db, migDir).Up(); err != nil {
		t.Fatalf("cannot migrate test database: %v", err)
	}

	if _, err := db.Exec(
		`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES (?, ?, ?, ?, 'open', 1, ?)`,
		PeriodID, "دوره مالی تست", OpenDate, CloseDate, time.Now().UTC().UnixMilli(),
	); err != nil {
		t.Fatalf("cannot seed fiscal period: %v", err)
	}
	return db
}

// findMigrationsDir پوشه migrations را از دایرکتوری جاری تست به سمت بالا جست‌وجو می‌کند
// تا تست‌های هر پکیج بدون مسیر نسبی شکننده کار کنند.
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
	t.Fatalf("migrations directory not found above %s", dir)
	return ""
}

// CreateProduct کالای تست با روش بهای تمام‌شده مشخص می‌سازد.
func CreateProduct(t *testing.T, db *sql.DB, sku, name, costMethod string) string {
	t.Helper()
	id := ids.New("prd")
	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO products (id, sku, name, base_unit_id, cost_method, min_stock, is_active, is_service, created_at, updated_at)
		 VALUES (?, ?, ?, 'unit-piece', ?, 0, 1, 0, ?, ?)`,
		id, sku, name, costMethod, now, now,
	); err != nil {
		t.Fatalf("cannot seed product %s: %v", sku, err)
	}
	return id
}

// WithTx اجرای یک بلوک در تراکنش؛ در صورت خطا Rollback می‌شود.
func WithTx(t *testing.T, db *sql.DB, fn func(tx *sql.Tx) error) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin transaction: %v", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		t.Fatalf("transaction failed: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("cannot commit transaction: %v", err)
	}
}
