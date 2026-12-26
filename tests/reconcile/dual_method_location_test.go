package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// TestDualMethodLocationValuationMatrix (ADR-005 فاز ۴، بخشی): همان سناریوی
// ترکیبی — موجودی اولیه، خرید، فروش، برگشت معیوب و قابل فروش، فروش دوباره و
// ضایعات — زیر هر دو روش بهای تمام‌شده اجرا و در هر گام نامتغیرها (شامل تطبیق
// مقدار و ارزش مکان‌محور) بررسی می‌شود؛ ارزش گزارش‌شدهٔ هر مکان با موتور
// مکان‌محور برابر است.
func TestDualMethodLocationValuationMatrix(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-DUAL-"+method, "کالای دو روش", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری دو روش")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده دو روش")

			if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
				Kind: stockadj.KindOpening, ProductID: productID, Quantity: 2, UnitCost: 100,
				FinancialDate: testsupport.FinancialDate, Reason: "موجودی اول دوره",
			}); err != nil {
				t.Fatalf("opening: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 100}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 200}},
			})
			if err != nil {
				t.Fatalf("sale: %v", err)
			}
			if sale.Cost != 300 {
				t.Fatalf("sale cost = %d, want 300", sale.Cost)
			}
			testsupport.AssertInvariants(t, db)

			var itemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
				t.Fatalf("load sale item: %v", err)
			}
			for _, quality := range []string{"defective", "sellable"} {
				if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
					SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
					Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: quality}},
				}); err != nil {
					t.Fatalf("return %s: %v", quality, err)
				}
				testsupport.AssertInvariants(t, db)
			}

			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 200}},
			}); err != nil {
				t.Fatalf("second sale: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
				Kind: stockadj.KindDamage, ProductID: productID, Quantity: 1,
				FinancialDate: testsupport.FinancialDate, Reason: "ضایعات",
			}); err != nil {
				t.Fatalf("damage: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			// ارزش هر مکان: main 1×100، quarantine 1×100، 1301 = 200 = 5401 write-off 100.
			rows, err := reporting.New(db).StockOnHand(ctx)
			if err != nil {
				t.Fatalf("stock on hand: %v", err)
			}
			var row reporting.StockRow
			for _, r := range rows {
				if r.ProductID == productID {
					row = r
				}
			}
			if row.MainValue != 100 || row.QuarantineValue != 100 || row.Value != 200 {
				t.Fatalf("reported per-location values main/quarantine/total = %d/%d/%d, want 100/100/200",
					row.MainValue, row.QuarantineValue, row.Value)
			}
			mQty, mValue, err := costing.New(db).LocationStockValue(ctx, productID, costing.LocationMain)
			if err != nil {
				t.Fatalf("main location value: %v", err)
			}
			qQty, qValue, err := costing.New(db).LocationStockValue(ctx, productID, costing.LocationQuarantine)
			if err != nil {
				t.Fatalf("quarantine location value: %v", err)
			}
			if mQty != 1 || mValue != 100 || qQty != 1 || qValue != 100 {
				t.Fatalf("engine location values main=%d/%d quarantine=%d/%d, want 1/100 and 1/100",
					mQty, mValue, qQty, qValue)
			}
			if got := glNetOf(t, db, "1301"); got != 200 {
				t.Fatalf("1301 = %d, want 200", got)
			}
			if got := glNetOf(t, db, "5401"); got != 100 {
				t.Fatalf("5401 = %d, want 100 (damage write-off)", got)
			}
		})
	}
}
