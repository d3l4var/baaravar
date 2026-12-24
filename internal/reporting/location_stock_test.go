package reporting_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestStockReportsSeparateSellableQuarantineAndScrapQuantities(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-LOCATION-STOCK", "کالای تفکیک محل", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("seed stock: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 1000}},
		PaidTotal:     3000,
	})
	if err != nil {
		t.Fatalf("post sale: %v", err)
	}
	var saleItemID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM sale_items WHERE sale_id = ?", sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{
			{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "defective"},
			{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "unsellable"},
		},
	}); err != nil {
		t.Fatalf("return defective and scrap units: %v", err)
	}

	rows, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("read stock report: %v", err)
	}
	var found bool
	for _, row := range rows {
		if row.ProductID == productID {
			found = true
			if row.Quantity != 7 || row.QuarantineQuantity != 1 || row.ScrapQuantity != 1 || row.PhysicalQuantity != 9 {
				t.Fatalf("stock locations not separated: sellable=%d quarantine=%d scrap=%d physical=%d",
					row.Quantity, row.QuarantineQuantity, row.ScrapQuantity, row.PhysicalQuantity)
			}
		}
	}
	if !found {
		t.Fatal("product missing from stock report")
	}

	detail, err := products.New(db).Detail(ctx, productID)
	if err != nil {
		t.Fatalf("read product detail: %v", err)
	}
	if detail.Quantity != 7 || detail.QuarantineQuantity != 1 || detail.ScrapQuantity != 1 || detail.PhysicalQuantity != 9 {
		t.Fatalf("product detail locations not separated: sellable=%d quarantine=%d scrap=%d physical=%d",
			detail.Quantity, detail.QuarantineQuantity, detail.ScrapQuantity, detail.PhysicalQuantity)
	}

	// Quarantined goods remain an inventory asset, but unsellable returns
	// must be written off to 5401 instead of remaining in account 1301.
	inventoryValue, err := accounting.New(db).Balance(ctx, "1301", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("read inventory asset: %v", err)
	}
	if inventoryValue != 8000 {
		t.Fatalf("inventory asset must exclude the 1000-riyal scrap return while retaining quarantine value; got %d, want 8000", inventoryValue)
	}
	wasteExpense, err := accounting.New(db).Balance(ctx, "5401", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("read waste/write-off expense: %v", err)
	}
	if wasteExpense != 1000 {
		t.Fatalf("scrap return write-off must debit 5401 by 1000, got %d", wasteExpense)
	}
}
