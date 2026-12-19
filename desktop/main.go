// Package main — پوسته دسکتاپ بارآور (Wails)
//
// همان سرور HTTP و همان رابط کاربری، داخل یک پنجره بومی. AssetServer مستقیماً
// handler موجود را سرو می‌کند؛ بنابراین نه پورت شبکه باز می‌شود و نه دو نسخه
// از منطق برنامه داریم.
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:web
var webAssets embed.FS

const appVersion = "0.1.0-desktop"

func main() {
	dbPath, err := databasePath()
	if err != nil {
		log.Fatalf("مسیر پایگاه‌داده: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		log.Fatalf("ساخت پوشه داده: %v", err)
	}
	if st, err := os.Lstat(filepath.Dir(dbPath)); err == nil && st.IsDir() && st.Mode().Perm() != 0o700 {
		_ = os.Chmod(filepath.Dir(dbPath), 0o700)
	}

	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		log.Fatalf("اتصال به پایگاه‌داده: %v", err)
	}
	defer db.Close()
	if st, err := os.Lstat(dbPath); err == nil && st.Mode().IsRegular() && st.Mode().Perm() != 0o600 {
		_ = os.Chmod(dbPath, 0o600)
	}

	// Migrationها روی همان پایگاه‌داده کاربر اجرا می‌شوند
	migDir, err := migrationsDir()
	if err != nil {
		log.Fatalf("پوشه Migration: %v", err)
	}
	if err := sqlite.NewMigrator(db, migDir).Up(); err != nil {
		log.Fatalf("اجرای Migration: %v", err)
	}

	// همان مقداردهی دوره مالی که در اجرای CLI انجام می‌شود؛ بدون آن
	// نصب تازه از پوسته دسکتاپ امکان ثبت سند مالی نخواهد داشت.
	if _, err := fiscal.EnsureYearPeriod(context.Background(), db, time.Now().Format("2006-01-02")); err != nil {
		log.Fatalf("آماده‌سازی دوره مالی جاری: %v", err)
	}

	// پشتیبان‌گیری خودکار در پس‌زمینه
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go backup.NewScheduler(db, appVersion, filepath.Join(filepath.Dir(dbPath), "backups")).Start(ctx)

	webFS, err := fs.Sub(webAssets, "web")
	if err != nil {
		log.Fatalf("فایل‌های رابط کاربری: %v", err)
	}
	handler := api.New(db).WithWebDirFS(webFS).Handler()

	err = wails.Run(&options.App{
		Title:     "بارآور — حسابداری و مدیریت فروشگاه",
		Width:     1280,
		Height:    820,
		MinWidth:  1024,
		MinHeight: 700,
		AssetServer: &assetserver.Options{
			Handler: handler,
		},
		OnStartup: func(ctx context.Context) {
			log.Printf("بارآور %s — پایگاه‌داده: %s", appVersion, dbPath)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطای اجرای پنجره: %v\n", err)
		os.Exit(1)
	}
}

// databasePath مسیر پایگاه‌داده کاربر را برمی‌گرداند.
// BARAVAR_DATA_DIR برای آزمون و اجرای قابل‌حمل قابل تنظیم است.
func databasePath() (string, error) {
	if dir := os.Getenv("BARAVAR_DATA_DIR"); dir != "" {
		return filepath.Join(dir, "baravar.db"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "baaravar", "data", "baravar.db"), nil
}

// migrationsDir پوشه Migrationها را کنار اجرایی یا در مخزن پیدا می‌کند.
func migrationsDir() (string, error) {
	candidates := []string{"migrations"}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "migrations"),
			filepath.Join(dir, "..", "migrations"),
			filepath.Join(dir, "..", "..", "migrations"))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("پوشه migrations یافت نشد")
}
