package sales_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestSalesReturnUsesOriginalBaseUnitFactorAfterProductUnitChanges(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-SALE-RETURN-CARTON", "کالای کارتن فروش", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	var otherUnitID string
	if err := db.QueryRowContext(ctx,
		"SELECT id FROM units WHERE id <> (SELECT base_unit_id FROM products WHERE id = ?) ORDER BY name LIMIT 1",
		productID).Scan(&otherUnitID); err != nil {
		t.Fatalf("find carton unit: %v", err)
	}
	price := int64(12000)
	unitRowID, err := products.New(db).AddUnit(ctx, productID, otherUnitID, 12, 1, &price, &price)
	if err != nil {
		t.Fatalf("add 12-piece carton unit: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 24, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed base-unit stock: %v", err)
	}

	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, ProductUnitID: unitRowID, Quantity: 1, UnitPrice: 12000}},
		PaidTotal:     12000,
	})
	if err != nil {
		t.Fatalf("post one-carton sale: %v", err)
	}
	var saleItemID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM sale_items WHERE sale_id = ?", sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}

	// Changing the product's current conversion factor must not rewrite the
	// historical sale-line snapshot (one carton was 12 pieces at sale time).
	if _, err := db.ExecContext(ctx, "UPDATE product_units SET factor_numerator = 24 WHERE id = ?", unitRowID); err != nil {
		t.Fatalf("change current carton factor: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("return one carton: %v", err)
	}

	var onHand, returnedBase int64
	if err := db.QueryRowContext(ctx,
		"SELECT quantity_balance FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'",
		productID).Scan(&onHand); err != nil {
		t.Fatalf("read main stock: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT returned_quantity_base FROM sale_items WHERE id = ?", saleItemID,
	).Scan(&returnedBase); err != nil {
		t.Fatalf("read returned base quantity: %v", err)
	}
	if onHand != 24 || returnedBase != 12 {
		t.Fatalf("one historical carton must restore 12 pieces: on_hand=%d returned_base=%d", onHand, returnedBase)
	}
	var cashBalance int64
	if err := db.QueryRowContext(ctx, "SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'").Scan(&cashBalance); err != nil {
		t.Fatalf("read refunded cash balance: %v", err)
	}
	if cashBalance != 0 {
		t.Fatalf("full cash refund must restore cash balance to zero, got %d", cashBalance)
	}
	if mismatches, err := cash.CheckBalanceConsistency(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash subledger consistency after return: mismatches=%d err=%v", mismatches, err)
	}
	if mismatches, err := cash.CheckLedgerReconciliation(ctx, db); err != nil || mismatches != 0 {
		t.Fatalf("cash-to-GL reconciliation after return: mismatches=%d err=%v", mismatches, err)
	}
}
