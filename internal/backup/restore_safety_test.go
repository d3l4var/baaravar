package backup_test

import (
	"context"
	"os"
	"path/filepath"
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
	_ = context.Background()
}
