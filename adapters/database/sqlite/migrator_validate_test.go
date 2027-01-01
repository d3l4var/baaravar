package healthcheck

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
)

// writeSingleMigration یک پوشهٔ موقت با یک فایل Migration می‌سازد.
func writeSingleMigration(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("cannot write migration: %v", err)
	}
	return dir
}

// Validate روی دیتابیس کاملاً مهاجرت‌شده باید سالم و بدون معوق باشد.
func TestValidateHealthyOnFullyAppliedDatabase(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	m := sqlite.NewMigrator(db, migrationsDir(t))
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}

	v := m.Validate(context.Background())
	if !v.Healthy {
		t.Fatalf("expected healthy validation: %+v", v)
	}
	if len(v.Applied) == 0 {
		t.Fatal("expected applied migrations")
	}
	if len(v.Pending) != 0 || len(v.Missing) != 0 || len(v.Modified) != 0 ||
		len(v.Renamed) != 0 || len(v.Duplicates) != 0 || len(v.Errors) != 0 {
		t.Fatalf("unexpected validation state: %+v", v)
	}
}

// تغییر محتوای فایل اجراشده باید به‌صورت ساخت‌یافته گزارش شود.
func TestValidateDetectsModifiedMigration(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := writeSingleMigration(t, "0001_init.sql", "CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;")
	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0001_init.sql"),
		[]byte("CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;\n-- changed"), 0o644); err != nil {
		t.Fatalf("cannot rewrite migration: %v", err)
	}

	v := m.Validate(context.Background())
	if v.Healthy || len(v.Modified) != 1 || v.Modified[0].Version != 1 {
		t.Fatalf("expected one modified migration: %+v", v)
	}
}

// حذف فایل مایگریشن اجراشده نباید نادیده گرفته شود.
func TestValidateDetectsMissingMigrationFile(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := writeSingleMigration(t, "0001_init.sql", "CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;")
	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "0001_init.sql")); err != nil {
		t.Fatalf("cannot remove migration: %v", err)
	}

	v := m.Validate(context.Background())
	if v.Healthy || len(v.Missing) != 1 || v.Missing[0].Version != 1 {
		t.Fatalf("expected one missing migration: %+v", v)
	}
}

// تغییر نام فایل اجراشده باید از حذف فایل تفکیک شود.
func TestValidateDetectsRenamedMigration(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := writeSingleMigration(t, "0001_init.sql", "CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;")
	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}
	if err := os.Rename(filepath.Join(dir, "0001_init.sql"), filepath.Join(dir, "0001_renamed.sql")); err != nil {
		t.Fatalf("cannot rename migration: %v", err)
	}

	v := m.Validate(context.Background())
	if v.Healthy || len(v.Renamed) != 1 || v.Renamed[0].Version != 1 {
		t.Fatalf("expected one renamed migration: %+v", v)
	}
	if len(v.Missing) != 0 {
		t.Fatalf("renamed file must not be reported as missing: %+v", v)
	}
}

// نسخهٔ تکراری فایل‌ها باید ساخت‌یافته گزارش شود و مسیر را ناسالم علامت بزند.
func TestValidateDetectsDuplicateVersions(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := writeSingleMigration(t, "0001_init.sql", "CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;")
	if err := os.WriteFile(filepath.Join(dir, "0001_copy.sql"), []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY) STRICT;"), 0o644); err != nil {
		t.Fatalf("cannot write duplicate migration: %v", err)
	}

	m := sqlite.NewMigrator(db, dir)
	v := m.Validate(context.Background())
	if v.Healthy || len(v.Duplicates) != 1 {
		t.Fatalf("expected one duplicate version: %+v", v)
	}
	if !strings.Contains(v.Duplicates[0], "0001") {
		t.Fatalf("duplicate report must name the version: %q", v.Duplicates[0])
	}
}

// فایل معوق فقط گزارش می‌شود؛ سلامت ساختاری را خراب نمی‌کند.
func TestValidateReportsPendingWithoutMarkingUnhealthy(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := writeSingleMigration(t, "0001_init.sql", "CREATE TABLE t1 (id TEXT PRIMARY KEY) STRICT;")
	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0002_more.sql"), []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY) STRICT;"), 0o644); err != nil {
		t.Fatalf("cannot write pending migration: %v", err)
	}

	v := m.Validate(context.Background())
	if len(v.Pending) != 1 || v.Pending[0].Version != 2 {
		t.Fatalf("expected one pending migration: %+v", v)
	}
	if !v.Healthy || len(v.Missing) != 0 || len(v.Modified) != 0 {
		t.Fatalf("pending must not break structural health: %+v", v)
	}
}

// مایگریشن معوق با نسخهٔ پایین‌تر از اجراشده‌ها تاریخچه را غیر یکنوا می‌کند.
func TestValidateDetectsNonMonotonicHistory(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := writeSingleMigration(t, "0050_init.sql", "CREATE TABLE t50 (id TEXT PRIMARY KEY) STRICT;")
	m := sqlite.NewMigrator(db, dir)
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0002_late.sql"), []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY) STRICT;"), 0o644); err != nil {
		t.Fatalf("cannot write late migration: %v", err)
	}

	v := m.Validate(context.Background())
	if v.Healthy || len(v.Errors) == 0 {
		t.Fatalf("expected non-monotonic history error: %+v", v)
	}
	if !strings.Contains(strings.Join(v.Errors, " | "), "precedes") {
		t.Fatalf("error must describe the non-monotonic history: %+v", v.Errors)
	}
}

// Validate نباید چیزی در دیتابیس بنویسد — حتی ارتقای checksum.
func TestValidateDoesNotMutateDatabase(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	m := sqlite.NewMigrator(db, migrationsDir(t))
	if err := m.Up(); err != nil {
		t.Fatalf("up failed: %v", err)
	}

	// checksum نسخهٔ ۱ را عمداً خراب می‌کنیم؛ Validate باید آن را Modified
	// گزارش کند اما اجازهٔ بازنویسی/ارتقای آن را نداشته باشد.
	if _, err := db.Exec(`UPDATE schema_migrations SET checksum = 'deadbeef' WHERE version = 1`); err != nil {
		t.Fatalf("cannot tamper checksum: %v", err)
	}
	var appliedAtBefore int64
	if err := db.QueryRow(`SELECT applied_at FROM schema_migrations WHERE version = 1`).Scan(&appliedAtBefore); err != nil {
		t.Fatalf("cannot read applied_at: %v", err)
	}

	v := m.Validate(context.Background())
	if v.Healthy || len(v.Modified) != 1 || v.Modified[0].Version != 1 {
		t.Fatalf("expected tampered checksum to be reported: %+v", v)
	}

	var checksumAfter string
	var appliedAtAfter int64
	if err := db.QueryRow(`SELECT checksum, applied_at FROM schema_migrations WHERE version = 1`).
		Scan(&checksumAfter, &appliedAtAfter); err != nil {
		t.Fatalf("cannot re-read ledger: %v", err)
	}
	if checksumAfter != "deadbeef" || appliedAtAfter != appliedAtBefore {
		t.Fatalf("Validate must be read-only: checksum=%q applied_at %d -> %d",
			checksumAfter, appliedAtBefore, appliedAtAfter)
	}
}

// روی دیتابیس بدون جدول schema_migrations هم نباید کجدار و مغرور سلامت بگوید.
func TestValidateFailsOnDatabaseWithoutMigrationLedger(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	// دیتابیس تازه هیچ جدولی ندارد؛ Validate باید شکست ثبت کند نه سلامت.
	m := sqlite.NewMigrator(db, migrationsDir(t))
	v := m.Validate(context.Background())
	if v.Healthy || len(v.Errors) == 0 {
		t.Fatalf("missing ledger must be a failure: %+v", v)
	}
}
