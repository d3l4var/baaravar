// Package testsupport — ابزار مشترک تست‌های یکپارچه با SQLite واقعی
//
// تست‌ها روی دیتابیس موقت و Migrationهای واقعی اجرا می‌شوند؛ هیچ Mock
// برای لایه داده استفاده نمی‌شود (REPOSITORY_STRUCTURE §5).
package testsupport

import (
	"database/sql"
	"fmt"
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
func OpenDB(t testing.TB) *sql.DB {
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

	// Some cheque lifecycle operations intentionally use the system date
	// when posting their settlement journal. Keep the test database valid
	// across calendar-year boundaries without changing the fixed financial
	// date used by the deterministic sales/purchase fixtures.
	now := time.Now()
	today := now.Format("2006-01-02")
	var coveringOpenPeriods int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM fiscal_periods
		  WHERE status = 'open' AND start_date <= ? AND end_date >= ?`,
		today, today,
	).Scan(&coveringOpenPeriods); err != nil {
		t.Fatalf("cannot check current test fiscal period: %v", err)
	}
	if coveringOpenPeriods == 0 {
		year := now.Year()
		startDate := fmt.Sprintf("%04d-01-01", year)
		endDate := fmt.Sprintf("%04d-12-31", year)
		if _, err := db.Exec(
			`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
			 VALUES (?, ?, ?, ?, 'open', 0, ?)`,
			fmt.Sprintf("fp-test-current-%d", year), "دوره مالی جاری تست",
			startDate, endDate, now.UTC().UnixMilli(),
		); err != nil {
			t.Fatalf("cannot seed current test fiscal period: %v", err)
		}
	}
	return db
}

// findMigrationsDir پوشه migrations را از دایرکتوری جاری تست به سمت بالا جست‌وجو می‌کند
// تا تست‌های هر پکیج بدون مسیر نسبی شکننده کار کنند.
func findMigrationsDir(t testing.TB) string {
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
	// هر کالا دقیقاً یک واحد پایه معتبر دارد (ERD §12).
	if _, err := db.Exec(
		`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator, factor_denominator, is_active, created_at)
		 VALUES (?, ?, 'unit-piece', 1, 1, 1, 1, ?)`,
		ids.New("pu"), id, now,
	); err != nil {
		t.Fatalf("cannot seed product unit for %s: %v", sku, err)
	}
	return id
}

// CreateCustomer شخص مشتری تست می‌سازد.
func CreateCustomer(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	id := ids.New("cnt")
	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO contacts (id, name, contact_type, is_active, created_at, updated_at)
		 VALUES (?, ?, 'individual', 1, ?, ?)`, id, name, now, now); err != nil {
		t.Fatalf("cannot seed customer: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
		 VALUES (?, ?, 'customer', 1, ?)`, ids.New("cr"), id, now); err != nil {
		t.Fatalf("cannot seed customer role: %v", err)
	}
	return id
}

// CreateSupplier شخص تأمین‌کننده تست می‌سازد.
func CreateSupplier(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	id := ids.New("sup")
	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO contacts (id, name, contact_type, is_active, created_at, updated_at)
		 VALUES (?, ?, 'organization', 1, ?, ?)`, id, name, now, now); err != nil {
		t.Fatalf("cannot seed supplier: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
		 VALUES (?, ?, 'supplier', 1, ?)`, ids.New("cr"), id, now); err != nil {
		t.Fatalf("cannot seed supplier role: %v", err)
	}
	return id
}

// CreateCategory دسته‌بندی تست می‌سازد و شناسه آن را برمی‌گرداند.
func CreateCategory(t *testing.T, db *sql.DB, code, name string) string {
	t.Helper()
	id := ids.New("cat")
	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO categories (id, name, code, level, is_active, created_at)
		 VALUES (?, ?, ?, 1, 1, ?)`, id, name, code, now); err != nil {
		t.Fatalf("cannot seed category: %v", err)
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
