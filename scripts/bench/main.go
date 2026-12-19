// دستور bench — بنچمارک محلی بارآور با حجم دادهٔ واقعی
//
// اجرا از ریشهٔ مخزن:
//
//	go run ./scripts/bench --db /tmp/bench.db --products 10000 --sales 50000
//
// این ابزار داده را از مسیر سرویس‌های واقعی می‌سازد تا ناوردهای حسابداری حفظ
// شوند، سپس زمان راه‌اندازی، جست‌وجو، ثبت فروش، گزارش‌ها و بررسی سلامت را
// اندازه می‌گیرد و خروجی JSON می‌دهد.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
)

const financialDate = "2026-06-15"

type latency struct {
	Count int   `json:"count"`
	P50Ms int64 `json:"p50Ms"`
	P95Ms int64 `json:"p95Ms"`
	MaxMs int64 `json:"maxMs"`
}

type report struct {
	Products       int                `json:"products"`
	Sales          int                `json:"sales"`
	DBBytes        int64              `json:"dbBytes"`
	StartupMs      int64              `json:"startupMs"`
	SeedSeconds    float64            `json:"seedSeconds"`
	Latencies      map[string]latency `json:"latencies"`
	HealthMs       int64              `json:"healthMs"`
	HealthOK       bool               `json:"healthOK"`
	HealthProblems []string           `json:"healthProblems,omitempty"`
}

func main() {
	dbPath := flag.String("db", "/tmp/baaravar-bench.db", "مسیر پایگاه‌داده بنچمارک")
	productCount := flag.Int("products", 10000, "تعداد کالاها")
	saleCount := flag.Int("sales", 50000, "تعداد اسناد فروش")
	outPath := flag.String("out", "", "مسیر خروجی JSON (اختیاری)")
	flag.Parse()

	ctx := context.Background()
	seedStart := time.Now()
	db, err := sqlite.NewConnector(*dbPath).Connect()
	if err != nil {
		fail("اتصال", err)
	}
	defer db.Close()
	if err := sqlite.NewMigrator(db, "migrations").Up(); err != nil {
		fail("Migration", err)
	}
	if _, err := fiscal.EnsureYearPeriod(ctx, db, financialDate); err != nil {
		fail("دوره مالی", err)
	}

	existingProducts := count(db, `SELECT COUNT(*) FROM products`)
	existingSales := count(db, `SELECT COUNT(*) FROM sales`)
	if existingProducts < *productCount || existingSales < *saleCount {
		if err := seed(ctx, db, *productCount, *saleCount, existingProducts, existingSales); err != nil {
			fail("ساخت داده", err)
		}
	}
	seedSeconds := time.Since(seedStart).Seconds()

	res := report{
		Products:    count(db, `SELECT COUNT(*) FROM products`),
		Sales:       count(db, `SELECT COUNT(*) FROM sales`),
		SeedSeconds: seedSeconds,
		Latencies:   map[string]latency{},
	}
	if st, err := os.Stat(*dbPath); err == nil {
		res.DBBytes = st.Size()
	}

	// راه‌اندازی: اتصال + Migration + تضمین دوره مالی
	startupStart := time.Now()
	sdb, err := sqlite.NewConnector(*dbPath).Connect()
	if err != nil {
		fail("اتصال راه‌اندازی", err)
	}
	if err := sqlite.NewMigrator(sdb, "migrations").Up(); err != nil {
		fail("Migration راه‌اندازی", err)
	}
	if _, err := fiscal.EnsureYearPeriod(ctx, sdb, financialDate); err != nil {
		fail("دوره مالی راه‌اندازی", err)
	}
	res.StartupMs = time.Since(startupStart).Milliseconds()
	_ = sdb.Close()

	prodSvc := products.New(db)
	saleSvc := sales.New(db)
	repSvc := reporting.New(db)

	var barcode string
	if err := db.QueryRow(`SELECT barcode FROM product_barcodes ORDER BY barcode LIMIT 1`).Scan(&barcode); err != nil {
		fail("خواندن بارکد", err)
	}
	// کالای اول برای آزمون ثبت فروش رزرو می‌شود تا در ساخت داده فروخته نشود و
	// موجودی کافی برای نمونه‌های بنچمارک داشته باشد.
	var sampleProduct string
	if err := db.QueryRow(`SELECT id FROM products ORDER BY id LIMIT 1`).Scan(&sampleProduct); err != nil {
		fail("خواندن کالا", err)
	}

	res.Latencies["productSearch"] = measure(200, func(i int) error {
		_, err := prodSvc.Search(ctx, fmt.Sprintf("آزمایشی %d", i%1000), 20)
		return err
	})
	res.Latencies["barcodeLookup"] = measure(200, func(int) error {
		_, err := prodSvc.LookupByBarcode(ctx, barcode)
		return err
	})
	res.Latencies["salePost"] = measure(100, func(i int) error {
		_, err := saleSvc.Post(ctx, sales.SaleRequest{
			FinancialDate: financialDate,
			Items:         []sales.Item{{ProductID: sampleProduct, Quantity: 1, UnitPrice: 100000}},
			PaidTotal:     100000,
		})
		return err
	})
	res.Latencies["salesList"] = measure(50, func(int) error {
		_, err := saleSvc.List(ctx, "", "", "", false, 100)
		return err
	})
	res.Latencies["pnl"] = measure(30, func(int) error {
		_, err := repSvc.ProfitAndLoss(ctx, "2026-01-01", "2026-12-31")
		return err
	})
	res.Latencies["balanceSheet"] = measure(30, func(int) error {
		_, err := repSvc.BalanceSheet(ctx, "2026-12-31")
		return err
	})
	res.Latencies["stockOnHand"] = measure(20, func(int) error {
		_, err := repSvc.StockOnHand(ctx)
		return err
	})
	res.Latencies["dailySales"] = measure(30, func(int) error {
		_, err := repSvc.DailySales(ctx, "2026-01-01", "2026-12-31")
		return err
	})
	res.Latencies["salesByProduct"] = measure(20, func(int) error {
		_, err := repSvc.SalesByProduct(ctx, "2026-01-01", "2026-12-31")
		return err
	})
	res.Latencies["trialBalance"] = measure(30, func(int) error {
		_, err := repSvc.TrialBalance(ctx, "2026-12-31")
		return err
	})
	res.Latencies["purchaseSuggestions"] = measure(20, func(int) error {
		_, err := repSvc.PurchaseSuggestions(ctx)
		return err
	})

	healthStart := time.Now()
	problems := healthCheck(db)
	res.HealthMs = time.Since(healthStart).Milliseconds()
	res.HealthOK = len(problems) == 0
	res.HealthProblems = problems

	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(out))
	if *outPath != "" {
		if err := os.WriteFile(*outPath, out, 0o644); err != nil {
			fail("نوشتن خروجی", err)
		}
	}
}

func seed(ctx context.Context, db *sql.DB, productCount, saleCount, haveProducts, haveSales int) error {
	now := time.Now().UTC().UnixMilli()
	var unitID string
	if err := db.QueryRow(`SELECT id FROM units WHERE is_active = 1 ORDER BY id LIMIT 1`).Scan(&unitID); err != nil {
		return fmt.Errorf("cannot read base unit: %w", err)
	}
	var supplierID, customerID string
	_ = db.QueryRow(`SELECT contact_id FROM contact_roles WHERE role_type = 'supplier' LIMIT 1`).Scan(&supplierID)
	if supplierID == "" {
		supplierID = ids.New("sup")
		if _, err := db.Exec(`INSERT INTO contacts (id, name, contact_type, is_active, created_at, updated_at)
			VALUES (?, 'تأمین‌کننده بنچمارک', 'organization', 1, ?, ?)`, supplierID, now, now); err != nil {
			return err
		}
		if _, err := db.Exec(`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
			VALUES (?, ?, 'supplier', 1, ?)`, ids.New("cr"), supplierID, now); err != nil {
			return err
		}
	}
	_ = db.QueryRow(`SELECT contact_id FROM contact_roles WHERE role_type = 'customer' LIMIT 1`).Scan(&customerID)
	if customerID == "" {
		customerID = ids.New("cus")
		if _, err := db.Exec(`INSERT INTO contacts (id, name, contact_type, is_active, created_at, updated_at)
			VALUES (?, 'مشتری بنچمارک', 'individual', 1, ?, ?)`, customerID, now, now); err != nil {
			return err
		}
		if _, err := db.Exec(`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
			VALUES (?, ?, 'customer', 1, ?)`, ids.New("cr"), customerID, now); err != nil {
			return err
		}
	}

	prodSvc := products.New(db)
	productIDs := make([]string, 0, productCount)
	rows, err := db.Query(`SELECT id FROM products ORDER BY id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		productIDs = append(productIDs, id)
	}
	rows.Close()

	startProducts := time.Now()
	for i := haveProducts; i < productCount; i++ {
		p, err := prodSvc.Create(ctx, products.CreateRequest{
			SKU:        fmt.Sprintf("SKU-B%06d", i),
			Name:       fmt.Sprintf("کالای آزمایشی %d", i),
			BaseUnitID: unitID,
			CostMethod: "moving_average",
			MinStock:   5,
			Barcodes:   []products.BarcodeInput{{Barcode: ean13(i), Type: "ean13"}},
			SalePrice:  100000,
		})
		if err != nil {
			return fmt.Errorf("product %d: %w", i, err)
		}
		productIDs = append(productIDs, p.ID)
	}
	fmt.Fprintf(os.Stderr, "products seeded in %s (%d total)\n", time.Since(startProducts).Round(time.Millisecond), len(productIDs))

	// موجودی اولیه: یک سند خرید برای همهٔ کالاها
	if haveSales == 0 {
		items := make([]purchasing.Item, 0, len(productIDs))
		for _, id := range productIDs {
			items = append(items, purchasing.Item{ProductID: id, Quantity: 1000, UnitPrice: 80000})
		}
		start := time.Now()
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID:    supplierID,
			FinancialDate: financialDate,
			Items:         items,
		}); err != nil {
			return fmt.Errorf("seed purchase: %w", err)
		}
		fmt.Fprintf(os.Stderr, "stock seeded in %s\n", time.Since(start).Round(time.Millisecond))
	}

	saleSvc := sales.New(db)
	startSales := time.Now()
	for i := haveSales; i < saleCount; i++ {
		// کالای رزروشده (index 0) در ساخت داده فروخته نمی‌شود.
		idx := 1 + i%(len(productIDs)-1)
		if len(productIDs) == 1 {
			idx = 0
		}
		productID := productIDs[idx]
		if _, err := saleSvc.Post(ctx, sales.SaleRequest{
			FinancialDate: financialDate,
			Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
			PaidTotal:     100000,
		}); err != nil {
			return fmt.Errorf("sale %d: %w", i, err)
		}
	}
	fmt.Fprintf(os.Stderr, "sales seeded in %s (%d total)\n", time.Since(startSales).Round(time.Millisecond), saleCount)
	return nil
}

func measure(n int, fn func(i int) error) latency {
	samples := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		if err := fn(i); err != nil {
			fail("اندازه‌گیری", err)
		}
		samples = append(samples, time.Since(start).Microseconds())
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	pick := func(p float64) int64 {
		idx := int(float64(len(samples)-1) * p)
		return samples[idx] / 1000
	}
	return latency{Count: n, P50Ms: pick(0.50), P95Ms: pick(0.95), MaxMs: samples[len(samples)-1] / 1000}
}

// healthCheck همان بررسی‌های اصلی health-check را روی یک اتصال اجرا می‌کند.
func healthCheck(db *sql.DB) []string {
	var problems []string
	var unbalanced int
	if err := db.QueryRow(`SELECT COUNT(*) FROM journal_entries je WHERE je.status = 'posted'
		AND (SELECT COALESCE(SUM(debit),0) FROM journal_lines WHERE journal_entry_id = je.id)
		  <> (SELECT COALESCE(SUM(credit),0) FROM journal_lines WHERE journal_entry_id = je.id)`).Scan(&unbalanced); err == nil && unbalanced > 0 {
		problems = append(problems, fmt.Sprintf("unbalanced journal entries: %d", unbalanced))
	}
	var stockMismatch int
	if err := db.QueryRow(`SELECT COUNT(*) FROM (
		SELECT p.id,
		       COALESCE((SELECT SUM(quantity_remaining) FROM cost_layers cl WHERE cl.product_id = p.id), 0) AS layer_qty,
		       COALESCE((SELECT quantity_total FROM moving_average_values m WHERE m.product_id = p.id), 0) AS ma_qty
		  FROM products p
		 WHERE p.cost_method = 'fifo' AND layer_qty <> ma_qty AND ma_qty <> 0)`).Scan(&stockMismatch); err == nil && stockMismatch > 0 {
		problems = append(problems, fmt.Sprintf("fifo stock mismatch: %d", stockMismatch))
	}
	var cashMismatch int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cash_accounts ca
		 WHERE ca.current_balance <> COALESCE((
		       SELECT SUM(CASE WHEN t.transaction_type IN ('receipt', 'transfer_in', 'pos_settlement')
		                       THEN t.amount ELSE -t.amount END)
		         FROM cash_transactions t
		        WHERE t.cash_account_id = ca.id AND t.status = 'posted'), 0)`).Scan(&cashMismatch); err == nil && cashMismatch > 0 {
		problems = append(problems, fmt.Sprintf("cash projection mismatch: %d", cashMismatch))
	}
	var invLedger, invValue int64
	_ = db.QueryRow(`SELECT COALESCE(SUM(jl.debit - jl.credit), 0) FROM journal_lines jl
		JOIN journal_entries je ON je.id = jl.journal_entry_id
		WHERE jl.account_code = '1301' AND je.status = 'posted'`).Scan(&invLedger)
	_ = db.QueryRow(`SELECT COALESCE(SUM(value_total), 0) FROM moving_average_values`).Scan(&invValue)
	if invLedger != invValue {
		problems = append(problems, fmt.Sprintf("inventory ledger %d != moving average value %d", invLedger, invValue))
	}
	return problems
}

// ean13 یک بارکد ۱۳ رقمی معتبر با رقم کنترل می‌سازد.
func ean13(n int) string {
	base := fmt.Sprintf("626%09d", n)
	sum := 0
	for i, ch := range base {
		d := int(ch - '0')
		if i%2 == 0 {
			sum += d
		} else {
			sum += d * 3
		}
	}
	check := (10 - sum%10) % 10
	return base + fmt.Sprintf("%d", check)
}

func count(db *sql.DB, query string) int {
	var n int
	_ = db.QueryRow(query).Scan(&n)
	return n
}

func fail(what string, err error) {
	fmt.Fprintf(os.Stderr, "خطا در %s: %v\n", what, err)
	os.Exit(1)
}
