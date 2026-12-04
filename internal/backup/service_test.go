package backup_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestCreateWritesSnapshotAndMetadata(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()

	svc := backup.New(db, "test-version")
	info, err := svc.Create(context.Background(), dir, "")
	if err != nil {
		t.Fatalf("cannot create backup: %v", err)
	}
	if !info.IntegrityOK {
		t.Fatal("backup must pass integrity check")
	}
	if info.Migrations == 0 {
		t.Fatal("backup must record applied migrations")
	}
	if info.SizeBytes == 0 {
		t.Fatal("backup must have non-zero size")
	}

	if _, err := os.Stat(info.Path); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}
	meta := strings.TrimSuffix(info.Path, ".db") + ".json"
	if _, err := os.Stat(meta); err != nil {
		t.Fatalf("metadata file missing (%s): %v", meta, err)
	}

	// پشتیبان دوم با همان نام، فایل موجود را بازنویسی نمی‌کند و نام یکتا می‌گیرد
	second, err := svc.Create(context.Background(), dir, filepath.Base(info.Path))
	if err != nil {
		t.Fatalf("second backup with same name failed: %v", err)
	}
	if second.Path == info.Path {
		t.Fatal("second backup must not overwrite the first one")
	}
	if _, err := os.Stat(info.Path); err != nil {
		t.Fatalf("first backup disappeared: %v", err)
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	svc := backup.New(db, "test")

	for _, name := range []string{"a.db", "b.db", "c.db"} {
		if _, err := svc.Create(context.Background(), dir, name); err != nil {
			t.Fatalf("cannot create %s: %v", name, err)
		}
	}
	removed, err := svc.Prune(dir, 2)
	if err != nil {
		t.Fatalf("prune failed: %v", err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 removed backup, got %d", removed)
	}
	list, err := svc.List(dir)
	if err != nil {
		t.Fatalf("cannot list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 backups after prune, got %d", len(list))
	}
}

func TestReplaceRestoresData(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")

	// پایگاه‌داده زنده را از فایل فعلی بساز
	if _, err := db.Exec(`ATTACH DATABASE ? AS live`, dbPath); err != nil {
		t.Fatalf("cannot attach: %v", err)
	}
	if _, err := db.Exec(`DETACH DATABASE live`); err != nil {
		t.Fatalf("cannot detach: %v", err)
	}

	svc := backup.New(db, "test")
	info, err := svc.Create(context.Background(), filepath.Join(dir, "backups"), "")
	if err != nil {
		t.Fatalf("cannot create backup: %v", err)
	}

	// تغییر داده در پایگاه‌داده اصلی
	if _, err := db.Exec(`UPDATE settings SET value = 'changed' WHERE key = 'currency'`); err != nil {
		t.Fatalf("cannot update: %v", err)
	}

	// بازیابی روی فایل زنده
	if _, err := backup.Replace(info.Path, dbPath); err != nil {
		t.Fatalf("replace failed: %v", err)
	}

	restored, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatalf("cannot open restored db: %v", err)
	}
	defer restored.Close()
	var value string
	if err := restored.QueryRow(`SELECT value FROM settings WHERE key = 'currency'`).Scan(&value); err != nil {
		t.Fatalf("cannot read restored setting: %v", err)
	}
	if value != "RIAL" {
		t.Fatalf("expected restored value RIAL, got %s", value)
	}
	var integrity string
	if err := restored.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatalf("cannot check integrity: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("restored database is not healthy: %s", integrity)
	}
}

func TestReplaceRejectsCorruptBackup(t *testing.T) {
	dir := t.TempDir()
	corrupt := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not a database at all, just text"), 0o644); err != nil {
		t.Fatalf("cannot write corrupt file: %v", err)
	}
	if _, err := backup.Replace(corrupt, filepath.Join(dir, "live.db")); err == nil {
		t.Fatal("corrupt backup must be rejected")
	}
}
