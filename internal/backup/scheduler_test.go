package backup_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestSchedulerLoadConfigDefaults(t *testing.T) {
	db := testsupport.OpenDB(t)
	s := backup.NewScheduler(db, "test", t.TempDir())

	cfg, err := s.LoadConfig(context.Background())
	if err != nil {
		t.Fatalf("cannot load config: %v", err)
	}
	if !cfg.Enabled {
		t.Fatal("backup must be enabled by seeded settings")
	}
	if cfg.Keep != 7 {
		t.Fatalf("expected keep 7, got %d", cfg.Keep)
	}
	if cfg.Interval.Hours() != 24 {
		t.Fatalf("expected 24h interval, got %s", cfg.Interval)
	}
}

func TestSchedulerRunOnceCreatesAndPrunes(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	s := backup.NewScheduler(db, "test", dir)

	// max_versions را ۲ کن تا هرس قابل مشاهده باشد
	if _, err := db.Exec(`UPDATE settings SET value = '2' WHERE category = 'backup' AND key = 'max_versions'`); err != nil {
		t.Fatalf("cannot update settings: %v", err)
	}

	for i := 0; i < 3; i++ {
		if _, err := s.RunOnce(context.Background()); err != nil {
			t.Fatalf("run %d failed: %v", i, err)
		}
	}

	list, err := backup.New(db, "test").List(dir)
	if err != nil {
		t.Fatalf("cannot list backups: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 backups after prune, got %d", len(list))
	}
}
