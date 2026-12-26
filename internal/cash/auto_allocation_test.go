package cash_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestReceiptWithoutExplicitAllocationsSettlesOldestOpenReceivable(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CASH-AUTO", "کالای تسویه خودکار", costing.MethodMovingAverage)
	contactID := testsupport.CreateSupplier(t, db, "طرف حساب آزمون")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: contactID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: contactID, FinancialDate: testsupport.FinancialDate,
		Items:     []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 1500}},
		PaidTotal: 0,
	})
	if err != nil {
		t.Fatalf("post credit sale: %v", err)
	}

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: contactID, Amount: sale.Due,
		FinancialDate: testsupport.FinancialDate, Description: "automatic oldest-first allocation",
	}); err != nil {
		t.Fatalf("receive payment without explicit allocations: %v", err)
	}

	var balance int64
	var status string
	if err := db.QueryRowContext(ctx,
		"SELECT balance, status FROM receivables WHERE source_document_id = ?", sale.SaleID,
	).Scan(&balance, &status); err != nil {
		t.Fatalf("read receivable: %v", err)
	}
	if balance != 0 || status != "settled" {
		t.Fatalf("expected receivable settled automatically, balance=%d status=%s", balance, status)
	}
}
