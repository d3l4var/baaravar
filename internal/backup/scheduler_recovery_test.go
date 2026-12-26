package backup

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestSchedulerRecoversLastSuccessfulBackupAfterRestart(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	svc := New(db, "test")
	info, err := svc.Create(context.Background(), dir, "")
	if err != nil {
		t.Fatalf("create baseline backup: %v", err)
	}

	want := time.Now().Add(-26 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(info.Path, want, want); err != nil {
		t.Fatalf("set backup timestamp: %v", err)
	}

	scheduler := NewScheduler(db, "test", dir)
	got := scheduler.lastSuccessfulBackup()
	if got.IsZero() {
		t.Fatal("expected scheduler to recover a successful backup timestamp")
	}
	if delta := got.Sub(want); delta < -time.Second || delta > time.Second {
		t.Fatalf("recovered timestamp = %s, want approximately %s", got, want)
	}
	if time.Since(got) < 24*time.Hour {
		t.Fatalf("test setup should represent an overdue backup, got age %s", time.Since(got))
	}
}

func TestSchedulerWithoutPreviousBackupReturnsZeroTimestamp(t *testing.T) {
	db := testsupport.OpenDB(t)
	scheduler := NewScheduler(db, "test", t.TempDir())
	if got := scheduler.lastSuccessfulBackup(); !got.IsZero() {
		t.Fatalf("expected zero timestamp without backups, got %s", got)
	}
}
