package reconcile_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func sumByLocation(t *testing.T, db *sql.DB, table, column string) map[string]int64 {
	t.Helper()
	rows, err := db.Query(`SELECT stock_location_id, COALESCE(SUM(` + column + `),0) FROM ` + table + ` GROUP BY stock_location_id`)
	if err != nil {
		t.Fatalf("read %s per location: %v", table, err)
	}
	defer rows.Close()
	result := map[string]int64{}
	for rows.Next() {
		var loc string
		var v int64
		if err := rows.Scan(&loc, &v); err != nil {
			t.Fatalf("scan %s per location: %v", table, err)
		}
		result[loc] = v
	}
	return result
}

// فاز ۱ ADR-005: پس از پیاده‌سازی موتور مکان‌محور، اجرای backfill روی
// دیتابیسی که ارزش‌گذاری مکان‌محور دارد باید رد شود (نگهبان idempotency).
func TestLocationBackfillRefusedWhenValuationAlreadyPopulated(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-BF1", "کالای backfill", costing.MethodFIFO)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده BF1")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	_, err := costing.BackfillLocationValuation(ctx, db)
	if err == nil {
		t.Fatal("backfill must be refused when valuation_layers already has rows")
	}
	if !strings.Contains(err.Error(), "قبلاً پر شده") {
		t.Fatalf("refusal message must mention already populated, got: %v", err)
	}
}

// فاز ۱ ADR-005: میانگین موزون قدیمی (جدول legacy) برای محصولی که موجودی
// فیزیکی‌اش در دو مکان است قابل انتساب قطعی نیست؛ backfill باید رد کند و
// هیچ ردیفی در جدول‌های مکان‌محور ننویسد.
func TestLocationBackfillRefusesAmbiguousLegacyMovingAverage(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-BF2", "کالای legacy MA", costing.MethodMovingAverage)

	// دادهٔ legacy: یک ردیف میانگین موزون محصول‌محور و موجودی فیزیکی در دو مکان.
	now := int64(1)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO moving_average_values (product_id, quantity_total, value_total, updated_at)
		 VALUES (?, 3, 3000, ?)`, productID, now); err != nil {
		t.Fatalf("seed legacy average: %v", err)
	}
	for loc, qty := range map[string]int64{"loc-main": 2, "loc-quarantine": 1} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO stock_balances (product_id, stock_location_id, quantity_balance, updated_at)
			 VALUES (?, ?, ?, ?)`, productID, loc, qty, now); err != nil {
			t.Fatalf("seed stock balance %s: %v", loc, err)
		}
	}

	_, err := costing.BackfillLocationValuation(ctx, db)
	if err == nil {
		t.Fatal("backfill must refuse a moving-average product with stock in main and quarantine")
	}
	if !strings.Contains(err.Error(), "میانگین موزون") {
		t.Fatalf("refusal message must mention moving average, got: %v", err)
	}
	var layers, averages, reports int
	_ = db.QueryRow(`SELECT COUNT(*) FROM valuation_layers`).Scan(&layers)
	_ = db.QueryRow(`SELECT COUNT(*) FROM valuation_averages`).Scan(&averages)
	_ = db.QueryRow(`SELECT COUNT(*) FROM location_valuation_migration_report`).Scan(&reports)
	if layers != 0 || averages != 0 || reports != 0 {
		t.Fatalf("refused backfill must write nothing: layers=%d averages=%d report=%d", layers, averages, reports)
	}
}
