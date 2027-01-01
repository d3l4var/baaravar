package backup_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/backup"
)

func TestCorruptRestoreImageNeverReplacesCurrentDatabase(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "baravar.db")
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("connect database: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE restore_sentinel (value TEXT NOT NULL); INSERT INTO restore_sentinel(value) VALUES ('keep-me')"); err != nil {
		t.Fatalf("seed current database: %v", err)
	}

	corruptPath := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corruptPath, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt image: %v", err)
	}
	if _, err := backup.Replace(corruptPath, dbPath); err == nil {
		t.Fatal("expected corrupt restore image to be rejected")
	}

	var value string
	if err := db.QueryRow("SELECT value FROM restore_sentinel").Scan(&value); err != nil {
		t.Fatalf("current database must remain readable after rejected restore: %v", err)
	}
	if value != "keep-me" {
		t.Fatalf("current database was changed: %q", value)
	}
}

// findMigrationsDir پوشه migrations مخزن را از دایرکتوری تست به سمت بالا می‌یابد.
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
	t.Fatalf("migrations directory not found")
	return ""
}

// seedSourceDB یک پایگاه‌دادهٔ منبعِ مهاجرت‌شده با مقدار مشخص می‌سازد؛
// لجر مایگریشن لازم است چون inspectFile شمارش schema_migrations را الزام می‌کند.
func seedSourceDB(t *testing.T, path string) {
	t.Helper()
	src, err := sqlite.NewConnector(path).Connect()
	if err != nil {
		t.Fatalf("connect source database: %v", err)
	}
	if err := sqlite.NewMigrator(src, findMigrationsDir(t)).Up(); err != nil {
		t.Fatalf("migrate source database: %v", err)
	}
	if _, err := src.Exec("CREATE TABLE restored (value TEXT NOT NULL); INSERT INTO restored(value) VALUES ('from-backup')"); err != nil {
		t.Fatalf("seed source database: %v", err)
	}
	if err := src.Close(); err != nil {
		t.Fatalf("close source database: %v", err)
	}
}

// currentSentinelDB پایگاه‌دادهٔ فعلی با نگهبان «keep-me» می‌سازد و می‌بندد.
func currentSentinelDB(t *testing.T, path string) {
	t.Helper()
	db, err := sqlite.NewConnector(path).Connect()
	if err != nil {
		t.Fatalf("connect database: %v", err)
	}
	if _, err := db.Exec("CREATE TABLE restore_sentinel (value TEXT NOT NULL); INSERT INTO restore_sentinel(value) VALUES ('keep-me')"); err != nil {
		t.Fatalf("seed current database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close current database: %v", err)
	}
}

func assertSentinelIntact(t *testing.T, dbPath string) {
	t.Helper()
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("connect current database after rejected restore: %v", err)
	}
	defer db.Close()
	var value string
	if err := db.QueryRow("SELECT value FROM restore_sentinel").Scan(&value); err != nil {
		t.Fatalf("current database must remain readable after rejected restore: %v", err)
	}
	if value != "keep-me" {
		t.Fatalf("current database was changed: %q", value)
	}
}

// P0-03: مسیر پشتیبان نباید پیوند نمادین باشد؛ بازیابی رد می‌شود و
// پایگاه‌دادهٔ فعلی دست‌نخورده می‌ماند.
func TestReplaceRejectsSymlinkBackupPath(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "baravar.db")
	currentSentinelDB(t, dbPath)
	srcDBPath := filepath.Join(dir, "source.db")
	seedSourceDB(t, srcDBPath)

	link := filepath.Join(dir, "backup-link.db")
	if err := os.Symlink(srcDBPath, link); err != nil {
		t.Skipf("symlinks not supported on this platform: %v", err)
	}

	if _, err := backup.Replace(link, dbPath); err == nil {
		t.Fatal("expected symlink backup path to be rejected")
	}
	assertSentinelIntact(t, dbPath)
}

// P0-03: مسیر پایگاه‌داده هم نباید پیوند نمادین باشد.
func TestReplaceRejectsSymlinkDatabasePath(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "baravar.db")
	currentSentinelDB(t, dbPath)
	srcDBPath := filepath.Join(dir, "source.db")
	seedSourceDB(t, srcDBPath)

	link := filepath.Join(dir, "db-link.db")
	if err := os.Symlink(dbPath, link); err != nil {
		t.Skipf("symlinks not supported on this platform: %v", err)
	}

	if _, err := backup.Replace(srcDBPath, link); err == nil {
		t.Fatal("expected symlink database path to be rejected")
	}
	assertSentinelIntact(t, dbPath)
}

// P0-03: بازیابی موفق فایل موقت را پاک می‌کند، فایل‌های جانبی کهنهٔ WAL/SHM
// را حذف می‌کند، مجوز فایل را 0600 نگه می‌دارد و دادهٔ پشتیبان را برمی‌گرداند.
func TestReplaceCleanupPermissionsSidecarsAndData(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "baravar.db")
	currentSentinelDB(t, dbPath)
	srcDBPath := filepath.Join(dir, "source.db")
	seedSourceDB(t, srcDBPath)

	// فایل‌های جانبی کهنه متعلق به پایگاه‌دادهٔ قبلی
	if err := os.WriteFile(dbPath+"-wal", []byte("stale-wal"), 0o600); err != nil {
		t.Fatalf("write stale WAL: %v", err)
	}
	if err := os.WriteFile(dbPath+"-shm", []byte("stale-shm"), 0o600); err != nil {
		t.Fatalf("write stale SHM: %v", err)
	}

	if _, err := backup.Replace(srcDBPath, dbPath); err != nil {
		t.Fatalf("replace: %v", err)
	}

	if st, err := os.Stat(dbPath); err != nil {
		t.Fatalf("stat restored database: %v", err)
	} else if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("restored database permissions = %v, want 0600", st.Mode().Perm())
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(dbPath + suffix); !os.IsNotExist(err) {
			t.Fatalf("stale %s must be removed after restore", suffix)
		}
	}
	if matches, _ := filepath.Glob(dbPath + ".restore.*"); len(matches) != 0 {
		t.Fatalf("temporary restore files must be cleaned up: %v", matches)
	}

	restored, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("connect restored database: %v", err)
	}
	defer restored.Close()
	var value string
	if err := restored.QueryRow("SELECT value FROM restored").Scan(&value); err != nil {
		t.Fatalf("read restored data: %v", err)
	}
	if value != "from-backup" {
		t.Fatalf("restored value = %q, want from-backup", value)
	}
}

// P0-03: بازیابی با مسیرهای سالم باید موفق شود؛ مسیر fsync پوشه در همین
// آزمون روی لینوکس اجرا و خطای آن بحرانی است.
func TestReplaceSucceedsOnHealthyPaths(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "baravar.db")
	currentSentinelDB(t, dbPath)
	srcDBPath := filepath.Join(dir, "source.db")
	seedSourceDB(t, srcDBPath)

	info, err := backup.Replace(srcDBPath, dbPath)
	if err != nil {
		t.Fatalf("healthy restore must succeed: %v", err)
	}
	if !info.IntegrityOK {
		t.Fatalf("restore info must report integrity: %+v", info)
	}
}
