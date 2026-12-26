package stocktake_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stocktake"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestStocktakePostingDoesNotDoubleCountMovementsAroundPhysicalCount(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-STOCKTAKE-LIVE", "کالای شمارش زنده", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed purchase: %v", err)
	}

	takeSvc := stocktake.New(db)
	take, err := takeSvc.Create(ctx, testsupport.FinancialDate, "live count regression")
	if err != nil {
		t.Fatalf("create stocktake: %v", err)
	}

	// Two units leave after the snapshot but before the physical count.
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 1500}},
		PaidTotal:     3000,
	}); err != nil {
		t.Fatalf("post sale before count: %v", err)
	}

	// The physical count sees eight units. Count and its valuation input
	// must be committed together at the same movement boundary.
	unitCost := int64(1000)
	if err := takeSvc.SetCountAndUnitCost(ctx, take.Header.ID, productID, 8, &unitCost); err != nil {
		t.Fatalf("set physical count and unit cost: %v", err)
	}

	// A further sale after the physical count must remain in stock after the
	// stocktake adjustment is posted.
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 1500}},
		PaidTotal:     1500,
	}); err != nil {
		t.Fatalf("post sale after count: %v", err)
	}

	posted, err := takeSvc.Post(ctx, take.Header.ID)
	if err != nil {
		t.Fatalf("post stocktake: %v", err)
	}
	if posted.Header.Status != "posted" {
		t.Fatalf("expected posted stocktake, got %s", posted.Header.Status)
	}

	var onHand int64
	if err := db.QueryRowContext(ctx,
		"SELECT COALESCE(SUM(quantity_delta), 0) FROM stock_movements WHERE product_id = ?",
		productID).Scan(&onHand); err != nil {
		t.Fatalf("read on-hand quantity: %v", err)
	}
	if onHand != 7 {
		t.Fatalf("expected 7 units after two sales and a correct live count, got %d", onHand)
	}

	// A posted stocktake is immutable, including its valuation input.
	if err := takeSvc.SetUnitCost(ctx, take.Header.ID, productID, 9999); err == nil {
		t.Fatal("expected unit-cost edits on a posted stocktake to be rejected")
	}
	var storedUnitCost int64
	if err := db.QueryRowContext(ctx,
		"SELECT unit_cost FROM stocktake_items WHERE stocktake_id = ? AND product_id = ?",
		take.Header.ID, productID).Scan(&storedUnitCost); err != nil {
		t.Fatalf("read posted stocktake unit cost: %v", err)
	}
	if storedUnitCost != 1000 {
		t.Fatalf("posted stocktake unit cost changed to %d, want 1000", storedUnitCost)
	}
}
