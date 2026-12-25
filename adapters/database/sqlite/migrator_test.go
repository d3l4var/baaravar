package sqlite_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
)

// migrationsDir پوشه migrations مخزن را از دایرکتوری تست پیدا می‌کند.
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
	t.Fatalf("migrations directory not found")
	return ""
}

func openTestDB(t *testing.T) (*sqlite.Connector, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "migrator-test.db")
	c := sqlite.NewConnector(path)
	return c, path
}

// اجرای دوباره Migrationها باید بی‌اثر باشد و تعداد اجراشده تغییر نکند.
func TestUpIsIdempotent(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	m := sqlite.NewMigrator(db, migrationsDir(t))
	if err := m.Up(); err != nil {
		t.Fatalf("first up failed: %v", err)
	}
	var first int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&first); err != nil {
		t.Fatalf("cannot count migrations: %v", err)
	}
	if first == 0 {
		t.Fatal("expected migrations to be recorded")
	}

	if err := m.Up(); err != nil {
		t.Fatalf("second up failed: %v", err)
	}
	var second int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&second); err != nil {
		t.Fatalf("cannot count migrations: %v", err)
	}
	if second != first {
		t.Fatalf("migrations must not re-apply: %d -> %d", first, second)
	}

	statuses, err := m.Status()
	if err != nil {
		t.Fatalf("cannot read status: %v", err)
	}
	for _, s := range statuses {
		if !s.Applied {
			t.Fatalf("migration %d must be applied", s.Version)
		}
		if s.AppliedAt == 0 {
			t.Fatalf("migration %d must have a real applied_at timestamp", s.Version)
		}
	}
}

// تغییر محتوای Migration اجراشده باید تشخیص داده شود (checksum drift).
func TestChecksumDriftDetected(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	file := filepath.Join(dir, "0001_init.sql")
	if err := os.WriteFile(file, []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;"), 0o644); err != nil {
		t.Fatalf("cannot write migration: %v", err)
	}

	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}

	// تغییر فایل پس از اجرا
	if err := os.WriteFile(file, []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;\n-- changed"), 0o644); err != nil {
		t.Fatalf("cannot rewrite migration: %v", err)
	}
	if err := m.Up(); err == nil {
		t.Fatal("expected checksum mismatch error after modifying an applied migration")
	}
}

// An applied migration disappearing from the directory must not be silently
// accepted; otherwise the database can be mistaken for a complete schema.
func TestUpFailsWhenAppliedMigrationIsMissing(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	first := filepath.Join(dir, "0001_init.sql")
	second := filepath.Join(dir, "0002_second.sql")
	if err := os.WriteFile(first, []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;"), 0o600); err != nil {
		t.Fatalf("write first migration: %v", err)
	}
	if err := os.WriteFile(second, []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY) STRICT;"), 0o600); err != nil {
		t.Fatalf("write second migration: %v", err)
	}

	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("initial migration failed: %v", err)
	}
	if err := os.Remove(first); err != nil {
		t.Fatalf("remove applied migration: %v", err)
	}
	if err := m.Up(); err == nil {
		t.Fatal("expected missing applied migration to fail closed")
	}
}

// A version is an immutable identity. Reusing it for a differently named
// migration must fail even if the replacement SQL happens to match.
func TestUpFailsWhenAppliedMigrationVersionIsRenamed(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	original := filepath.Join(dir, "0001_init.sql")
	if err := os.WriteFile(original, []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;"), 0o600); err != nil {
		t.Fatalf("write migration: %v", err)
	}
	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("initial migration failed: %v", err)
	}
	if err := os.Rename(original, filepath.Join(dir, "0001_reused_version.sql")); err != nil {
		t.Fatalf("rename migration: %v", err)
	}
	if err := m.Up(); err == nil {
		t.Fatal("expected reused migration version to fail")
	}
}

// Duplicate version numbers are ambiguous and must be rejected before any SQL
// is executed.
func TestUpFailsOnDuplicateMigrationVersions(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	for _, name := range []string{"0001_first.sql", "0001_second.sql"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("SELECT 1;"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := sqlite.NewMigrator(db, dir).Up(); err == nil {
		t.Fatal("expected duplicate migration version to fail")
	}
}

// A SQL file with no explicit version/name pair must not be silently skipped.
func TestUpFailsOnMalformedMigrationFilename(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "unversioned.sql"), []byte("SELECT 1;"), 0o600); err != nil {
		t.Fatalf("write malformed migration: %v", err)
	}
	if err := sqlite.NewMigrator(db, dir).Up(); err == nil {
		t.Fatal("expected malformed migration filename to fail")
	}
}


// An older migration introduced after a higher version was applied must not
// execute out of order. The operator must use a reviewed rebuild/upgrade path.
func TestUpFailsWhenUnappliedMigrationPrecedesAppliedVersion(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	first := filepath.Join(dir, "0001_init.sql")
	later := filepath.Join(dir, "0003_later.sql")
	if err := os.WriteFile(first, []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;"), 0o600); err != nil {
		t.Fatalf("write first migration: %v", err)
	}
	if err := os.WriteFile(later, []byte("CREATE TABLE t3 (id TEXT PRIMARY KEY) STRICT;"), 0o600); err != nil {
		t.Fatalf("write later migration: %v", err)
	}
	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("initial migration failed: %v", err)
	}
	middle := filepath.Join(dir, "0002_middle.sql")
	if err := os.WriteFile(middle, []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY) STRICT;"), 0o600); err != nil {
		t.Fatalf("write middle migration: %v", err)
	}
	if err := m.Up(); err == nil {
		t.Fatal("expected out-of-order migration to fail closed")
	}
	if got := countAppliedMigrations(t, db); got != 2 {
		t.Fatalf("out-of-order attempt changed migration ledger: got %d applied, want 2", got)
	}
}

func countAppliedMigrations(t *testing.T, db interface{ QueryRow(string, ...any) *sql.Row }) int {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("count applied migrations: %v", err)
	}
	return count
}
