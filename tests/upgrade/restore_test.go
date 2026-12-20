package upgrade_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// RESTORE-001: backup → mutate → restore onto a fresh path must bring back the
// exact snapshot (no post-backup rows), with integrity and ledger invariants.
func TestBackupRestoreRoundTripPreservesSnapshot(t *testing.T) {
	ctx := context.Background()
	db := testsupport.OpenDB(t)

	productID := testsupport.CreateProduct(t, db, "SKU-RT-1", "کالای بازیابی", costing.MethodMovingAverage)

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده بازیابی"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("seed purchase failed: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 120000}},
		PaidTotal:     240000,
	}); err != nil {
		t.Fatalf("seed sale failed: %v", err)
	}

	backupDir := t.TempDir()
	info, err := backup.New(db, "test").Create(ctx, backupDir, "snapshot")
	if err != nil {
		t.Fatalf("backup create failed: %v", err)
	}
	if !info.IntegrityOK {
		t.Fatal("fresh backup must pass integrity check")
	}

	// تغییر پس از پشتیبان‌گیری: نباید در بازیابی ظاهر شود.
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 120000}},
		PaidTotal:     120000,
	}); err != nil {
		t.Fatalf("post-backup sale failed: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM sales`); got != 2 {
		t.Fatalf("expected 2 sales before restore, got %d", got)
	}

	// بازیابی روی مسیر جدید (مثل نصب تازه/سیستم دیگر).
	restoredPath := filepath.Join(t.TempDir(), "restored.db")
	restoredInfo, err := backup.Replace(info.Path, restoredPath)
	if err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if !restoredInfo.IntegrityOK {
		t.Fatal("restored database must pass integrity check")
	}

	rdb, err := sqlite.NewConnector(restoredPath).Connect()
	if err != nil {
		t.Fatalf("cannot open restored database: %v", err)
	}
	defer rdb.Close()

	if got := countRows(t, rdb, `SELECT COUNT(*) FROM sales`); got != 1 {
		t.Fatalf("restored database must contain exactly the snapshot sale (1), got %d", got)
	}
	if got := countRows(t, rdb, `SELECT COUNT(*) FROM journal_entries WHERE status = 'posted'`); got != 3 {
		t.Fatalf("expected 3 posted journal entries in snapshot (purchase, sale revenue, sale cost), got %d", got)
	}
	if unbalanced := countRows(t, rdb, `
		SELECT COUNT(*) FROM journal_entries je
		 WHERE je.status = 'posted'
		   AND (SELECT COALESCE(SUM(debit),0) FROM journal_lines WHERE journal_entry_id = je.id)
		     <> (SELECT COALESCE(SUM(credit),0) FROM journal_lines WHERE journal_entry_id = je.id)`); unbalanced != 0 {
		t.Fatalf("restored ledger unbalanced: %d entries", unbalanced)
	}
	pnl, err := reporting.New(rdb).ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("report on restored database failed: %v", err)
	}
	if pnl.NetProfit != 80000 {
		t.Fatalf("snapshot net profit must be 80000 (240000-160000), got %d", pnl.NetProfit)
	}
	var integrity string
	if err := rdb.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity_check on restored database failed: %q (%v)", integrity, err)
	}
}

// RESTORE-002: a backup taken at an older schema (migration 44) restores cleanly
// and then upgrades to the current schema with data and new denormalized columns
// backfilled correctly.
func TestRestoreOlderBackupThenUpgrade(t *testing.T) {
	fullDir := migrationsDir(t)
	names := migrationFiles(t, fullDir)
	partialDir := copyMigrations(t, fullDir, names, 44)

	legacyPath := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sqlite.NewConnector(legacyPath).Connect()
	if err != nil {
		t.Fatalf("cannot connect legacy database: %v", err)
	}
	if err := sqlite.NewMigrator(db, partialDir).Up(); err != nil {
		t.Fatalf("cannot migrate to legacy state: %v", err)
	}

	now := time.Now().UTC().UnixMilli()
	// دادهٔ تاریخی: یک فروش نسیه با سند حسابداری و مطالبه، بدون ستون‌های جدید.
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("seed legacy row failed: %v\nquery: %s", err, query)
		}
	}
	mustExec(`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		VALUES ('fp-legacy', 'دوره قدیمی', '2026-01-01', '2026-12-31', 'open', 1, ?)`, now)
	customerID := testsupport.CreateCustomer(t, db, "مشتری قدیمی")
	mustExec(`INSERT INTO business_events
		(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		 fiscal_period_id, idempotency_key, content_hash, status, created_at)
		VALUES ('ev-legacy', 'sale.posted', 'sal-legacy', 'sale', ?, '2026-06-15', 'fp-legacy',
		        'idem-legacy', 'hash-legacy', 'posted', ?)`, now, now)
	mustExec(`INSERT INTO sales
		(id, document_no, business_event_id, customer_id, financial_date, fiscal_period_id,
		 subtotal, discount_total, tax_total, total, paid_total, due_total,
		 document_status, payment_status, revenue_status, created_at, updated_at, posted_at)
		VALUES ('sal-legacy', 'S-LEGACY-1', 'ev-legacy', ?, '2026-06-15', 'fp-legacy',
		        120000, 0, 0, 120000, 0, 120000, 'posted', 'unpaid', 'recognized', ?, ?, ?)`,
		customerID, now, now, now)
	mustExec(`INSERT INTO receivables
		(id, contact_id, source_document_id, source_document_type, business_event_id,
		 original_amount, allocated_amount, balance, status, created_at)
		VALUES ('recv-legacy', ?, 'sal-legacy', 'sale', 'ev-legacy', 120000, 0, 120000, 'open', ?)`,
		customerID, now)
	mustExec(`INSERT INTO journal_entries
		(id, business_event_id, document_no, fiscal_period_id, financial_date, description,
		 total_debit, total_credit, status, source_event_type, posting_rule_version, created_at)
		VALUES ('je-legacy', 'ev-legacy', 'JE-LEGACY-1', 'fp-legacy', '2026-06-15', 'فروش نسیه قدیمی',
		        120000, 120000, 'draft', 'sale.credit_posted', 1, ?)`, now)
	mustExec(`INSERT INTO journal_lines
		(id, journal_entry_id, line_order, account_id, account_code, debit, credit, description, created_at)
		SELECT 'jl-legacy-1', 'je-legacy', 1, id, '1201', 120000, 0, 'مطالبه مشتری', ? FROM accounts WHERE code = '1201'`, now)
	mustExec(`INSERT INTO journal_lines
		(id, journal_entry_id, line_order, account_id, account_code, debit, credit, description, created_at)
		SELECT 'jl-legacy-2', 'je-legacy', 2, id, '4001', 0, 120000, 'درآمد فروش', ? FROM accounts WHERE code = '4001'`, now)
	mustExec(`UPDATE journal_entries SET status = 'posted', posted_at = ? WHERE id = 'je-legacy'`, now)

	backupDir := t.TempDir()
	info, err := backup.New(db, "old-version").Create(context.Background(), backupDir, "legacy-snapshot")
	if err != nil {
		t.Fatalf("cannot back up legacy database: %v", err)
	}
	if info.Migrations != 44 {
		t.Fatalf("legacy backup must report 44 migrations, got %d", info.Migrations)
	}
	_ = db.Close()

	// بازیابی روی مسیر جدید و سپس ارتقا به آخرین طرح.
	restoredPath := filepath.Join(t.TempDir(), "restored-legacy.db")
	if _, err := backup.Replace(info.Path, restoredPath); err != nil {
		t.Fatalf("restore of legacy backup failed: %v", err)
	}
	rdb, err := sqlite.NewConnector(restoredPath).Connect()
	if err != nil {
		t.Fatalf("cannot open restored legacy database: %v", err)
	}
	defer rdb.Close()

	if err := sqlite.NewMigrator(rdb, fullDir).Up(); err != nil {
		t.Fatalf("upgrade after restore failed: %v", err)
	}
	if got := countRows(t, rdb, `SELECT COUNT(*) FROM schema_migrations`); got != len(names) {
		t.Fatalf("expected %d migrations after upgrade, got %d", len(names), got)
	}

	// دادهٔ قدیمی باید دست‌نخورده و ستون‌های جدید پر شده باشند.
	if got := countRows(t, rdb, `SELECT COUNT(*) FROM sales WHERE id = 'sal-legacy'`); got != 1 {
		t.Fatal("legacy sale lost during restore/upgrade")
	}
	if got := countRows(t, rdb, `SELECT COUNT(*) FROM receivables WHERE id = 'recv-legacy' AND balance = 120000`); got != 1 {
		t.Fatal("legacy receivable lost or changed during restore/upgrade")
	}
	if got := countRows(t, rdb, `SELECT COUNT(*) FROM journal_lines
		WHERE journal_entry_id = 'je-legacy' AND financial_date = '2026-06-15'
		  AND source_event_type = 'sale.credit_posted'`); got != 2 {
		t.Fatalf("journal line denormalized columns not backfilled for both lines, got %d", got)
	}

	// گزارش‌ها باید روی دادهٔ ارتقایافته بدون JOIN قدیمی درست کار کنند.
	pnl, err := reporting.New(rdb).ProfitAndLoss(context.Background(), "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatalf("reporting after restore/upgrade failed: %v", err)
	}
	if pnl.NetProfit != 120000 {
		t.Fatalf("expected net profit 120000 after restore/upgrade, got %d", pnl.NetProfit)
	}
	tb, err := reporting.New(rdb).TrialBalance(context.Background(), "2026-12-31")
	if err != nil {
		t.Fatalf("trial balance after restore/upgrade failed: %v", err)
	}
	var debit, credit int64
	for _, row := range tb {
		debit += row.Debit
		credit += row.Credit
	}
	if debit != credit || debit != 120000 {
		t.Fatalf("trial balance after restore/upgrade wrong: debit=%d credit=%d", debit, credit)
	}
}

// UPGRADE-002: a database created by a newer application version must be
// rejected instead of being silently opened with an older binary.
func TestUpgradeRejectsDatabaseFromNewerVersion(t *testing.T) {
	fullDir := migrationsDir(t)
	names := migrationFiles(t, fullDir)

	dbPath := filepath.Join(t.TempDir(), "future.db")
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()
	if err := sqlite.NewMigrator(db, fullDir).Up(); err != nil {
		t.Fatalf("cannot migrate: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, name, applied_at, checksum)
		VALUES (999, '0999_future_feature', ?, 'sha256:future')`, time.Now().UTC().UnixMilli()); err != nil {
		t.Fatalf("cannot insert future migration row: %v", err)
	}
	err = sqlite.NewMigrator(db, fullDir).Up()
	if err == nil {
		t.Fatal("migration must fail when database contains migrations unknown to this version")
	}
	if !contains(err.Error(), "newer version") {
		t.Fatalf("error must explain newer-version database, got: %v", err)
	}
	// نباید Migration جدیدی اجرا شده باشد.
	if got := countRows(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != len(names)+1 {
		t.Fatalf("schema_migrations must stay untouched, got %d rows", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// UPGRADE-003: migration 0050 backfills return_tax on historical return rows
// using the same cumulative allocation rule as the return operation.
func TestReturnTaxBackfilledOnUpgrade(t *testing.T) {
	fullDir := migrationsDir(t)
	names := migrationFiles(t, fullDir)
	partialDir := copyMigrations(t, fullDir, names, 49)

	dbPath := filepath.Join(t.TempDir(), "legacy-returns.db")
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()
	if err := sqlite.NewMigrator(db, partialDir).Up(); err != nil {
		t.Fatalf("cannot migrate to 49: %v", err)
	}
	now := time.Now().UTC().UnixMilli()
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("seed failed: %v\nquery: %s", err, query)
		}
	}
	mustExec(`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		VALUES ('fp-legacy', 'دوره قدیمی', '2026-01-01', '2026-12-31', 'open', 1, ?)`, now)
	customerID := testsupport.CreateCustomer(t, db, "مشتری قدیمی")
	productID := testsupport.CreateProduct(t, db, "SKU-LEG-RET", "کالای قدیمی", costing.MethodMovingAverage)
	var productUnitID string
	if err := db.QueryRow(`SELECT id FROM product_units WHERE product_id = ?`, productID).Scan(&productUnitID); err != nil {
		t.Fatalf("cannot find product unit: %v", err)
	}
	mustExec(`INSERT INTO business_events
		(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		 fiscal_period_id, idempotency_key, content_hash, status, created_at)
		VALUES ('ev-sale', 'sale.posted', 'sal-leg', 'sale', ?, '2026-06-15', 'fp-legacy', 'idem-sale', 'h1', 'posted', ?)`, now, now)
	mustExec(`INSERT INTO business_events
		(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		 fiscal_period_id, idempotency_key, content_hash, status, created_at)
		VALUES ('ev-ret', 'sale.reversed', 'ret-leg', 'sale', ?, '2026-06-16', 'fp-legacy', 'idem-ret', 'h2', 'posted', ?)`, now, now)
	mustExec(`INSERT INTO sales
		(id, document_no, business_event_id, customer_id, financial_date, fiscal_period_id,
		 subtotal, discount_total, tax_total, total, paid_total, due_total,
		 document_status, payment_status, revenue_status, created_at, updated_at, posted_at)
		VALUES ('sal-leg', 'S-LEG-1', 'ev-sale', ?, '2026-06-15', 'fp-legacy',
		        300000, 0, 100, 300100, 300100, 0, 'posted', 'paid', 'recognized', ?, ?, ?)`,
		customerID, now, now, now)
	mustExec(`INSERT INTO sale_items
		(id, sale_id, line_order, product_id, product_unit_id, product_name_snapshot,
		 product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
		 line_discount, line_tax, line_total, cost_amount, cost_status, returned_quantity, created_at)
		VALUES ('si-leg', 'sal-leg', 1, ?, ?, 'کالای قدیمی', 'SKU-LEG-RET', 'عدد', 3, 3, 100000, 0, 100, 300100, 240000, 'valued', 3, ?)`,
		productID, productUnitID, now)
	mustExec(`INSERT INTO sales_returns
		(id, business_event_id, original_sale_id, document_no, financial_date, fiscal_period_id,
		 return_total, document_status, created_at)
		VALUES ('ret-leg', 'ev-ret', 'sal-leg', 'SR-LEG-1', '2026-06-16', 'fp-legacy', 300100, 'posted', ?)`, now)
	// سه برگشت جزئی یک‌قلمی؛ سهم تجمعی مالیات ۱۰۰: ۳۳، ۳۳، ۳۴
	for i, amount := range []int64{100033, 100033, 100034} {
		mustExec(`INSERT INTO sales_return_items
			(id, sales_return_id, original_sale_item_id, product_id, return_quantity,
			 return_amount, quality_status, destination_location_id, recovered_cost, created_at)
			VALUES (?, 'ret-leg', 'si-leg', ?, 1, ?, 'sellable', 'loc-main', 80000, ?)`,
			fmt.Sprintf("sri-leg-%d", i+1), productID, amount, now+int64(i))
	}

	if err := sqlite.NewMigrator(db, fullDir).Up(); err != nil {
		t.Fatalf("upgrade to latest failed: %v", err)
	}
	rows, err := db.Query(`SELECT id, return_tax FROM sales_return_items ORDER BY created_at, id`)
	if err != nil {
		t.Fatalf("cannot read return taxes: %v", err)
	}
	var got []int64
	for rows.Next() {
		var id string
		var tax int64
		if err := rows.Scan(&id, &tax); err != nil {
			rows.Close()
			t.Fatalf("cannot scan return tax: %v", err)
		}
		got = append(got, tax)
	}
	rows.Close()
	want := []int64{33, 33, 34}
	if len(got) != len(want) {
		t.Fatalf("expected %d return rows, got %d", len(want), len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("return_tax[%d] = %d, want %d (all: %v)", i, got[i], want[i], got)
		}
	}

	// گزارش پس از ارتقا باید درآمد و برگشت خالص بدون مالیات را صفر نشان دهد.
	byProduct, err := reporting.New(db).SalesByProduct(context.Background(), "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatalf("SalesByProduct failed: %v", err)
	}
	if len(byProduct) != 1 || byProduct[0].Revenue != 300000 || byProduct[0].Returns != 300000 || byProduct[0].NetRevenue != 0 {
		t.Fatalf("report after upgrade wrong: %+v", byProduct)
	}
}
