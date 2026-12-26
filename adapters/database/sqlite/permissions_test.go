package sqlite

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestConnectorCreatesPrivateDatabaseFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced by os.Chmod on Windows")
	}
	dir := filepath.Join(t.TempDir(), "private-data")
	dbPath := filepath.Join(dir, "baravar.db")
	db, err := NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer db.Close()

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat data directory: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("data directory permissions = %04o, want 0700", got)
	}
	fileInfo, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat database: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("database permissions = %04o, want 0600", got)
	}
}
