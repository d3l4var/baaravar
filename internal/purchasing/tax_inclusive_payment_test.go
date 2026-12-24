package purchasing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestPurchaseAcceptsFullPaymentIncludingTax(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-PURCHASE-TAX-PAY", "کالای مالیات‌دار", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	result, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100, Tax: 9}},
		PaidTotal: 109,
	})
	if err != nil {
		t.Fatalf("post tax-inclusive fully paid purchase: %v", err)
	}
	if result.Total != 109 || result.Due != 0 {
		t.Fatalf("expected total 109 and no due, got total=%d due=%d", result.Total, result.Due)
	}

	var balance int64
	if err := db.QueryRowContext(ctx,
		"SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'",
	).Scan(&balance); err != nil {
		t.Fatalf("read cash balance: %v", err)
	}
	if balance != -109 {
		t.Fatalf("expected cash balance to decrease by full tax-inclusive payment 109, got %d", balance)
	}
}
