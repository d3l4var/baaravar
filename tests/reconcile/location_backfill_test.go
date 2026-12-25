package reconcile_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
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

// فاز ۱ ADR-005: backfill تاریخچهٔ FIFO را قطعی به مکان‌ها منتسب می‌کند —
// لایهٔ خرید به loc-main، لایهٔ بازگردانده‌شدهٔ کالای معیوب به loc-quarantine —
// و مجموع مقدار با جدول‌های قدیمی برابر می‌ماند.
func TestLocationBackfillFIFOAssignsLocations(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-BF1", "کالای backfill FIFO", costing.MethodFIFO)
	customerID := testsupport.CreateCustomer(t, db, "مشتری BF1")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده BF1")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	})
	if err != nil {
		t.Fatalf("sale: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "defective"}},
	}); err != nil {
		t.Fatalf("defective return: %v", err)
	}

	report, err := costing.BackfillLocationValuation(ctx, db)
	if err != nil {
		t.Fatalf("backfill failed: %v", err)
	}
	if report.LayersMapped != 2 {
		t.Fatalf("layers mapped = %d, want 2 (purchase layer + restored defective layer)", report.LayersMapped)
	}
	if report.LegacyValueTotal != report.MappedValueTotal || report.LegacyValueTotal != 200 {
		t.Fatalf("value totals legacy/mapped = %d/%d, want 200/200", report.LegacyValueTotal, report.MappedValueTotal)
	}
	byLoc := sumByLocation(t, db, "valuation_layers", "remaining_value")
	if byLoc["loc-main"] != 100 || byLoc["loc-quarantine"] != 100 {
		t.Fatalf("valuation_layers per location = %v, want loc-main 100 and loc-quarantine 100", byLoc)
	}
	if report.PerLocationValue["loc-main"] != 100 || report.PerLocationValue["loc-quarantine"] != 100 {
		t.Fatalf("report per location = %v, want main 100 / quarantine 100", report.PerLocationValue)
	}
	// لایه‌های قدیمی دست‌نخورده می‌مانند.
	if got := glNetOf(t, db, "1301"); got != 200 {
		t.Fatalf("1301 after backfill = %d, want 200 (unchanged)", got)
	}
	var legacyLayers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cost_layers`).Scan(&legacyLayers); err != nil {
		t.Fatalf("count legacy layers: %v", err)
	}
	if legacyLayers != 2 {
		t.Fatalf("legacy cost_layers = %d, want 2 (untouched)", legacyLayers)
	}
	testsupport.AssertInvariants(t, db)
}

// فاز ۱ ADR-005: میانگین موزون با موجودی در دو مکان قابل انتساب قطعی نیست؛
// backfill باید رد کند و هیچ ردیفی ننویسد.
func TestLocationBackfillRefusesAmbiguousMovingAverage(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-BF2", "کالای backfill MA", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری BF2")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده BF2")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 2000}},
	})
	if err != nil {
		t.Fatalf("sale: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "defective"}},
	}); err != nil {
		t.Fatalf("defective return: %v", err)
	}

	_, err = costing.BackfillLocationValuation(ctx, db)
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
	testsupport.AssertInvariants(t, db)
}

// اجرای دوبارهٔ backfill باید رد شود (idempotent guard).
func TestLocationBackfillRefusesSecondRun(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-BF3", "کالای backfill twice", costing.MethodFIFO)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده BF3")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := costing.BackfillLocationValuation(ctx, db); err != nil {
		t.Fatalf("first backfill: %v", err)
	}
	if _, err := costing.BackfillLocationValuation(ctx, db); err == nil {
		t.Fatal("second backfill must be refused")
	}
}
