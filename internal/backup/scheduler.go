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
// اگر پشتیبان‌گیری غیرفعال باشد، کاری انجام نمی‌شود.
func (s *Scheduler) Start(ctx context.Context) {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		log.Printf("backup: cannot load config: %v", err)
		return
	}
	if !cfg.Enabled {
		log.Printf("backup: automatic backup disabled")
		return
	}
	log.Printf("backup: automatic backup every %s (keep %d)", cfg.Interval, cfg.Keep)

	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			info, err := s.RunOnce(ctx)
			if err != nil {
				log.Printf("backup: automatic backup failed: %v", err)
				continue
			}
			log.Printf("backup: created %s (%d bytes)", info.Path, info.SizeBytes)
		}
	}
}
