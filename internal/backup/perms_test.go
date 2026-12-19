package backup_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	st, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("cannot stat %s: %v", path, err)
	}
	if got := st.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", path, got, want)
	}
}

// PERM-001: backup directory, snapshot and metadata are owner-only.
func TestFreshBackupPermissions(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := filepath.Join(t.TempDir(), "backups")
	info, err := backup.New(db, "test").Create(context.Background(), dir, "")
	if err != nil {
		t.Fatalf("cannot create backup: %v", err)
	}
	assertMode(t, dir, 0o700)
	assertMode(t, info.Path, 0o600)
	assertMode(t, strings.TrimSuffix(info.Path, ".db")+".json", 0o600)
}

// PERM-002: connector creates and tightens the data directory and database file.
func TestConnectorDataDirPermissions(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("cannot prepare dir: %v", err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatalf("cannot chmod dir: %v", err)
	}
	dbPath := filepath.Join(dir, "app.db")
	if err := os.WriteFile(dbPath, nil, 0o644); err != nil {
		t.Fatalf("cannot prepare db file: %v", err)
	}
	if err := os.Chmod(dbPath, 0o644); err != nil {
		t.Fatalf("cannot chmod db file: %v", err)
	}

	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()
	assertMode(t, dir, 0o700)
	assertMode(t, dbPath, 0o600)

	freshDir := filepath.Join(base, "fresh")
	freshPath := filepath.Join(freshDir, "app.db")
	fdb, err := sqlite.NewConnector(freshPath).Connect()
	if err != nil {
		t.Fatalf("cannot connect fresh: %v", err)
	}
	defer fdb.Close()
	assertMode(t, freshDir, 0o700)
	assertMode(t, freshPath, 0o600)
}

// PERM-006: a database path directly under a shared directory (e.g. /tmp) still opens.
func TestConnectorAllowsSharedParentDirectory(t *testing.T) {
	dbPath := filepath.Join(os.TempDir(), fmt.Sprintf("baaravar-perm-test-%d.db", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = os.Remove(dbPath)
		_ = os.Remove(dbPath + "-wal")
		_ = os.Remove(dbPath + "-shm")
	})
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("connect in shared directory failed: %v", err)
	}
	defer db.Close()
	assertMode(t, dbPath, 0o600)
}

func makeValidBackup(t *testing.T, db *sql.DB) string {
	t.Helper()
	info, err := backup.New(db, "test").Create(context.Background(), t.TempDir(), "")
	if err != nil {
		t.Fatalf("cannot create backup: %v", err)
	}
	return info.Path
}

// PERM-003: restore replaces the database and keeps restrictive modes.
func TestReplacePreservesRestrictiveModes(t *testing.T) {
	db := testsupport.OpenDB(t)
	backupPath := makeValidBackup(t, db)

	targetDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatalf("cannot prepare target dir: %v", err)
	}
	if err := os.Chmod(targetDir, 0o755); err != nil {
		t.Fatalf("cannot chmod target dir: %v", err)
	}
	targetPath := filepath.Join(targetDir, "baravar.db")
	oldDB, err := sqlite.NewConnector(targetPath).Connect()
	if err != nil {
		t.Fatalf("cannot prepare target db: %v", err)
	}
	if _, err := oldDB.Exec(`CREATE TABLE old_table (id INTEGER)`); err != nil {
		t.Fatalf("cannot seed target db: %v", err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatalf("cannot close target db: %v", err)
	}
	// مجوزها را عمداً باز می‌کنیم تا بازیابی آن‌ها را محدود کند.
	if err := os.Chmod(targetDir, 0o755); err != nil {
		t.Fatalf("cannot chmod target dir: %v", err)
	}
	if err := os.Chmod(targetPath, 0o644); err != nil {
		t.Fatalf("cannot chmod target db: %v", err)
	}

	if _, err := backup.Replace(backupPath, targetPath); err != nil {
		t.Fatalf("replace failed: %v", err)
	}
	assertMode(t, targetDir, 0o700)
	assertMode(t, targetPath, 0o600)
	if _, err := os.Stat(targetPath + ".restore.tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary restore file must be gone, got err=%v", err)
	}
}

// PERM-004: a failed restore leaves the previous database intact and usable.
func TestFailedRestoreLeavesPreviousDatabase(t *testing.T) {
	base := t.TempDir()
	targetPath := filepath.Join(base, "baravar.db")
	target, err := sqlite.NewConnector(targetPath).Connect()
	if err != nil {
		t.Fatalf("cannot create target db: %v", err)
	}
	if _, err := target.Exec(`CREATE TABLE marker (value TEXT)`); err != nil {
		t.Fatalf("cannot create marker table: %v", err)
	}
	if _, err := target.Exec(`INSERT INTO marker (value) VALUES ('previous')`); err != nil {
		t.Fatalf("cannot insert marker: %v", err)
	}
	if err := target.Close(); err != nil {
		t.Fatalf("cannot close target: %v", err)
	}

	corrupt := filepath.Join(base, "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("cannot write corrupt backup: %v", err)
	}
	if _, err := backup.Replace(corrupt, targetPath); err == nil {
		t.Fatal("expected corrupt backup to be rejected")
	}

	reopened, err := sqlite.NewConnector(targetPath).Connect()
	if err != nil {
		t.Fatalf("previous database must stay usable: %v", err)
	}
	defer reopened.Close()
	var value string
	if err := reopened.QueryRow(`SELECT value FROM marker`).Scan(&value); err != nil {
		t.Fatalf("previous database content lost: %v", err)
	}
	if value != "previous" {
		t.Fatalf("previous database content changed: %q", value)
	}
	if _, err := os.Stat(targetPath + ".restore.tmp"); !os.IsNotExist(err) {
		t.Fatalf("failed restore must not leave temporary file, got err=%v", err)
	}
}

// PERM-005: symlinked database or backup paths are rejected without touching targets.
func TestReplaceRejectsSymlinks(t *testing.T) {
	db := testsupport.OpenDB(t)
	backupPath := makeValidBackup(t, db)

	base := t.TempDir()
	outside := filepath.Join(base, "outside.txt")
	if err := os.WriteFile(outside, []byte("untouched"), 0o600); err != nil {
		t.Fatalf("cannot write outside file: %v", err)
	}
	linkDB := filepath.Join(base, "baravar.db")
	if err := os.Symlink(outside, linkDB); err != nil {
		t.Fatalf("cannot create symlink: %v", err)
	}
	if _, err := backup.Replace(backupPath, linkDB); err == nil {
		t.Fatal("expected symlinked database path to be rejected")
	}
	raw, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("cannot read outside file: %v", err)
	}
	if string(raw) != "untouched" {
		t.Fatalf("symlink target was modified: %q", raw)
	}

	linkBackup := filepath.Join(base, "backup.db")
	if err := os.Symlink(backupPath, linkBackup); err != nil {
		t.Fatalf("cannot create backup symlink: %v", err)
	}
	targetPath := filepath.Join(base, "target.db")
	if _, err := backup.Replace(linkBackup, targetPath); err == nil {
		t.Fatal("expected symlinked backup path to be rejected")
	}
	if _, err := os.Stat(targetPath); !os.IsNotExist(err) {
		t.Fatalf("rejected restore must not create target database, got err=%v", err)
	}
}
