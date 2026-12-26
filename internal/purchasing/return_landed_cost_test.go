package purchasing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// برگشت خرید باید سهم هزینهٔ جانبی قلم برگشتی را هم از بدهی تأمین‌کننده کم کند
// تا اختلاف ساختگی «نرخ فاکتور − بهای انبار» در ۶۰۰۱ ثبت نشود (Migration 0050).
func TestPurchaseReturnIncludesLandedCostShare(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RET-LANDED", "کالای برگشت با هزینه جانبی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده هزینه جانبی")

	// ۲ × ۱۰۰۰ + ۲۰۰ کرایه = ۲۲۰۰ بدهی؛ بهای هر واحد انبار = ۱۱۰۰
	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 1000}},
		LandedCost:    200,
	})
	if err != nil {
		t.Fatalf("post purchase with landed cost: %v", err)
	}
	var itemID string
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
		t.Fatalf("load purchase item: %v", err)
	}

	result, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("return purchase item: %v", err)
	}
	if result.ReturnTotal != 1100 {
		t.Fatalf("return total must include the 100 landed share (1000+100=1100), got %d", result.ReturnTotal)
	}
	if result.RemovedValue != 1100 {
		t.Fatalf("removed inventory value must be 1100, got %d", result.RemovedValue)
	}

	var landedReversed int64
	if err := db.QueryRowContext(ctx,
		`SELECT landed_cost_reversed FROM purchase_return_items LIMIT 1`).Scan(&landedReversed); err != nil {
		t.Fatalf("read landed_cost_reversed: %v", err)
	}
	if landedReversed != 100 {
		t.Fatalf("landed_cost_reversed = %d, want 100", landedReversed)
	}

	net := func(code string) int64 {
		t.Helper()
		var v int64
		if err := db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
			   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
			  WHERE jl.account_code = ? AND je.status = 'posted'`, code).Scan(&v); err != nil {
			t.Fatalf("read account %s: %v", code, err)
		}
		return v
	}
	if got := net("6001"); got != 0 {
		t.Fatalf("no artificial valuation variance may remain on 6001, got %d", got)
	}
	if got := net("2101"); got != -1100 {
		t.Fatalf("payables must be reduced by the full invoice share 1100, got %d", got)
	}
	if got := net("1301"); got != 1100 {
		t.Fatalf("inventory must be 1100 after returning one of two units, got %d", got)
	}

	var payableBalance int64
	if err := db.QueryRowContext(ctx,
		`SELECT balance FROM payables WHERE source_document_id = ?`, purchase.PurchaseID).
		Scan(&payableBalance); err != nil {
		t.Fatalf("read payable: %v", err)
	}
	if payableBalance != 1100 {
		t.Fatalf("supplier payable must be 1100, got %d", payableBalance)
	}
}
