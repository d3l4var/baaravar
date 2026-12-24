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
	"github.com/d3l4var/baaravar/internal/identity"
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
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		log.Fatalf("ساخت پوشه داده: %v", err)
	}

	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		log.Fatalf("اتصال به پایگاه‌داده: %v", err)
	}
	defer db.Close()

	// Migrationها روی همان پایگاه‌داده کاربر اجرا می‌شوند
	migDir, err := migrationsDir()
	if err != nil {
		log.Fatalf("پوشه Migration: %v", err)
	}
	if err := sqlite.NewMigrator(db, migDir).Up(); err != nil {
		log.Fatalf("اجرای Migration: %v", err)
	}

	// شناسهٔ نصب پس از Migrationها و پیش از سرو رابط کاربری (KEY-SPEC-BAARAVAR-ID-001 §5)
	if res, err := identity.New(db).Bootstrap(context.Background()); err != nil {
		log.Printf("هشدار: شناسهٔ نصب نامشخص است (%v)؛ فقط حسابداری محلی ادامه می‌یابد", err)
	} else if res.Created {
		log.Printf("وضعیت شناسهٔ نصب: ایجاد شد")
	} else {
		log.Printf("وضعیت شناسهٔ نصب: تأیید شد")
	}

	// نصب تازه باید پیش از نمایش رابط کاربری یک دوره مالی قابل ثبت داشته باشد.
	if p, err := fiscal.EnsureYearPeriod(context.Background(), db, time.Now().Format("2006-01-02")); err != nil {
		log.Fatalf("ساخت/بازیابی دوره مالی جاری: %v", err)
	} else {
		log.Printf("دوره مالی فعال: %s (%s تا %s)", p.Name, p.StartDate, p.EndDate)
	}

	// پشتیبان‌گیری خودکار در پس‌زمینه
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go backup.NewScheduler(db, appVersion, filepath.Join(filepath.Dir(dbPath), "backups")).Start(ctx)

	webFS, err := fs.Sub(webAssets, "web")
	if err != nil {
		log.Fatalf("فایل‌های رابط کاربری: %v", err)
	}
	handler := api.New(db).WithWebDirFS(webFS).WithBackupDir(filepath.Join(filepath.Dir(dbPath), "backups")).Handler()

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
