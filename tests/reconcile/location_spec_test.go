//go:build locationaware

// آزمون‌های test-first برای ADR-005 (ارزش‌گذاری مکان‌محور). این فایل با برچسب
// build اجرا نمی‌شود تا CI سبز بماند؛ برای دیدن شکست‌های مورد انتظار:
//
//	go test -tags locationaware ./tests/reconcile/ -run TestSpecADR005 -count=1
//
// پس از پیاده‌سازی ADR-005 این آزمون‌ها باید بخشی از مجموعهٔ پیش‌فرض شوند و
// TestADR005LocationValuationGapTripwire جایگزین شود.
package reconcile_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func specColumnExists(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatalf("pragma_table_info(%s): %v", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		if name == column {
			return true
		}
	}
	return false
}

// Spec 1 (ساختار): جدول‌های ارزش‌گذاری باید کلید مکان داشته باشند.
func TestSpecADR005ValuationSchemaHasLocation(t *testing.T) {
	db := testsupport.OpenDB(t)
	for _, table := range []string{"cost_layers", "cost_allocations", "moving_average_values",
		"negative_stock_shortfalls", "shortfall_settlements", "pending_valuations"} {
		if !specColumnExists(t, db, table, "stock_location_id") {
			t.Fatalf("%s.stock_location_id must exist under ADR-005", table)
		}
	}
}

// Spec 2 (سند اجرایی شکاف): فروش از loc-main هرگز نباید ارزش قرنطینه را مصرف کند.
// سناریو: خرید ۲×۱۰۰، فروش ۱، برگشت ۱ معیوب (قرنطینه)، فروش ۱ (loc-main صفر می‌شود)،
// سپس فروش ۱ از loc-main خالی.
func TestSpecADR005SaleFromEmptyMainKeepsQuarantineValue(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-SPEC-ADR005", "کالای spec", costing.MethodFIFO)
	customerID := testsupport.CreateCustomer(t, db, "مشتری spec")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده spec")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	firstSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	})
	if err != nil {
		t.Fatalf("first sale: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, firstSale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: firstSale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "defective"}},
	}); err != nil {
		t.Fatalf("defective return: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	}); err != nil {
		t.Fatalf("second sale: %v", err)
	}
	thirdSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	})
	if err != nil {
		t.Fatalf("third sale from empty loc-main: %v", err)
	}
	if thirdSale.Cost == 100 {
		t.Fatalf("third sale consumed the quarantine valuation (COGS=100); ADR-005 forbids this")
	}
	if got := glNetOf(t, db, "1301"); got != 100 {
		t.Fatalf("1301 = %d, want 100 (quarantine unit retains its carrying value)", got)
	}
	var shortfalls int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(shortfall_quantity),0) FROM negative_stock_shortfalls WHERE product_id = ?`, productID).Scan(&shortfalls); err != nil {
		t.Fatalf("read shortfalls: %v", err)
	}
	if shortfalls != 1 {
		t.Fatalf("location-scoped shortfall quantity = %d, want 1", shortfalls)
	}
	testsupport.AssertInvariants(t, db)
}
