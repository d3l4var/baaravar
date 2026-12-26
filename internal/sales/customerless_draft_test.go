package sales_test

import (
	"context"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestCustomerlessCreditSaleCanBeDraftedButNotPosted(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CUSTOMERLESS-DRAFT", "کالای پیش‌نویس نسیه", costing.MethodMovingAverage)

	service := sales.New(db)
	saleID, _, err := service.CreateDraft(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 1000}},
		PaidTotal:     0,
	})
	if err != nil {
		t.Fatalf("customerless credit sale should be draftable: %v", err)
	}
	if _, err := service.PostDraft(ctx, saleID); err == nil || !strings.Contains(err.Error(), "مشتری") {
		t.Fatalf("posting a credit sale without a customer must be rejected with customer validation, got %v", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, "SELECT document_status FROM sales WHERE id = ?", saleID).Scan(&status); err != nil {
		t.Fatalf("read draft status: %v", err)
	}
	if status != "draft" {
		t.Fatalf("failed posting must preserve draft, got %s", status)
	}
}
