package review_test

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUD-042: گزارش فروش به تفکیک کالا/دسته، مقدار فروش را در واحد پایه و مقدار
// برگشت را در واحد انتخابی جمع می‌زد؛ برای فروش/برگشت بسته‌ای مقدار خالص نادرست
// می‌شد (۱۸۰۰ گرم فروش − ۱ بسته برگشت = ۱۷۹۹ به‌جای ۹۰۰).
func TestAUD042ProductSalesReportUsesBaseReturnQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-AUD42", Name: "شکر بسته‌ای AUD42", BaseUnitID: "unit-gram",
		CostMethod: costing.MethodMovingAverage, MinStock: 0,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	pkgRowID, err := products.New(db).AddUnit(ctx, p.ID, "unit-piece", 900, 1, nil, nil)
	if err != nil {
		t.Fatalf("cannot add package unit: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD42"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: p.ID, Quantity: 5000, UnitPrice: 100}},
		PaidTotal:     500000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{
			ProductID: p.ID, ProductUnitID: pkgRowID, Quantity: 2, UnitPrice: 150000,
		}},
		PaidTotal: 300000,
	})
	if err != nil {
		t.Fatalf("cannot sell packages: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	// برگشت ۱ بسته (۹۰۰ گرم) از ۲ بسته
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return package: %v", err)
	}

	rows, err := reporting.New(db).SalesByProduct(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot build product sales report: %v", err)
	}
	var found bool
	for _, r := range rows {
		if r.ProductID != p.ID {
			continue
		}
		found = true
		if r.QuantitySold != 900 {
			t.Fatalf("QuantitySold must be 900 base grams (1800 sold - 900 returned), got %d", r.QuantitySold)
		}
		if r.Revenue != 300000 || r.Returns != 150000 || r.NetRevenue != 150000 {
			t.Fatalf("revenue/returns/netRevenue must be 300000/150000/150000, got %d/%d/%d",
				r.Revenue, r.Returns, r.NetRevenue)
		}
		if r.COGS != 90000 {
			t.Fatalf("net COGS must be 90000, got %d", r.COGS)
		}
	}
	if !found {
		t.Fatal("product row missing from sales report")
	}

	cats, err := reporting.New(db).ProfitByCategory(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot build category report: %v", err)
	}
	var catFound bool
	for _, c := range cats {
		if c.QuantitySold == 0 && c.Revenue == 0 {
			continue
		}
		catFound = true
		if c.QuantitySold != 900 {
			t.Fatalf("category QuantitySold must be 900, got %d", c.QuantitySold)
		}
	}
	if !catFound {
		t.Fatal("category row missing from profit report")
	}
}

// AUD-043: گزارش کالاهای نزدیک انقضا ارزش انبار کالای میانگین موزون را همیشه
// صفر نشان می‌داد، چون فقط cost_layers را جمع می‌زد.
func TestAUD043ExpiringSoonStockValueForMovingAverage(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD43", "ماست نزدیک انقضا AUD43", costing.MethodMovingAverage)
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD43"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 5000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	expiry := time.Now().In(time.Local).AddDate(0, 0, 2).Format("2006-01-02")
	if _, err := db.Exec(`UPDATE products SET expiry_date = ? WHERE id = ?`, expiry, productID); err != nil {
		t.Fatalf("cannot set expiry: %v", err)
	}
	rows, err := reporting.New(db).ExpiringSoon(ctx, 7)
	if err != nil {
		t.Fatalf("cannot list expiring products: %v", err)
	}
	var found bool
	for _, r := range rows {
		if r.ProductID != productID {
			continue
		}
		found = true
		if r.StockValue != 50000 {
			t.Fatalf("expiring report StockValue for moving_average must be 50000, got %d", r.StockValue)
		}
	}
	if !found {
		t.Fatal("expiring product not found")
	}
}
