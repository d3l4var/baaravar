package reconcile_test

import (
	"context"
	"database/sql"
	"math/rand"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/stocktransfer"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// R26: توالی تصادفی بلندتر (۶۰ گام) با عملیات مکان‌محور — خرید، فروش نسیه،
// برگشت با هر سه کیفیت (سالم/معیوب/ضایعات)، برگشت خرید، دریافت وجه، انتقال
// main↔quarantine و خسارت — تحت هر دو روش بهای تمام‌شده؛ نامتغیرها پس از هر
// گام (از جمله تطبیق مقدار/ارزش هر مکان) بررسی می‌شوند.
func TestScenarioR26LongRandomizedLocationSequence(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R26-"+method, "کالای R26", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R26")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R26")

			type docItem struct {
				id        string
				remaining int64
			}
			var purchaseItems, saleItems []*docItem

			locationQty := func(location string) int64 {
				t.Helper()
				var qty int64
				if err := db.QueryRow(`SELECT COALESCE(SUM(quantity_balance),0) FROM stock_balances
					WHERE product_id = ? AND stock_location_id = ?`, productID, location).Scan(&qty); err != nil && err != sql.ErrNoRows {
					t.Fatalf("read stock at %s: %v", location, err)
				}
				return qty
			}
			rng := rand.New(rand.NewSource(20261225))
			pickOpen := func(items []*docItem) *docItem {
				var open []*docItem
				for _, it := range items {
					if it.remaining > 0 {
						open = append(open, it)
					}
				}
				if len(open) == 0 {
					return nil
				}
				return open[rng.Intn(len(open))]
			}

			for step := 0; step < 60; step++ {
				op := rng.Intn(9)
				mainQty, quarantineQty := locationQty("loc-main"), locationQty("loc-quarantine")
				switch {
				case op == 1 && mainQty < 1: // فروش نیازمند موجودی main
					op = 0
				case op == 2 && len(saleItems) == 0:
					op = 0
				case op == 3 && (len(purchaseItems) == 0 || mainQty < 1):
					op = 0
				case op == 6 && mainQty < 1:
					op = 0
				case op == 7 && quarantineQty < 1:
					op = 0
				case op == 8 && mainQty < 1:
					op = 0
				}
				switch op {
				case 0:
					qty := int64(1 + rng.Intn(3))
					price := int64(1000 + 100*rng.Intn(6))
					req := purchasing.PurchaseRequest{
						SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
						Items: []purchasing.Item{{ProductID: productID, Quantity: qty, UnitPrice: price}},
					}
					if rng.Intn(3) == 0 {
						req.LandedCost = int64(rng.Intn(8))
					}
					if _, err := purchasing.New(db).Post(ctx, req); err != nil {
						t.Fatalf("step %d purchase: %v", step, err)
					}
					var pi string
					if err := db.QueryRow(`SELECT id FROM purchase_items ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&pi); err != nil {
						t.Fatalf("step %d load purchase item: %v", step, err)
					}
					purchaseItems = append(purchaseItems, &docItem{id: pi, remaining: qty})
				case 1:
					qty := int64(1 + rng.Intn(2))
					if mainQty < qty {
						qty = mainQty
					}
					sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
						CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
						Items: []sales.Item{{ProductID: productID, Quantity: qty, UnitPrice: 2500}},
					})
					if err != nil {
						t.Fatalf("step %d credit sale: %v", step, err)
					}
					var si string
					if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&si); err != nil {
						t.Fatalf("step %d load sale item: %v", step, err)
					}
					saleItems = append(saleItems, &docItem{id: si, remaining: qty})
				case 2:
					target := pickOpen(saleItems)
					if target == nil {
						continue
					}
					quality := []string{"sellable", "defective", "unsellable"}[rng.Intn(3)]
					var saleID string
					if err := db.QueryRow(`SELECT sale_id FROM sale_items WHERE id = ?`, target.id).Scan(&saleID); err != nil {
						t.Fatalf("step %d load sale id: %v", step, err)
					}
					if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
						SaleID: saleID, FinancialDate: testsupport.FinancialDate,
						CashAccountID: "bank-main",
						Items:         []sales.ReturnItem{{SaleItemID: target.id, Quantity: 1, QualityStatus: quality}},
					}); err != nil {
						t.Fatalf("step %d sale return (%s): %v", step, quality, err)
					}
					target.remaining--
				case 3:
					target := pickOpen(purchaseItems)
					if target == nil {
						continue
					}
					var purchaseID string
					if err := db.QueryRow(`SELECT purchase_id FROM purchase_items WHERE id = ?`, target.id).Scan(&purchaseID); err != nil {
						t.Fatalf("step %d load purchase id: %v", step, err)
					}
					if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
						PurchaseID: purchaseID, FinancialDate: testsupport.FinancialDate,
						Items: []purchasing.ReturnItem{{PurchaseItemID: target.id, Quantity: 1}},
					}); err != nil {
						t.Fatalf("step %d purchase return: %v", step, err)
					}
					target.remaining--
				case 4:
					if _, err := cash.New(db).Receive(ctx, cash.Request{
						CashAccountID: "cash-main", ContactID: customerID,
						Amount: int64(500 + 100*rng.Intn(8)), FinancialDate: testsupport.FinancialDate,
					}); err != nil {
						t.Fatalf("step %d receipt: %v", step, err)
					}
				case 5:
					// بدون عملیات انباری (گام آرام برای تنوع توالی)
				case 6:
					if _, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
						ProductID: productID, FromLocationID: "loc-main", ToLocationID: "loc-quarantine",
						Quantity: 1, FinancialDate: testsupport.FinancialDate, Reason: "انتقال آزمایشی",
					}); err != nil {
						t.Fatalf("step %d transfer to quarantine: %v", step, err)
					}
				case 7:
					if _, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
						ProductID: productID, FromLocationID: "loc-quarantine", ToLocationID: "loc-main",
						Quantity: 1, FinancialDate: testsupport.FinancialDate, Reason: "بازگشت آزمایشی",
					}); err != nil {
						t.Fatalf("step %d transfer to main: %v", step, err)
					}
				case 8:
					if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
						Kind: stockadj.KindDamage, ProductID: productID, Quantity: 1,
						FinancialDate: testsupport.FinancialDate, Reason: "خسارت آزمایشی",
					}); err != nil {
						t.Fatalf("step %d damage: %v", step, err)
					}
				}
				testsupport.AssertInvariants(t, db)
			}

			// پایان توالی: جمع ارزش مکان‌ها با ۱۳۰۱ برابر است و هیچ لایه/میانگین یتیمی نیست.
			mainQty, mainValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-main")
			if err != nil {
				t.Fatalf("main location value: %v", err)
			}
			qQty, qValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
			if err != nil {
				t.Fatalf("quarantine location value: %v", err)
			}
			if mainQty < 0 || qQty < 0 {
				t.Fatalf("negative location quantity at end: main=%d quarantine=%d", mainQty, qQty)
			}
			if got := glNetOf(t, db, "1301"); got != mainValue+qValue {
				t.Fatalf("1301 = %d, want sum of location values %d+%d=%d", got, mainValue, qValue, mainValue+qValue)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}
