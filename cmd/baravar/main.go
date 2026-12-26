// Package main — نقطه ورود بارآور
//
// بارآور نرم‌افزار حسابداری و مدیریت فروشگاه تک‌کاربره است.
// معماری: Modular Monolith + Local-First (ADR-001)
package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/identity"
	"github.com/d3l4var/baaravar/internal/partner"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/reporting"
)

// version با -ldflags «-X main.version=...» در زمان بیلد قابل تنظیم است.
var version = "0.0.1-dev"

const (
	defaultDBPath = "data/baravar.db"
	migrationsDir = "migrations"
)

// dbPath مسیر دیتابیس را از --db یا BARAVAR_DATA_DIR تعیین می‌کند.
// اولویت: --db > BARAVAR_DATA_DIR/baravar.db > data/baravar.db
var dbPath = resolveDBPath()

func resolveDBPath() string {
	args := os.Args[1:]
	for i, a := range args {
		if a == "--db" && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--db="); ok {
			return v
		}
	}
	if dir := os.Getenv("BARAVAR_DATA_DIR"); dir != "" {
		return filepath.Join(dir, "baravar.db")
	}
	return defaultDBPath
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		return
	}

	cmd := os.Args[1]
	switch cmd {
	case "migrate":
		handleMigrate()
	case "serve":
		handleServe()
	case "version":
		fmt.Printf("baravar %s\n", version)
	case "health-check":
		handleHealthCheck()
	case "report":
		handleReport()
	case "lookup":
		handleLookup()
	case "period":
		handlePeriod()
	case "backup":
		handleBackup()
	case "restore":
		handleRestore()
	case "partner-credential":
		handlePartnerCredential()
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "دستور ناشناخته: %s\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

// handleMigrate مدیریت دستورات Migration
func handleMigrate() {
	if len(os.Args) < 3 {
		fmt.Println("استفاده: baravar migrate <up|status|down>")
		return
	}

	subCmd := os.Args[2]

	// اتصال به دیتابیس
	connector := sqlite.NewConnector(dbPath)
	db, err := connector.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	// مسیر Migrationها (relative به دایرکتوری اجرا یا absolute)
	migDir := migrationsDir
	if abs, err := filepath.Abs(migrationsDir); err == nil {
		migDir = abs
	}

	migrator := sqlite.NewMigrator(db, migDir)

	switch subCmd {
	case "up":
		fmt.Println("اجرای Migrationها...")
		if err := migrator.Up(); err != nil {
			fmt.Fprintf(os.Stderr, "خطا در Migration: %v\n", err)
			os.Exit(1)
		}
		// پس از Migration موفق، شناسهٔ نصب Bootstrap می‌شود (KEY-SPEC-BAARAVAR-ID-001 §5)
		// تا صدور اعتبارنامهٔ شریک و عملیات بعدی روی نصب تازه ممکن باشد.
		if res, err := identity.New(db).Bootstrap(context.Background()); err != nil {
			fmt.Fprintf(os.Stderr, "هشدار: شناسهٔ نصب نامشخص است (%v)\n", err)
		} else if res.Created {
			fmt.Println("وضعیت شناسهٔ نصب: ایجاد شد")
		} else {
			fmt.Println("وضعیت شناسهٔ نصب: تأیید شد")
		}

	case "status":
		statuses, err := migrator.Status()
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا در بررسی وضعیت: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("\nوضعیت Migrationها:")
		fmt.Println("================================")
		appliedCount := 0
		for _, s := range statuses {
			status := "❌ اجرا نشده"
			if s.Applied {
				status = "✓ اجرا شده"
				appliedCount++
			}
			fmt.Printf("  %04d %-40s %s\n", s.Version, s.Name, status)
		}
		fmt.Println("================================")
		fmt.Printf("مجموع: %d از %d اجرا شده\n", appliedCount, len(statuses))

	case "down":
		fmt.Println("[baravar] بازگردانی Migration — هنوز پیاده‌سازی نشده")

	default:
		fmt.Fprintf(os.Stderr, "دستور Migration ناشناخته: %s\n", subCmd)
		fmt.Println("دستورات مجاز: up, status, down")
		os.Exit(1)
	}
}

// checkStockLedgerInvariant ارزش انبار همه کالاها را با مانده حساب ۱۳۰۱ می‌سنجد.
func checkStockLedgerInvariant(db *sql.DB) {
	ctx := context.Background()
	rows, err := db.QueryContext(ctx, `SELECT id, cost_method FROM products WHERE is_active = 1`)
	if err != nil {
		fmt.Printf("  ✗ خواندن کالاها برای بررسی ارزش انبار: %v\n", err)
		return
	}
	type prod struct{ id, method string }
	var list []prod
	for rows.Next() {
		var p prod
		if err := rows.Scan(&p.id, &p.method); err != nil {
			rows.Close()
			fmt.Printf("  ✗ خواندن کالا: %v\n", err)
			return
		}
		list = append(list, p)
	}
	rows.Close()

	engine := costing.NewWithProvider(db, products.NewCostMethodProvider(db))
	var stockValue int64
	for _, p := range list {
		_, value, err := engine.StockValue(ctx, p.id)
		if err != nil {
			fmt.Printf("  ✗ محاسبه ارزش کالا %s: %v\n", p.id, err)
			return
		}
		stockValue += value
	}

	var ledgerValue int64
	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(debit), 0) - COALESCE(SUM(credit), 0)
		   FROM journal_lines WHERE account_code = '1301'`).Scan(&ledgerValue); err != nil {
		fmt.Printf("  ✗ خواندن مانده حساب ۱۳۰۱: %v\n", err)
		return
	}
	if stockValue == ledgerValue {
		fmt.Printf("  ✓ ارزش انبار با مانده حساب ۱۳۰۱ برابر است (%d ریال)\n", stockValue)
		return
	}
	fmt.Printf("  ✗ اختلاف ارزش انبار (%d) با حساب ۱۳۰۱ (%d) — %d ریال\n",
		stockValue, ledgerValue, stockValue-ledgerValue)
}

// handleHealthCheck بررسی سلامت سیستم
func handleHealthCheck() {
	fmt.Println("بررسی سلامت سیستم...")
	fmt.Println("================================")

	// اتصال به دیتابیس
	connector := sqlite.NewConnector(dbPath)
	db, err := connector.Connect()
	if err != nil {
		fmt.Printf("  ❌ اتصال دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()
	fmt.Println("  ✓ اتصال دیتابیس برقرار است")

	// بررسی نسخه SQLite
	var ver string
	if err := db.QueryRow("SELECT sqlite_version()").Scan(&ver); err == nil {
		fmt.Printf("  ✓ نسخه SQLite: %s\n", ver)
	}

	// بررسی PRAGMA ها
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err == nil {
		fmt.Printf("  ✓ حالت ژورنال: %s\n", mode)
	}

	var fkEnabled int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&fkEnabled); err == nil {
		if fkEnabled == 1 {
			fmt.Println("  ✓ کلید خارجی: فعال")
		} else {
			fmt.Println("  ⚠ کلید خارجی: غیرفعال")
		}
	}

	// بررسی تعداد Migrationهای اجراشده
	var migCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&migCount); err == nil {
		fmt.Printf("  ✓ Migrationهای اجراشده: %d\n", migCount)
	} else {
		fmt.Println("  ⚠ جدول schema_migrations وجود ندارد — Migration اجرا نشده")
	}

	// ارزش‌گذاری‌های معلق: مانع بستن دوره هستند و باید دیده شوند
	var pendingShortfalls, pendingValuations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM valuation_shortfalls WHERE status IN ('pending', 'partial')`).
		Scan(&pendingShortfalls); err == nil {
		if err := db.QueryRow(`SELECT COUNT(*) FROM valuation_pending WHERE status = 'pending'`).
			Scan(&pendingValuations); err == nil {
			if pendingShortfalls == 0 && pendingValuations == 0 {
				fmt.Println("  ✓ ارزش‌گذاری معلق: ندارد")
			} else {
				fmt.Printf("  ⚠ کسری معلق: %d — ارزش‌گذاری معلق: %d\n", pendingShortfalls, pendingValuations)
			}
		}
	}

	// Projection مانده صندوق‌ها باید با تراکنش‌های ثبت‌شده بخواند
	if cashMismatch, err := cash.CheckBalanceConsistency(context.Background(), db); err != nil {
		fmt.Printf("  ⚠ بررسی مانده زیرسیستم صندوق ناموفق بود: %v\n", err)
	} else if cashMismatch == 0 {
		fmt.Println("  ✓ مانده صندوق‌ها با گردش تراکنش‌ها هم‌خوان است")
	} else {
		fmt.Printf("  ⚠ مغایرت مانده صندوق با تراکنش‌ها: %d حساب\n", cashMismatch)
	}
	if ledgerMismatch, err := cash.CheckLedgerReconciliation(context.Background(), db); err != nil {
		fmt.Printf("  ⚠ بررسی تطبیق صندوق با دفتر کل ناموفق بود: %v\n", err)
	} else if ledgerMismatch == 0 {
		fmt.Println("  ✓ مانده صندوق/بانک با حساب‌های متناظر دفتر کل تطبیق دارد")
	} else {
		fmt.Printf("  ✗ مغایرت صندوق/بانک با دفتر کل: %d کد حساب\n", ledgerMismatch)
	}
	if chequeMismatch, err := cheques.CheckAllocationConsistency(context.Background(), db); err != nil {
		fmt.Printf("  ⚠ بررسی تخصیص چک‌ها ناموفق بود: %v\n", err)
	} else if chequeMismatch == 0 {
		fmt.Println("  ✓ تخصیص چک‌ها با مطالبات و پیش‌پرداخت‌ها هم‌خوان است")
	} else {
		fmt.Printf("  ✗ مغایرت تخصیص چک‌ها: %d سند\n", chequeMismatch)
	}

	// بررسی تغییرناپذیری اصلی: ارزش انبار باید با مانده حساب ۱۳۰۱ برابر باشد (R-02)
	checkStockLedgerInvariant(db)

	// بررسی سلامت Triggerها
	if migCount > 0 {
		var triggerCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='trigger'").Scan(&triggerCount); err == nil {
			fmt.Printf("  ✓ Triggerهای فعال: %d\n", triggerCount)
		}

		// بررسی توازن اسناد حسابداری
		var unbalanced int
		if err := db.QueryRow(`
			SELECT COUNT(*) FROM journal_entries je
			WHERE je.status = 'posted'
			AND (SELECT COALESCE(SUM(debit),0) FROM journal_lines WHERE journal_entry_id = je.id)
			  <> (SELECT COALESCE(SUM(credit),0) FROM journal_lines WHERE journal_entry_id = je.id)
		`).Scan(&unbalanced); err == nil {
			if unbalanced == 0 {
				fmt.Println("  ✓ تمام اسناد حسابداری متوازن هستند")
			} else {
				fmt.Printf("  ❌ تعداد سند نامتوازن: %d\n", unbalanced)
			}
		}
	}

	fmt.Println("================================")
	fmt.Println("بررسی سلامت تکمیل شد")
}

// handlePeriod مدیریت دوره مالی: فهرست، بستن و بازگشایی.
func handlePeriod() {
	if len(os.Args) < 3 {
		fmt.Println("استفاده: baravar period <list|close|reopen> [--id ID] [--reason متن] [--user نام]")
		return
	}
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()
	ctx := context.Background()

	switch os.Args[2] {
	case "list":
		rows, err := db.Query(`SELECT id, name, start_date, end_date, status FROM fiscal_periods ORDER BY start_date`)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		defer rows.Close()
		fmt.Println("دوره‌های مالی")
		fmt.Println("----------------------------------------")
		for rows.Next() {
			var id, name, start, end, status string
			if err := rows.Scan(&id, &name, &start, &end, &status); err != nil {
				fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("  %-14s %-24s %s تا %s  [%s]\n", id, name, start, end, status)
		}

	case "close":
		id := flagValue("--id", "")
		if id == "" {
			fmt.Fprintln(os.Stderr, "خطا: --id دوره الزامی است")
			os.Exit(1)
		}
		res, err := closing.New(db).Close(ctx, id, flagValue("--reason", ""), flagValue("--user", ""))
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا در بستن دوره: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("دوره %s بسته شد.\n", res.PeriodID)
		fmt.Printf("  سند اختتامیه: %s\n", res.EntryID)
		fmt.Printf("  نتیجه دوره: %s\n", rial(res.NetProfit))

	case "reopen":
		id := flagValue("--id", "")
		if id == "" {
			fmt.Fprintln(os.Stderr, "خطا: --id دوره الزامی است")
			os.Exit(1)
		}
		if err := closing.New(db).Reopen(ctx, id, flagValue("--reason", ""), flagValue("--user", "")); err != nil {
			fmt.Fprintf(os.Stderr, "خطا در بازگشایی: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("دوره %s بازگشایی شد.\n", id)

	default:
		fmt.Fprintf(os.Stderr, "زیردستور ناشناخته: %s\n", os.Args[2])
		os.Exit(1)
	}
}

// handleLookup کالای متناظر با بارکد را چاپ می‌کند (آزمون دود بارکدخوان).
func handleLookup() {
	if len(os.Args) < 3 {
		fmt.Println("استفاده: baravar lookup <barcode>")
		return
	}
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	m, err := products.New(db).LookupByBarcode(context.Background(), os.Args[2])
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("کالا: %s (%s)\n", m.Name, m.SKU)
	fmt.Printf("واحد: %s — ضریب: %d/%d\n", m.UnitName, m.FactorNumerator, m.FactorDenominator)
	if m.HasPrice {
		fmt.Printf("قیمت فروش جاری: %s\n", rial(m.SalePrice))
	} else {
		fmt.Println("قیمت فروش ثبت نشده است")
	}
}

// handleServe سرور API محلی را اجرا می‌کند.
func handleServe() {
	port := flagValue("--port", "8080")
	host := flagValue("--host", "127.0.0.1")
	connector := sqlite.NewConnector(dbPath)
	db, err := connector.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := writeLockFile(); err != nil {
		fmt.Fprintf(os.Stderr, "هشدار: نوشتن فایل قفل ناموفق بود: %v\n", err)
	}
	defer removeLockFile()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Migrationها و سپس Bootstrap شناسهٔ نصب: پس از موفقیت Migrationها و پیش از
	// شنود HTTP (KEY-SPEC-BAARAVAR-ID-001 §5). در صورت خطای شناسه، حسابداری
	// محلی ادامه می‌یابد ولی هیچ سطح شریکی نباید باز شود (fail-closed).
	migDir, err := filepath.Abs(migrationsDir)
	if err != nil {
		migDir = migrationsDir
	}
	if err := sqlite.NewMigrator(db, migDir).Up(); err != nil {
		fmt.Fprintf(os.Stderr, "خطا در Migration: %v\n", err)
		os.Exit(1)
	}
	if res, err := identity.New(db).Bootstrap(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "هشدار: شناسهٔ نصب نامشخص است (%v)؛ فقط حسابداری محلی ادامه می‌یابد.\n", err)
	} else if res.Created {
		fmt.Println("وضعیت شناسهٔ نصب: ایجاد شد")
	} else {
		fmt.Println("وضعیت شناسهٔ نصب: تأیید شد")
	}

	// نصب تازه هیچ دوره مالی ندارد و بدون آن هیچ سندی ثبت نمی‌شود؛ دوره سال
	// جاری (شمسی) در صورت نبود، خودکار ساخته می‌شود.
	if p, err := fiscal.EnsureYearPeriod(ctx, db, time.Now().Format("2006-01-02")); err != nil {
		fmt.Fprintf(os.Stderr, "هشدار: ساخت دوره مالی ناموفق بود: %v\n", err)
	} else {
		fmt.Printf("دوره مالی فعال: %s (%s تا %s)\n", p.Name, p.StartDate, p.EndDate)
	}

	// همهٔ مسیرهای پشتیبان‌گیری (خودکار، دستی و API) کنار دیتابیس قرار می‌گیرند.
	backupDir := filepath.Join(filepath.Dir(dbPath), "backups")
	go backup.NewScheduler(db, version, backupDir).Start(ctx)

	webDir := flagValue("--web", "frontend/dist")

	// Network binding is disabled unless bearer authentication and TLS are
	// configured. publicHost is the exact Host header accepted by the guard.
	token := flagValue("--token", os.Getenv("BARAVAR_TOKEN"))
	tlsCert := flagValue("--tls-cert", "")
	tlsKey := flagValue("--tls-key", "")
	publicHost := flagValue("--public-host", "")
	ip := net.ParseIP(host)
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	if (tlsCert == "") != (tlsKey == "") {
		fmt.Fprintln(os.Stderr, "خطا: --tls-cert و --tls-key باید با هم تنظیم شوند.")
		os.Exit(1)
	}
	if !loopback {
		if len(token) < 32 || tlsCert == "" || tlsKey == "" || publicHost == "" {
			fmt.Fprintln(os.Stderr,
				"خطا: دسترسی شبکه فقط با توکن حداقل ۳۲ نویسه‌ای، TLS و --public-host مجاز است.\n"+
					"نمونه: baravar serve --host 0.0.0.0 --public-host accounting.example --token <secret> --tls-cert server.crt --tls-key server.key")
			os.Exit(1)
		}
	}
	allowedHost := ""
	if !loopback {
		allowedHost = publicHost
	}
	server := api.New(db).WithWebDir(webDir).WithBackupDir(backupDir).
		WithToken(token).WithLocalBrowserBoundary(allowedHost, !loopback)
	addr := net.JoinHostPort(host, port)
	if tlsCert != "" {
		fmt.Printf("بارآور — سرور API امن روی https://%s:%s (رابط کاربری: %s)\n", publicHostOrLoopback(publicHost, host), port, webDir)
		if err := server.ListenAndServeTLS(ctx, addr, tlsCert, tlsKey); err != nil {
			fmt.Fprintf(os.Stderr, "خطای سرور TLS: %v\n", err)
			os.Exit(1)
		}
		return
	}
	fmt.Printf("بارآور — سرور API محلی روی http://%s:%s (رابط کاربری: %s)\n", host, port, webDir)
	if err := server.ListenAndServe(ctx, addr); err != nil {
		fmt.Fprintf(os.Stderr, "خطای سرور: %v\n", err)
		os.Exit(1)
	}
}

func publicHostOrLoopback(publicHost, bindHost string) string {
	if publicHost != "" {
		return publicHost
	}
	return bindHost
}

// handleReport گزارش‌های مالی و انبار را روی خروجی استاندارد چاپ می‌کند.
func handleReport() {
	if len(os.Args) < 3 {
		fmt.Println("استفاده: baravar report <pnl|trial-balance|balance-sheet|stock|low-stock|sales|product-sales> [--from YYYY-MM-DD] [--to YYYY-MM-DD]")
		return
	}

	connector := sqlite.NewConnector(dbPath)
	db, err := connector.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	rep := reporting.New(db)
	ctx := context.Background()
	from, to := flagValue("--from", ""), flagValue("--to", "")
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}

	switch os.Args[2] {
	case "pnl":
		p, err := rep.ProfitAndLoss(ctx, from, to)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("صورت سود و زیان (%s تا %s)\n", p.From, p.To)
		fmt.Println("----------------------------------------")
		fmt.Printf("  درآمد فروش        %s\n", rial(p.Revenue))
		fmt.Printf("  برگشت از فروش     %s\n", rial(p.SalesReturns))
		fmt.Printf("  تخفیف فروش        %s\n", rial(p.SalesDiscounts))
		fmt.Printf("  درآمد خالص        %s\n", rial(p.NetRevenue))
		fmt.Printf("  بهای تمام‌شده      %s\n", rial(p.COGS))
		fmt.Printf("  سود ناخالص        %s\n", rial(p.GrossProfit))
		if p.HasProvisional {
			fmt.Printf("  ⚠ بهای موقت حل‌نشده: %s\n", rial(p.ProvisionalCost))
		}

	case "trial-balance":
		rows, err := rep.TrialBalance(ctx, to)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("تراز آزمایشی")
		fmt.Println("----------------------------------------")
		var debit, credit int64
		for _, r := range rows {
			debit += r.Debit
			credit += r.Credit
			fmt.Printf("  %s %-32s بدهکار %s  بستانکار %s\n", r.Code, r.Name, rial(r.Debit), rial(r.Credit))
		}
		fmt.Println("----------------------------------------")
		fmt.Printf("  جمع بدهکار: %s   جمع بستانکار: %s\n", rial(debit), rial(credit))
		if debit == credit {
			fmt.Println("  ✓ تراز است")
		} else {
			fmt.Println("  ❌ تراز نیست")
		}

	case "stock":
		rows, err := rep.StockOnHand(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("موجودی کالاها")
		fmt.Println("----------------------------------------")
		for _, r := range rows {
			mark := ""
			if r.BelowMin {
				mark = " ⚠ زیر حداقل"
			}
			fmt.Printf("  %-12s %-24s مقدار %6d  ارزش %s%s\n", r.SKU, r.Name, r.Quantity, rial(r.Value), mark)
		}

	case "low-stock":
		rows, err := rep.LowStock(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("هشدار کاهش موجودی")
		fmt.Println("----------------------------------------")
		if len(rows) == 0 {
			fmt.Println("  هیچ کالایی زیر حداقل موجودی نیست")
		}
		for _, r := range rows {
			fmt.Printf("  %-12s %-24s موجودی %d (حداقل %d)\n", r.SKU, r.Name, r.Quantity, r.MinStock)
		}

	case "product-sales":
		rows, err := rep.SalesByProduct(ctx, from, to)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("فروش خالص به تفکیک کالا")
		fmt.Println("----------------------------------------")
		for _, r := range rows {
			flag := ""
			if r.Provisional {
				flag = "  [بهای موقت]"
			} else if r.Adjusted {
				flag = "  [تعدیل‌شده]"
			}
			fmt.Printf("  %-14s %-28s تعداد %5d  خالص %s  سود %s%s\n",
				r.SKU, r.Name, r.QuantitySold, rial(r.NetRevenue), rial(r.GrossProfit), flag)
		}

	case "balance-sheet":
		bs, err := rep.BalanceSheet(ctx, to)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("ترازنامه تا %s\n", bs.AsOf)
		fmt.Println("========================================")
		fmt.Println("دارایی‌ها:")
		for _, l := range bs.Assets {
			fmt.Printf("  %-6s %-28s %s\n", l.Code, l.Name, rial(l.Amount))
		}
		fmt.Printf("  جمع دارایی‌ها: %s\n\n", rial(bs.TotalAssets))
		fmt.Println("بدهی‌ها:")
		for _, l := range bs.Liabilities {
			fmt.Printf("  %-6s %-28s %s\n", l.Code, l.Name, rial(l.Amount))
		}
		fmt.Printf("  جمع بدهی‌ها: %s\n\n", rial(bs.TotalLiabilities))
		fmt.Println("حقوق مالکانه:")
		for _, l := range bs.Equity {
			fmt.Printf("  %-6s %-28s %s\n", l.Code, l.Name, rial(l.Amount))
		}
		fmt.Printf("  سود دوره جاری: %s\n", rial(bs.CurrentProfit))
		fmt.Printf("  جمع حقوق مالکانه: %s\n\n", rial(bs.TotalEquity+bs.CurrentProfit))
		if bs.Balanced {
			fmt.Println("✓ ترازنامه متوازن است")
		} else {
			fmt.Println("✗ ترازنامه متوازن نیست")
		}

	case "sales":
		rows, err := rep.DailySales(ctx, from, to)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("فروش روزانه")
		fmt.Println("----------------------------------------")
		for _, d := range rows {
			fmt.Printf("  %s  تعداد %4d  مبلغ %s\n", d.Date, d.Count, rial(d.Total))
		}

	default:
		fmt.Fprintf(os.Stderr, "گزارش ناشناخته: %s\n", os.Args[2])
		os.Exit(1)
	}
}

// lockFilePath مسیر فایل قفل اجرای سرور
func lockFilePath() string { return filepath.Join(filepath.Dir(dbPath), "baravar.lock") }

// writeLockFile نشانه اجرای سرور را می‌نویسد.
func writeLockFile() error {
	path := lockFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o600)
}

// removeLockFile نشانه اجرا را پاک می‌کند.
func removeLockFile() { _ = os.Remove(lockFilePath()) }

// serverRunning بررسی می‌کند آیا نمونه‌ای از سرور در حال اجراست.
func serverRunning() bool {
	payload, err := os.ReadFile(lockFilePath())
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(payload)))
	if err != nil || pid <= 0 {
		return false
	}
	// سیگنال صفر فقط وجود پروسه را بررسی می‌کند
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// handleBackup پشتیبان اتمیک می‌سازد و نسخه‌های قدیمی را هرس می‌کند.
func handleBackup() {
	ctx := context.Background()
	connector := sqlite.NewConnector(dbPath)
	db, err := connector.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	dir := flagValue("--dir", filepath.Join(filepath.Dir(dbPath), "backups"))
	name := ""
	outputPath := flagValue("--output", "")
	if outputPath != "" {
		dir = filepath.Dir(outputPath)
		name = filepath.Base(outputPath)
	}

	svc := backup.New(db, version)
	info, err := svc.Create(ctx, dir, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در پشتیبان‌گیری: %v\n", err)
		os.Exit(1)
	}
	keep := 7
	if v := flagValue("--keep", ""); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			keep = n
		}
	}
	// An explicit --output path must never trigger deletion of unrelated .db files.
	removed := 0
	if outputPath == "" {
		removed, err = svc.Prune(dir, keep)
		if err != nil {
			fmt.Fprintf(os.Stderr, "هشدار در هرس پشتیبان‌های قدیمی: %v\n", err)
		}
	}

	fmt.Printf("پشتیبان ساخته شد: %s\n", info.Path)
	fmt.Printf("  حجم: %s — Migration: %d — سلامت: %v\n", humanSize(info.SizeBytes), info.Migrations, info.IntegrityOK)
	if removed > 0 {
		fmt.Printf("  نسخه‌های قدیمی حذف‌شده: %d\n", removed)
	}
}

// handleRestore پشتیبان را جایگزین پایگاه‌داده جاری می‌کند.
func handleRestore() {
	ctx := context.Background()
	input := flagValue("--input", "")
	if input == "" {
		fmt.Fprintln(os.Stderr, "مسیر پشتیبان لازم است: baravar restore --input <file>")
		os.Exit(1)
	}
	if serverRunning() {
		fmt.Fprintln(os.Stderr, "برنامه در حال اجراست؛ ابتدا آن را ببندید (Ctrl+C) و سپس بازیابی کنید.")
		os.Exit(1)
	}

	connector := sqlite.NewConnector(dbPath)
	db, err := connector.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	svc := backup.New(db, version)
	// پشتیبان احتیاطی از وضعیت فعلی، سپس بستن اتصال و جایگزینی فایل
	safety, err := svc.CreateSafety(ctx, dbPath)
	if err != nil {
		db.Close()
		fmt.Fprintf(os.Stderr, "خطا در پشتیبان احتیاطی: %v\n", err)
		os.Exit(1)
	}
	db.Close()
	if safety != "" {
		fmt.Printf("پشتیبان احتیاطی: %s\n", safety)
	}
	info, err := backup.Replace(input, dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در بازیابی: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("بازیابی انجام شد از: %s\n", info.Path)
	fmt.Printf("  Migration پشتیبان: %d — سلامت: %v\n", info.Migrations, info.IntegrityOK)

	// پس از بازیابی، Migrationهای جدید (در صورت وجود) اجرا می‌شوند
	migrateConnector := sqlite.NewConnector(dbPath)
	mdb, err := migrateConnector.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال پس از بازیابی: %v\n", err)
		os.Exit(1)
	}
	defer mdb.Close()
	migDir := migrationsDir
	if abs, err := filepath.Abs(migrationsDir); err == nil {
		migDir = abs
	}
	if err := sqlite.NewMigrator(mdb, migDir).Up(); err != nil {
		fmt.Fprintf(os.Stderr, "خطا در Migration پس از بازیابی: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Migrationها به‌روز شدند؛ بررسی سلامت را اجرا کنید: baravar health-check")
}

func humanSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// handlePartnerCredential مدیریت اعتبارنامه‌های شریک (قرارداد Snapshot v0.2 §7).
//
//	baravar partner-credential issue  --integration <id> [--scopes catalog:read,price:read]
//	baravar partner-credential rotate --id <credential-id>
//	baravar partner-credential revoke --id <credential-id>
//
// توکن فقط در لحظهٔ صدور/چرخش یک‌بار روی خروجی چاپ می‌شود و در پایگاه‌داده فقط
// هش آن می‌ماند؛ هرگز در لاگ نوشته نمی‌شود.
func handlePartnerCredential() {
	if len(os.Args) < 3 {
		fmt.Println("استفاده: baravar partner-credential <issue|rotate|revoke> [flags]")
		return
	}
	connector := sqlite.NewConnector(dbPath)
	db, err := connector.Connect()
	if err != nil {
		fmt.Fprintf(os.Stderr, "خطا در اتصال به دیتابیس: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	svc := partner.New(db)
	ctx := context.Background()

	switch os.Args[2] {
	case "issue":
		integration := flagValue("--integration", "")
		scopes := strings.Split(flagValue("--scopes", partner.ScopeCatalogRead+","+partner.ScopePriceRead), ",")
		cred, token, err := svc.IssueCredential(ctx, integration, scopes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("اعتبارنامهٔ شریک ساخته شد\n  شناسه: %s\n  یکپارچگی: %s\n  scopeها: %s\n  توکن (فقط همین یک‌بار نمایش داده می‌شود): %s\n",
			cred.ID, cred.IntegrationID, cred.Scopes, token)
	case "rotate":
		id := flagValue("--id", "")
		token, err := svc.RotateCredential(ctx, id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("اعتبارنامه %s چرخش یافت\n  توکن جدید (فقط همین یک‌بار نمایش داده می‌شود): %s\n", id, token)
	case "revoke":
		id := flagValue("--id", "")
		if err := svc.RevokeCredential(ctx, id); err != nil {
			fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("اعتبارنامه %s ابطال شد\n", id)
	default:
		fmt.Fprintln(os.Stderr, "زیردستور ناشناخته؛ استفاده: issue | rotate | revoke")
		os.Exit(1)
	}
}

// flagValue مقدار یک فلگ ساده (--name value) را برمی‌گرداند.
func flagValue(name, def string) string {
	for i, a := range os.Args {
		if a == name && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
		if len(a) > len(name)+1 && a[:len(name)+1] == name+"=" {
			return a[len(name)+1:]
		}
	}
	return def
}

// rial قالب‌بندی مبلغ ریالی با جداکننده هزارگان.
func rial(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := fmt.Sprintf("%d", v)
	var out []rune
	for i, c := range []rune(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, '٬')
		}
		out = append(out, c)
	}
	res := string(out)
	if neg {
		res = "-" + res
	}
	return res + " ریال"
}

func printUsage() {
	fmt.Println(`بارآور — نرم‌افزار حسابداری و مدیریت فروشگاه

استفاده:
  baravar <command> [flags]

دستورات:
  migrate       اجرای Migration پایگاه داده (up, status, down)
  serve         اجرای سرور API
  partner-credential  مدیریت اعتبارنامهٔ شریک سطح /partner/v1 (issue, rotate, revoke)
  backup        پشتیبان‌گیری از دیتابیس
  restore       بازیابی از پشتیبان
  health-check  بررسی سلامت سیستم
  version       نمایش نسخه
  help          نمایش این راهنما

مثال:
  baravar migrate up
  baravar migrate status
  baravar health-check
  baravar serve --port 8080`)
}
