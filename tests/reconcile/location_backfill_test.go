package reconcile_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/stocktake"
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

// فاز ۱ ADR-005 — سناریوی مثبت با سابقهٔ قرنطینه: پایگاه قدیمی (بدون
// valuation_*) که در آن خرید ۱۰@۱۰۰۰ در انبار اصلی، فروش ۳ و برگشت معیوب ۲
// (لایهٔ بازگشتی در قرنطینه) ثبت شده است. backfill باید دو لایه را به دو مکان
// نسبت دهد (۷/۷۰۰۰ اصلی، ۲/۲۰۰۰ قرنطینه)، گزارش مهاجرت بنویسد، و پس از آن
// انبارگردانی مکان‌محور هر دو مکان را با مقدار درست ببیند.
func TestLocationBackfillWithQuarantineHistory(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-BF3", "کالای backfill قرنطینه", costing.MethodFIFO)
	now := int64(1700000000000)
	date := testsupport.FinancialDate

	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed failed (%s): %v", query, err)
		}
	}
	// رویدادها: خرید (e1)، فروش (e2)، برگشت معیوب (e3)
	for _, ev := range []struct{ id, typ, docType, docID string }{
		{"ev-bf1", "purchase.received", "purchase", "pur-bf1"},
		{"ev-bf2", "sale.posted", "sale", "sal-bf1"},
		{"ev-bf3", "sale.returned", "sale", "sr-bf1"},
	} {
		exec(`INSERT INTO business_events
			(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
			 fiscal_period_id, idempotency_key, content_hash, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'hash', 'posted', ?)`,
			ev.id, ev.typ, ev.docID, ev.docType, now, date, testsupport.PeriodID, "idem-"+ev.id, now)
	}
	// اسناد انبار و حرکات تغییرناپذیر: +10 اصلی، -3 اصلی، +2 قرنطینه
	for _, doc := range []struct{ id, ev, typ, src, srcType string }{
		{"sd-bf1", "ev-bf1", "purchase_receipt", "pur-bf1", "purchase"},
		{"sd-bf2", "ev-bf2", "sale_issue", "sal-bf1", "sale"},
		{"sd-bf3", "ev-bf3", "sales_return", "sr-bf1", "sale"},
	} {
		exec(`INSERT INTO stock_documents
			(id, business_event_id, document_type, document_status, source_document_id,
			 source_document_type, financial_date, occurred_at, created_at)
			VALUES (?, ?, ?, 'posted', ?, ?, ?, ?, ?)`,
			doc.id, doc.ev, doc.typ, doc.src, doc.srcType, date, now, now)
	}
	for _, mv := range []struct {
		id, doc, ev, loc string
		delta            int64
	}{
		{"sm-bf1", "sd-bf1", "ev-bf1", "loc-main", 10},
		{"sm-bf2", "sd-bf2", "ev-bf2", "loc-main", -3},
		{"sm-bf3", "sd-bf3", "ev-bf3", "loc-quarantine", 2},
	} {
		exec(`INSERT INTO stock_movements
			(id, stock_document_id, business_event_id, product_id, stock_location_id,
			 quantity_delta, occurred_at, sequence_no, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?)`,
			mv.id, mv.doc, mv.ev, productID, mv.loc, mv.delta, now, now)
	}
	exec(`INSERT INTO stock_balances (product_id, stock_location_id, quantity_balance, updated_at)
		VALUES (?, 'loc-main', 7, ?), (?, 'loc-quarantine', 2, ?)`, productID, now, productID, now)

	// ارزش‌گذاری قدیمی محصول‌محور (FIFO): لایهٔ خرید ۱۰ با باقی‌ماندهٔ ۷ و لایهٔ برگشت ۲
	exec(`INSERT INTO cost_layers
		(id, product_id, business_event_id, source_document_id, quantity_in, quantity_remaining,
		 unit_cost, total_cost, remaining_value, layer_date, sequence_no, is_active, created_at)
		VALUES ('cl-bf1', ?, 'ev-bf1', 'pur-bf1', 10, 7, 1000, 10000, 7000, ?, 1, 1, ?)`,
		productID, date, now)
	exec(`INSERT INTO cost_layers
		(id, product_id, business_event_id, source_document_id, quantity_in, quantity_remaining,
		 unit_cost, total_cost, remaining_value, layer_date, sequence_no, is_active, created_at)
		VALUES ('cl-bf2', ?, 'ev-bf3', 'sr-bf1', 2, 2, 1000, 2000, 2000, ?, 2, 1, ?)`,
		productID, date, now)
	exec(`INSERT INTO cost_allocations
		(id, cost_layer_id, business_event_id, source_document_id, source_document_type, product_id,
		 quantity_allocated, unit_cost, total_cost, allocation_date, is_provisional, created_at)
		VALUES ('ca-bf1', 'cl-bf1', 'ev-bf2', 'sal-bf1', 'sale', ?, 3, 1000, 3000, ?, 0, ?)`,
		productID, date, now)

	report, err := costing.BackfillLocationValuation(ctx, db)
	if err != nil {
		t.Fatalf("backfill failed: %v", err)
	}
	if report.LayersMapped != 2 || report.AllocationsMapped != 1 {
		t.Fatalf("report = %+v, want 2 layers / 1 allocation mapped", report)
	}
	if report.LegacyValueTotal != 9000 || report.MappedValueTotal != 9000 {
		t.Fatalf("value totals legacy=%d mapped=%d, want 9000/9000", report.LegacyValueTotal, report.MappedValueTotal)
	}
	if report.PerLocationValue["loc-main"] != 7000 || report.PerLocationValue["loc-quarantine"] != 2000 {
		t.Fatalf("per-location value = %v, want main=7000 quarantine=2000", report.PerLocationValue)
	}

	// لایه‌ها و تخصیص‌ها به مکان درست نسبت داده شدند
	var mainLayerQty, quarantineLayerQty int64
	var allocLoc string
	if err := db.QueryRow(`SELECT quantity_remaining FROM valuation_layers WHERE legacy_layer_id = 'cl-bf1'`).Scan(&mainLayerQty); err != nil {
		t.Fatalf("read mapped main layer: %v", err)
	}
	if err := db.QueryRow(`SELECT quantity_remaining FROM valuation_layers WHERE legacy_layer_id = 'cl-bf2'`).Scan(&quarantineLayerQty); err != nil {
		t.Fatalf("read mapped quarantine layer: %v", err)
	}
	if mainLayerQty != 7 || quarantineLayerQty != 2 {
		t.Fatalf("mapped layer quantities main=%d quarantine=%d, want 7/2", mainLayerQty, quarantineLayerQty)
	}
	if err := db.QueryRow(`SELECT stock_location_id FROM valuation_allocations WHERE legacy_allocation_id = 'ca-bf1'`).Scan(&allocLoc); err != nil {
		t.Fatalf("read mapped allocation: %v", err)
	}
	if allocLoc != "loc-main" {
		t.Fatalf("mapped allocation location = %s, want loc-main", allocLoc)
	}

	qQty, qValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
	if err != nil {
		t.Fatalf("quarantine location value: %v", err)
	}
	mQty, mValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-main")
	if err != nil {
		t.Fatalf("main location value: %v", err)
	}
	if mQty != 7 || mValue != 7000 || qQty != 2 || qValue != 2000 {
		t.Fatalf("location values main=%d/%d quarantine=%d/%d, want 7/7000 and 2/2000",
			mQty, mValue, qQty, qValue)
	}

	var reportLayers, reportAllocs int
	var reportLegacy, reportMapped int64
	if err := db.QueryRow(`SELECT layers_mapped, allocations_mapped, legacy_value_total, mapped_value_total
		FROM location_valuation_migration_report WHERE id = 1`).
		Scan(&reportLayers, &reportAllocs, &reportLegacy, &reportMapped); err != nil {
		t.Fatalf("read migration report row: %v", err)
	}
	if reportLayers != 2 || reportAllocs != 1 || reportLegacy != 9000 || reportMapped != 9000 {
		t.Fatalf("migration report row = %d/%d/%d/%d", reportLayers, reportAllocs, reportLegacy, reportMapped)
	}

	// اجرای دوباره باید رد شود (idempotency guard)
	if _, err := costing.BackfillLocationValuation(ctx, db); err == nil {
		t.Fatal("second backfill must be refused")
	}

	// انبارگردانی مکان‌محور پس از backfill هر دو مکان را با مقدار درست می‌بیند
	take, err := stocktake.New(db).Create(ctx, date, "شمارش پس از مهاجرت")
	if err != nil {
		t.Fatalf("create stocktake after backfill: %v", err)
	}
	byLoc := map[string]int64{}
	for _, it := range take.Items {
		if it.ProductID == productID {
			byLoc[it.LocationID] = it.ExpectedQty
		}
	}
	if byLoc["loc-main"] != 7 || byLoc["loc-quarantine"] != 2 {
		t.Fatalf("stocktake snapshot after backfill = %v, want main=7 quarantine=2", byLoc)
	}
}
