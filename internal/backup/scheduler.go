// Package backup — زمان‌بند پشتیبان‌گیری خودکار
//
// تنظیمات از جدول settings خوانده می‌شود:
//
//	backup/auto_enabled (bool)، backup/interval_hours (int)، backup/max_versions (int)
package backup

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"time"
)

// Scheduler پشتیبان‌گیری دوره‌ای
type Scheduler struct {
	svc *Service
	db  *sql.DB
	dir string
}

// NewScheduler ایجاد زمان‌بند
func NewScheduler(db *sql.DB, version, dir string) *Scheduler {
	if dir == "" {
		dir = DefaultDir()
	}
	return &Scheduler{svc: New(db, version), db: db, dir: dir}
}

// Config تنظیمات فعال پشتیبان‌گیری
type Config struct {
	Enabled  bool
	Interval time.Duration
	Keep     int
}

// LoadConfig تنظیمات را از پایگاه‌داده می‌خواند (پیش‌فرض: هر ۲۴ ساعت، ۷ نسخه).
func (s *Scheduler) LoadConfig(ctx context.Context) (Config, error) {
	cfg := Config{Enabled: false, Interval: 24 * time.Hour, Keep: 7}
	rows, err := s.db.QueryContext(ctx,
		`SELECT key, value FROM settings WHERE category = 'backup'`)
	if err != nil {
		return cfg, fmt.Errorf("cannot read backup settings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return cfg, fmt.Errorf("cannot scan backup setting: %w", err)
		}
		switch key {
		case "auto_enabled":
			cfg.Enabled = value == "1"
		case "interval_hours":
			if n, err := strconv.Atoi(value); err == nil && n > 0 {
				cfg.Interval = time.Duration(n) * time.Hour
			}
		case "max_versions":
			if n, err := strconv.Atoi(value); err == nil && n > 0 {
				cfg.Keep = n
			}
		}
	}
	return cfg, rows.Err()
}

// RunOnce یک پشتیبان می‌سازد و نسخه‌های قدیمی را هرس می‌کند.
func (s *Scheduler) RunOnce(ctx context.Context) (Info, error) {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return Info{}, err
	}
	info, err := s.svc.Create(ctx, s.dir, "")
	if err != nil {
		return Info{}, err
	}
	if _, err := s.svc.Prune(s.dir, cfg.Keep); err != nil {
		log.Printf("backup: prune failed: %v", err)
	}
	return info, nil
}

// Start پشتیبان‌گیری خودکار را تا پایان context اجرا می‌کند.
// تنظیمات هر دقیقه دوباره خوانده می‌شود تا تغییر «فعال/غیرفعال» و «فاصله»
// از صفحه تنظیمات بدون نیاز به راه‌اندازی مجدد اعمال شود.
func (s *Scheduler) Start(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	// Recover the last successful run from the backup directory. Keeping this
	// in process memory alone resets the 24h interval after every restart.
	lastRun := s.lastSuccessfulBackup()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg, err := s.LoadConfig(ctx)
			if err != nil {
				log.Printf("backup: cannot load config: %v", err)
				continue
			}
			if !cfg.Enabled {
				continue
			}
			if !lastRun.IsZero() && time.Since(lastRun) < cfg.Interval {
				continue
			}
			info, err := s.RunOnce(ctx)
			if err != nil {
				log.Printf("backup: automatic backup failed: %v", err)
				continue
			}
			lastRun = time.Now()
			log.Printf("backup: created %s (%d bytes)", info.Path, info.SizeBytes)
		}
	}
}

// lastSuccessfulBackup recovers the latest validated backup timestamp after a
// process restart. A missing or unreadable directory returns zero, causing an
// enabled scheduler to create a backup on its next tick.
func (s *Scheduler) lastSuccessfulBackup() time.Time {
	backups, err := s.svc.List(s.dir)
	if err != nil {
		log.Printf("backup: cannot inspect previous backups: %v", err)
		return time.Time{}
	}
	for _, item := range backups {
		if !item.IntegrityOK {
			continue
		}
		created, err := time.Parse(time.RFC3339, item.CreatedAt)
		if err == nil {
			return created
		}
	}
	return time.Time{}
}
