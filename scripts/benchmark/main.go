// دستور benchmark — سنجش مقیاس R-12 (۱۰٬۰۰۰ کالا و ۵۰٬۰۰۰ سند)
//
// اجرا: go run ./scripts/benchmark -db data/bench.db
// پایگاه تازه می‌سازد، Migrationها را اجرا می‌کند، ۱۰٬۰۰۰ کالا و ۵۰٬۰۰۰ سند
// (۱۰٬۰۰۰ خرید + ۴۰٬۰۰۰ فروش نقدی) را از مسیر سرویس‌های واقعی ثبت می‌کند و
// زمان‌های کلیدی (Migration، ثبت خرید/فروش، گزارش موجودی، مصرف حافظه، حجم
// پایگاه) را چاپ می‌کند. این ابزار شاهد عددی R-12 است؛ اجرای روی دستگاه ۴GB
// همچنان یک آزمون فیزیکی جداگانه است.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
)

func main() {
	dbPath := flag.String("db", "data/bench.db", "مسیر پایگاه داده")
	products := flag.Int("products", 10000, "تعداد کالا")
	purchases := flag.Int("purchases", 10000, "تعداد اسناد خرید")
	salesCount := flag.Int("sales", 40000, "تعداد اسناد فروش")
	migDir := flag.String("migrations", "migrations", "پوشه Migrationها")
	seed := flag.Int64("seed", 20261225, "بذر تصادفی")
	flag.Parse()

	if err := run(*dbPath, *migDir, *products, *purchases, *salesCount, *seed); err != nil {
		fmt.Fprintf(os.Stderr, "خطا: %v\n", err)
		os.Exit(1)
	}
}

func run(dbPath, migDir string, productCount, purchaseCount, salesCount int, seed int64) error {
	ctx := context.Background()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(dbPath + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("پاک‌سازی پایگاه قبلی: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return fmt.Errorf("ساخت پوشه داده: %w", err)
	}

	t0 := time.Now()
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		return fmt.Errorf("اتصال: %w", err)
	}
	defer db.Close()
	absMig, err := filepath.Abs(migDir)
	if err != nil {
		return err
	}
	if err := sqlite.NewMigrator(db, absMig).Up(); err != nil {
		return fmt.Errorf("Migration: %w", err)
	}
	migrateDur := time.Since(t0)

	// دوره مالی باز
	now := time.Now().UTC().UnixMilli()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES ('fp-bench', 'دوره بنچمارک', '2026-01-01', '2026-12-31', 'open', 1, ?)`, now); err != nil {
		return fmt.Errorf("دوره مالی: %w", err)
	}
	const financialDate = "2026-06-15"

	// ۱۰٬۰۰۰ کالا با درج مستقیم (دادهٔ اولیه، نه عملیات مالی)
	tSeed := time.Now()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	productIDs := make([]string, productCount)
	for i := 0; i < productCount; i++ {
		id := fmt.Sprintf("prd-bench-%05d", i)
		productIDs[i] = id
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO products (id, sku, name, base_unit_id, cost_method, min_stock, is_active, is_service, created_at, updated_at)
			 VALUES (?, ?, ?, 'unit-piece', ?, 0, 1, 0, ?, ?)`,
			id, fmt.Sprintf("SKU-B%05d", i), fmt.Sprintf("کالای بنچمارک %d", i),
			costing.MethodMovingAverage, now, now); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("کالا %d: %w", i, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator, factor_denominator, is_active, created_at)
			 VALUES (?, ?, 'unit-piece', 1, 1, 1, 1, ?)`, fmt.Sprintf("pu-bench-%05d", i), id, now); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("واحد کالا %d: %w", i, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO contacts (id, name, contact_type, is_active, created_at, updated_at)
		 VALUES ('cnt-bench-supplier', 'تأمین‌کننده بنچمارک', 'organization', 1, ?, ?)`, now, now); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("تأمین‌کننده: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	seedDur := time.Since(tSeed)

	// خرید: یک سند برای هر کالا (۱۰ واحد) — از مسیر سرویس واقعی
	purchasingSvc := purchasing.New(db)
	purchaseLat := make([]time.Duration, 0, purchaseCount)
	tPurch := time.Now()
	for i := 0; i < purchaseCount; i++ {
		pid := productIDs[i%productCount]
		start := time.Now()
		if _, err := purchasingSvc.Post(ctx, purchasing.PurchaseRequest{
			SupplierID: "cnt-bench-supplier", FinancialDate: financialDate,
			Items: []purchasing.Item{{ProductID: pid, Quantity: 10, UnitPrice: int64(1000 + i%900)}},
		}); err != nil {
			return fmt.Errorf("خرید %d: %w", i, err)
		}
		purchaseLat = append(purchaseLat, time.Since(start))
	}
	purchaseDur := time.Since(tPurch)

	// فروش نقدی: ۴۰٬۰۰۰ سند تک‌قلمی از مسیر سرویس واقعی.
	// هر کالا فقط تا موجودی واقعی‌اش (۱۰ واحد) فروخته می‌شود؛ فروش کالای
	// تمام‌شده «بهای تمام‌شده نامشخص» می‌دهد (سند ACCOUNTING_RULES §8).
	salesSvc := sales.New(db)
	rng := rand.New(rand.NewSource(seed))
	remaining := make([]int64, productCount)
	for i := range remaining {
		remaining[i] = 10
	}
	saleLat := make([]time.Duration, 0, salesCount)
	tSales := time.Now()
	for i := 0; i < salesCount; i++ {
		idx := rng.Intn(productCount)
		for tries := 0; remaining[idx] == 0; tries++ {
			if tries >= 100 {
				return fmt.Errorf("فروش %d: موجودی همهٔ کالاها تمام شد", i)
			}
			idx = rng.Intn(productCount)
		}
		remaining[idx]--
		pid := productIDs[idx]
		start := time.Now()
		if _, err := salesSvc.Post(ctx, sales.SaleRequest{
			FinancialDate: financialDate, CashAccountID: "cash-main", PaidTotal: 1500,
			Items: []sales.Item{{ProductID: pid, Quantity: 1, UnitPrice: 1500}},
		}); err != nil {
			return fmt.Errorf("فروش %d: %w", i, err)
		}
		saleLat = append(saleLat, time.Since(start))
	}
	salesDur := time.Since(tSales)

	// گزارش‌های سنگین
	reportSvc := reporting.New(db)
	tReport := time.Now()
	stock, err := reportSvc.StockOnHand(ctx)
	if err != nil {
		return fmt.Errorf("گزارش موجودی: %w", err)
	}
	stockDur := time.Since(tReport)

	tHealth := time.Now()
	var journalCount, movementCount int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM journal_lines`).Scan(&journalCount); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_movements`).Scan(&movementCount); err != nil {
		return err
	}
	healthDur := time.Since(tHealth)

	var dbSize int64
	if st, err := os.Stat(dbPath); err == nil {
		dbSize = st.Size()
	}
	rss, hwm := memoryKB()

	fmt.Println("=== بنچمارک R-12 بارآور ===")
	fmt.Printf("کالا: %d | خرید: %d | فروش: %d | کل اسناد: %d\n",
		productCount, purchaseCount, salesCount, purchaseCount+salesCount)
	fmt.Printf("زمان Migration (شامل اتصال): %s\n", migrateDur.Round(time.Millisecond))
	fmt.Printf("درج اولیهٔ کالاها: %s\n", seedDur.Round(time.Millisecond))
	fmt.Printf("ثبت خرید: مجموع %s | میانگین %s | p50 %s | p95 %s | بیشینه %s\n",
		purchaseDur.Round(time.Millisecond), avg(purchaseLat).Round(time.Microsecond),
		percentile(purchaseLat, 50).Round(time.Microsecond), percentile(purchaseLat, 95).Round(time.Microsecond),
		maxOf(purchaseLat).Round(time.Microsecond))
	fmt.Printf("ثبت فروش: مجموع %s | میانگین %s | p50 %s | p95 %s | بیشینه %s\n",
		salesDur.Round(time.Millisecond), avg(saleLat).Round(time.Microsecond),
		percentile(saleLat, 50).Round(time.Microsecond), percentile(saleLat, 95).Round(time.Microsecond),
		maxOf(saleLat).Round(time.Microsecond))
	fmt.Printf("گزارش موجودی (%d کالا): %s\n", len(stock), stockDur.Round(time.Millisecond))
	fmt.Printf("شمارش خطوط دفتر/گردش (%d/%d): %s\n", journalCount, movementCount, healthDur.Round(time.Millisecond))
	fmt.Printf("حجم پایگاه: %.1f MB\n", float64(dbSize)/(1024*1024))
	fmt.Printf("حافظه: RSS فعلی %.1f MB | اوج %.1f MB\n", float64(rss)/1024, float64(hwm)/1024)
	return nil
}

func avg(d []time.Duration) time.Duration {
	if len(d) == 0 {
		return 0
	}
	var sum time.Duration
	for _, v := range d {
		sum += v
	}
	return sum / time.Duration(len(d))
}

func maxOf(d []time.Duration) time.Duration {
	var m time.Duration
	for _, v := range d {
		if v > m {
			m = v
		}
	}
	return m
}

func percentile(d []time.Duration, p int) time.Duration {
	if len(d) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), d...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := (len(cp) - 1) * p / 100
	return cp[idx]
}

// memoryKB خواندن VmRSS و VmHWM از /proc/self/status (لینوکس).
func memoryKB() (rss, hwm int64) {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		var v int64
		switch {
		case strings.HasPrefix(line, "VmRSS:"):
			fmt.Sscanf(line, "VmRSS: %d kB", &v)
			rss = v
		case strings.HasPrefix(line, "VmHWM:"):
			fmt.Sscanf(line, "VmHWM: %d kB", &v)
			hwm = v
		}
	}
	return rss, hwm
}
