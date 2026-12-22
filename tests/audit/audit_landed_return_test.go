package audit_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUDIT-014: purchase return must reverse the landed-cost share that was
// capitalized into the payable (purchase.posted credits 2101 with total
// including landed cost). Returning the whole invoice must clear 2101 and
// the supplier payable, and must not book a phantom loss in 6001.
func TestPurchaseReturnReversesLandedCostShare(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	for _, kv := range [][2]string{{"enabled", "1"}, {"rate_bp", "900"}} {
		if _, err := db.Exec(
			`INSERT INTO settings (id, category, key, value, created_at, updated_at)
			 VALUES (?, 'tax', ?, ?, 1, 1)
			 ON CONFLICT(category, key) DO UPDATE SET value = excluded.value`,
			"audit-landed-tax-"+kv[0], kv[0], kv[1],
		); err != nil {
			t.Fatalf("cannot configure tax: %v", err)
		}
	}
	productID := testsupport.CreateProduct(t, db, "SKU-AUD-LANDED", "کالای حمل", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده حمل")

	res, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 100000}},
		LandedCost:    100000,
	})
	if err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	// 10 × 100,000 = 1,000,000 + tax 90,000 + landed 100,000 = 1,190,000
	if res.Total != 1190000 {
		t.Fatalf("purchase total = %d, want 1190000", res.Total)
	}

	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, res.PurchaseID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	ret, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		IdempotencyKey: "audit-landed-return-1",
		PurchaseID:     res.PurchaseID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 10}},
	})
	if err != nil {
		t.Fatalf("purchase return failed: %v", err)
	}
	t.Logf("return total=%d removed=%d", ret.ReturnTotal, ret.RemovedValue)

	if got := ledgerBalance(t, db, "1301"); got != 0 {
		t.Fatalf("inventory 1301 after full return = %d, want 0", got)
	}
	if got := ledgerBalance(t, db, "2101"); got != 0 {
		t.Fatalf("payable 2101 after full return = %d, want 0 (landed cost share left behind)", got)
	}
	if got := ledgerBalance(t, db, "6001"); got != 0 {
		t.Fatalf("valuation adjustment 6001 after full return = %d, want 0", got)
	}
	var payableBalance int64
	if err := db.QueryRow(`SELECT COALESCE(balance, 0) FROM payables WHERE source_document_id = ?`, res.PurchaseID).Scan(&payableBalance); err != nil {
		t.Fatal(err)
	}
	if payableBalance != 0 {
		t.Fatalf("supplier payable balance after full return = %d, want 0", payableBalance)
	}
	bal, err := accounting.New(db).Balance(ctx, "2101", testsupport.CloseDate)
	if err != nil {
		t.Fatal(err)
	}
	if bal != 0 {
		t.Fatalf("accounting balance 2101 = %d, want 0", bal)
	}
	assertCoreInvariants(t, db)
}
