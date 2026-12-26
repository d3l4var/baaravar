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

func columnExists(t *testing.T, db *sql.DB, table, column string) bool {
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

// TestADR005LocationValuationEnforced پیاده‌سازی ADR-005 را اثبات می‌کند:
// جدول‌های ارزش‌گذاری مکان‌دارند؛ فروش loc-main هرگز ارزش قرنطینه را مصرف
// نمی‌کند و کسری موقت فقط برای همان مکان (loc-main) ثبت می‌شود.
//
// سناریو (FIFO): خرید ۲×۱۰۰، فروش ۱، برگشت ۱ معیوب (قرنطینه)، فروش ۱
// (loc-main صفر می‌شود)، سپس فروش ۱ از loc-main خالی.
func TestADR005LocationValuationEnforced(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	for _, table := range []string{"valuation_layers", "valuation_allocations", "valuation_averages",
		"valuation_shortfalls", "valuation_settlements", "valuation_pending", "valuation_revaluations"} {
		if !columnExists(t, db, table, "stock_location_id") {
			t.Fatalf("%s.stock_location_id must exist under ADR-005", table)
		}
	}

	productID := testsupport.CreateProduct(t, db, "SKU-REC-ADR005", "کالای ADR-005", costing.MethodFIFO)
	customerID := testsupport.CreateCustomer(t, db, "مشتری ADR-005")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ADR-005")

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
	if firstSale.Cost != 100 {
		t.Fatalf("first FIFO sale cost = %d, want 100", firstSale.Cost)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, firstSale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	ret, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: firstSale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "defective"}},
	})
	if err != nil {
		t.Fatalf("defective return: %v", err)
	}
	if ret.RecoveredCost != 100 {
		t.Fatalf("recovered cost = %d, want 100", ret.RecoveredCost)
	}
	layerLocs := sumByLocation(t, db, "valuation_layers", "quantity_remaining")
	if layerLocs["loc-main"] != 1 || layerLocs["loc-quarantine"] != 1 {
		t.Fatalf("layers per location after defective return = %v, want main 1 / quarantine 1", layerLocs)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	}); err != nil {
		t.Fatalf("second sale: %v", err)
	}
	testsupport.AssertInvariants(t, db)

	thirdSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	})
	if err != nil {
		t.Fatalf("third sale from empty loc-main: %v", err)
	}
	if !thirdSale.Provisional {
		t.Fatalf("third sale must be provisional (location-scoped shortfall), got cost=%d", thirdSale.Cost)
	}

	remaining := sumByLocation(t, db, "valuation_layers", "remaining_value")
	if remaining["loc-main"] != 0 || remaining["loc-quarantine"] != 100 {
		t.Fatalf("layer values per location = %v, want main 0 / quarantine 100", remaining)
	}
	var shortfallLoc string
	var shortfallQty int64
	if err := db.QueryRow(`SELECT stock_location_id, shortfall_quantity FROM valuation_shortfalls WHERE product_id = ?`,
		productID).Scan(&shortfallLoc, &shortfallQty); err != nil {
		t.Fatalf("load shortfall: %v", err)
	}
	if shortfallLoc != "loc-main" || shortfallQty != 1 {
		t.Fatalf("shortfall at %s qty %d, want loc-main qty 1", shortfallLoc, shortfallQty)
	}
	qQty, qValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
	if err != nil {
		t.Fatalf("quarantine location value: %v", err)
	}
	if qQty != 1 || qValue != 100 {
		t.Fatalf("quarantine location stock value = %d/%d, want 1/100", qQty, qValue)
	}
	testsupport.AssertInvariants(t, db)
}

// فروش مستقیم از loc-quarantine در سطح موتور رد می‌شود (ADR-005).
func TestADR005IssueFromQuarantineRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-ADR005-Q", "کالای قرنطینه", costing.MethodMovingAverage)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	_, err = costing.New(db).Issue(ctx, tx, costing.IssueRequest{
		EventID: "ev-test", ProductID: productID, LocationID: costing.LocationQuarantine,
		FinancialDate: testsupport.FinancialDate, Quantity: 1,
		SourceDocumentID: "doc", SourceDocumentType: "sale",
	})
	if err == nil {
		t.Fatal("issue from loc-quarantine must be rejected")
	}
}
