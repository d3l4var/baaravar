package sales_test

import (
	"context"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestReturnRejectsDuplicateLinesWhoseAggregateExceedsSoldQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	productID := testsupport.CreateProduct(t, db, "SKU-RETURN-DUP", "کالای برگشتی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed purchase: %v", err)
	}

	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1500}},
		PaidTotal:     15000,
	})
	if err != nil {
		t.Fatalf("post sale: %v", err)
	}

	var saleItemID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM sale_items WHERE sale_id = ?", sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}

	_, err = sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{
			{SaleItemID: saleItemID, Quantity: 6, QualityStatus: "sellable"},
			{SaleItemID: saleItemID, Quantity: 5, QualityStatus: "defective"},
		},
	})
	if err == nil {
		t.Fatal("expected aggregate return quantity 11 to be rejected for a sale of 10")
	}
	if !domainerrors.Is(err, domainerrors.CodeReturnExceedsOrig) {
		t.Fatalf("expected return-exceeds-original error, got %v", err)
	}

	var returned, returns int64
	if err := db.QueryRowContext(ctx, "SELECT returned_quantity FROM sale_items WHERE id = ?", saleItemID).Scan(&returned); err != nil {
		t.Fatalf("read returned quantity: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sales_returns WHERE original_sale_id = ?", sale.SaleID).Scan(&returns); err != nil {
		t.Fatalf("count return documents: %v", err)
	}
	if returned != 0 || returns != 0 {
		t.Fatalf("rejected return must have no effects; returned=%d return_docs=%d", returned, returns)
	}
}
