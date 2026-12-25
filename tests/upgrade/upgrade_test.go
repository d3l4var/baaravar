package upgrade_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/fiscal"
)

// پورت آزمون ارتقای شاخهٔ P0 (tests/upgrade) به شاخهٔ اصلاحات بحرانی.
// پایگاه‌های ساخته‌شده روی وضعیت‌های قدیمی (از جمله ۴۶ = وضعیت فعلی main)
// باید بدون از دست رفتن ردیف‌های تاریخی و بدون شکستن نامتغیرها به طرح جاری ارتقا یابند.

// migrationsDir پوشه migrations را از دایرکتوری جاری تست پیدا می‌کند.
func migrationsDir(t *testing.T) string {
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
	t.Fatal("migrations directory not found")
	return ""
}

func migrationFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("cannot read migrations: %v", err)
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".sql" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// copyMigrations copies the first n migration files into a temporary directory.
func copyMigrations(t *testing.T, src string, names []string, n int) string {
	t.Helper()
	dst := t.TempDir()
	for _, name := range names[:n] {
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatalf("cannot read migration %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dst, name), raw, 0o600); err != nil {
			t.Fatalf("cannot copy migration %s: %v", name, err)
		}
	}
	return dst
}

func countRows(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("cannot count (%s): %v", query, err)
	}
	return n
}

// UPGRADE-001: databases created at representative older migration states upgrade
// to the current schema without losing historical rows or breaking invariants.
func TestUpgradeFromOlderMigrationStates(t *testing.T) {
	fullDir := migrationsDir(t)
	names := migrationFiles(t, fullDir)
	total := len(names)
	if total < 50 {
		t.Fatalf("expected at least 50 migrations, found %d", total)
	}

	// ۴۶ = وضعیت فعلی main (شاخهٔ اصلاحات بحرانی migrationهای ۰۰۴۷ به بعد را اضافه می‌کند)
	for _, oldCount := range []int{22, 30, 38, 41, 44, 46} {
		oldCount := oldCount
		t.Run("from_"+itoa(oldCount), func(t *testing.T) {
			partialDir := copyMigrations(t, fullDir, names, oldCount)
			dbPath := filepath.Join(t.TempDir(), "legacy.db")
			db, err := sqlite.NewConnector(dbPath).Connect()
			if err != nil {
				t.Fatalf("cannot connect: %v", err)
			}
			defer db.Close()

			if err := sqlite.NewMigrator(db, partialDir).Up(); err != nil {
				t.Fatalf("cannot migrate to legacy state: %v", err)
			}
			if got := countRows(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != oldCount {
				t.Fatalf("expected %d applied migrations, got %d", oldCount, got)
			}

			// یک دوره تاریخی که نباید در ارتقا دست‌کاری شود
			if _, err := db.Exec(
				`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
				 VALUES ('fp-legacy', 'دوره تاریخی', '2020-03-20', '2021-03-20', 'closed', 0, 1)`); err != nil {
				t.Fatalf("cannot seed legacy period: %v", err)
			}

			if err := sqlite.NewMigrator(db, fullDir).Up(); err != nil {
				t.Fatalf("upgrade failed: %v", err)
			}
			if got := countRows(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != total {
				t.Fatalf("expected %d applied migrations after upgrade, got %d", total, got)
			}

			var name, start, end, status string
			if err := db.QueryRow(
				`SELECT name, start_date, end_date, status FROM fiscal_periods WHERE id = 'fp-legacy'`).
				Scan(&name, &start, &end, &status); err != nil {
				t.Fatalf("legacy period lost: %v", err)
			}
			if name != "دوره تاریخی" || start != "2020-03-20" || end != "2021-03-20" || status != "closed" {
				t.Fatalf("legacy period changed: %s %s..%s %s", name, start, end, status)
			}

			var integrity string
			if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
				t.Fatalf("integrity check failed: %q (%v)", integrity, err)
			}
			if unbalanced := countRows(t, db, `
				SELECT COUNT(*) FROM journal_entries je
				 WHERE je.status = 'posted'
				   AND (SELECT COALESCE(SUM(debit),0) FROM journal_lines WHERE journal_entry_id = je.id)
				     <> (SELECT COALESCE(SUM(credit),0) FROM journal_lines WHERE journal_entry_id = je.id)`); unbalanced != 0 {
				t.Fatalf("unbalanced journal entries after upgrade: %d", unbalanced)
			}

			// ستون‌های port‌شده باید پس از ارتقا موجود باشند
			for _, col := range []struct{ table, column string }{
				{"sales_return_items", "return_tax"},
				{"purchase_return_items", "landed_cost_reversed"},
			} {
				if n := countRows(t, db,
					`SELECT COUNT(*) FROM pragma_table_info('`+col.table+`') WHERE name = '`+col.column+`'`); n != 1 {
					t.Fatalf("expected column %s.%s after upgrade", col.table, col.column)
				}
			}

			// پس از ارتقا، راه‌اندازی دوره مالی جاری باید کار کند.
			p, err := fiscal.EnsureYearPeriod(context.Background(), db, time.Now().Format("2006-01-02"))
			if err != nil {
				t.Fatalf("cannot ensure current period after upgrade: %v", err)
			}
			if p.ID == "" || !p.IsOpen() {
				t.Fatalf("unexpected current period after upgrade: %+v", p)
			}
		})
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
