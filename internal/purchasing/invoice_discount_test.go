package purchasing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestPurchaseInvoiceDiscountReducesInventoryCostBeforeLandedCost(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	for _, kv := range [][2]string{{"enabled", "1"}, {"rate_bp", "900"}} {
		if _, err := db.Exec(
			`INSERT INTO settings (id, category, key, value, created_at, updated_at)
			 VALUES (?, 'tax', ?, ?, 1, 1)
			 ON CONFLICT(category, key) DO UPDATE SET value = excluded.value`,
			"purchase-invoice-tax-"+kv[0], kv[0], kv[1],
		); err != nil {
			t.Fatalf("cannot configure tax: %v", err)
		}
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده تخفیف فاکتور")
	products := []string{
		testsupport.CreateProduct(t, db, "SKU-PINV-1", "خرید یک", costing.MethodMovingAverage),
		testsupport.CreateProduct(t, db, "SKU-PINV-2", "خرید دو", costing.MethodMovingAverage),
		testsupport.CreateProduct(t, db, "SKU-PINV-3", "خرید سه", costing.MethodMovingAverage),
	}
	res, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:           supplierID,
		FinancialDate:        testsupport.FinancialDate,
		InvoiceDiscountTotal: 100,
		LandedCost:           30000,
		Items: []purchasing.Item{
			{ProductID: products[0], Quantity: 1, UnitPrice: 100000},
			{ProductID: products[1], Quantity: 1, UnitPrice: 100000},
			{ProductID: products[2], Quantity: 1, UnitPrice: 100000},
		},
	})
	if err != nil {
		t.Fatalf("purchase with invoice discount failed: %v", err)
	}
	if res.Total != 356890 || res.Due != 356890 {
		t.Fatalf("purchase total/due = %d/%d, want 356890/356890", res.Total, res.Due)
	}

	var invoiceDiscount, discountTotal int64
	if err := db.QueryRow(
		`SELECT invoice_discount_total, discount_total FROM purchases WHERE id = ?`, res.PurchaseID,
	).Scan(&invoiceDiscount, &discountTotal); err != nil {
		t.Fatal(err)
	}
	if invoiceDiscount != 100 || discountTotal != 100 {
		t.Fatalf("header discounts = %d/%d, want 100/100", invoiceDiscount, discountTotal)
	}

	rows, err := db.Query(
		`SELECT invoice_discount_allocated, line_tax, line_total
		   FROM purchase_items WHERE purchase_id = ? ORDER BY line_order`, res.PurchaseID,
	)
	if err != nil {
		t.Fatal(err)
	}
	wantShares := []int64{33, 33, 34}
	var taxSum, lineTotalSum int64
	for i := range wantShares {
		var share, lineTax, lineTotal int64
		if !rows.Next() {
			rows.Close()
			t.Fatalf("missing purchase item %d", i)
		}
		if err := rows.Scan(&share, &lineTax, &lineTotal); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if share != wantShares[i] {
			rows.Close()
			t.Fatalf("allocation[%d] = %d, want %d", i, share, wantShares[i])
		}
		taxSum += lineTax
		lineTotalSum += lineTotal
	}
	if rows.Next() {
		rows.Close()
		t.Fatal("unexpected extra purchase item")
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if taxSum != 26990 || lineTotalSum != 326890 {
		t.Fatalf("tax/line total = %d/%d, want 26990/326890", taxSum, lineTotalSum)
	}

	var inventoryValue int64
	for _, productID := range products {
		_, value, err := costing.New(db).StockValue(ctx, productID)
		if err != nil {
			t.Fatal(err)
		}
		inventoryValue += value
	}
	if inventoryValue != 329900 {
		t.Fatalf("inventory value = %d, want 329900 (net goods 299900 + landed 30000)", inventoryValue)
	}
	if got := balanceOf(t, db, "1301"); got != 329900 {
		t.Fatalf("inventory account 1301 = %d, want 329900", got)
	}
	if got := balanceOf(t, db, "2101"); got != -356890 {
		t.Fatalf("payable account 2101 = %d, want credit 356890", got)
	}

	var payableOriginal, payableBalance int64
	if err := db.QueryRow(
		`SELECT original_amount, balance FROM payables WHERE source_document_id = ?`, res.PurchaseID,
	).Scan(&payableOriginal, &payableBalance); err != nil {
		t.Fatal(err)
	}
	if payableOriginal != res.Total || payableBalance != res.Total {
		t.Fatalf("payable original/balance = %d/%d, invoice total %d", payableOriginal, payableBalance, res.Total)
	}
}
