package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/stocktake"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// ادعای ADR-005 قلم ۶: انبارگردانی مکان‌محور — عکس فوری و شمارش به تفکیک
// (کالا، مکان دارایی)، مرز گردش هر جفت جدا، و ثبت مغایرت هر مکان به همان مکان
// (کسری قرنطینه = حذف با انتقال ارزش همان مکان به ۵۴۰۱، نه فروش).
func TestLocationScopedStocktake(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-STK-"+method, "کالای انبارگردانی", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری STK")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده STK")

			// ۱۰ واحد ۱۰۰۰ ریال در انبار اصلی
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			// فروش نسیه ۳ واحد → main = 7
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 2500}},
			})
			if err != nil {
				t.Fatalf("credit sale: %v", err)
			}
			var saleItemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
				t.Fatalf("load sale item: %v", err)
			}
			// برگشت معیوب ۲ واحد → main = 7، quarantine = 2 (ارزش ۲۰۰۰)
			if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "defective"}},
			}); err != nil {
				t.Fatalf("defective return: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			svc := stocktake.New(db)
			take, err := svc.Create(ctx, testsupport.FinancialDate, "شمارش مکان‌محور")
			if err != nil {
				t.Fatalf("create stocktake: %v", err)
			}
			expected := map[string]int64{}
			for _, it := range take.Items {
				if it.ProductID == productID {
					expected[it.LocationID] = it.ExpectedQty
				}
			}
			if expected["loc-main"] != 7 || expected["loc-quarantine"] != 2 {
				t.Fatalf("snapshot by location = %v, want main=7 quarantine=2", expected)
			}

			// گردش هم‌زمان فقط در انبار اصلی: فروش ۱ واحد پس از عکس فوری.
			// انتظار قرنطینه نباید تغییر کند.
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 2500}},
			}); err != nil {
				t.Fatalf("concurrent sale: %v", err)
			}
			// شمارش: main = 5 (انتظار در لحظهٔ شمارش 6 → مغایرت -1)، quarantine = 1 (مغایرت -1)
			if err := svc.SetCountAndUnitCostAt(ctx, take.Header.ID, productID, "loc-main", 5, nil); err != nil {
				t.Fatalf("set main count: %v", err)
			}
			if err := svc.SetCountAndUnitCostAt(ctx, take.Header.ID, productID, "loc-quarantine", 1, nil); err != nil {
				t.Fatalf("set quarantine count: %v", err)
			}
			detail, err := svc.Detail(ctx, take.Header.ID)
			if err != nil {
				t.Fatalf("detail: %v", err)
			}
			byLoc := map[string]stocktake.Item{}
			for _, it := range detail.Items {
				if it.ProductID == productID {
					byLoc[it.LocationID] = it
				}
			}
			if byLoc["loc-main"].ExpectedQty != 6 || byLoc["loc-main"].Difference != -1 {
				t.Fatalf("main at count = expected %d diff %d, want 6/-1",
					byLoc["loc-main"].ExpectedQty, byLoc["loc-main"].Difference)
			}
			if byLoc["loc-quarantine"].ExpectedQty != 2 || byLoc["loc-quarantine"].Difference != -1 {
				t.Fatalf("quarantine at count = expected %d diff %d, want 2/-1 (main sale must not move it)",
					byLoc["loc-quarantine"].ExpectedQty, byLoc["loc-quarantine"].Difference)
			}

			posted, err := svc.Post(ctx, take.Header.ID)
			if err != nil {
				t.Fatalf("post stocktake: %v", err)
			}
			if posted.Header.Status != "posted" {
				t.Fatalf("status = %s, want posted", posted.Header.Status)
			}

			mainQty, mainValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-main")
			if err != nil {
				t.Fatalf("main location value: %v", err)
			}
			qQty, qValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
			if err != nil {
				t.Fatalf("quarantine location value: %v", err)
			}
			if mainQty != 5 || mainValue != 5000 {
				t.Fatalf("main after post = %d/%d, want 5/5000", mainQty, mainValue)
			}
			if qQty != 1 || qValue != 1000 {
				t.Fatalf("quarantine after post = %d/%d, want 1/1000 (counted 1 of 2)", qQty, qValue)
			}
			if got := glNetOf(t, db, "1301"); got != 6000 {
				t.Fatalf("1301 = %d, want 6000 (5000 main + 1000 quarantine)", got)
			}
			if got := glNetOf(t, db, "5401"); got != 2000 {
				t.Fatalf("5401 = %d, want 2000 (1000 main shrink + 1000 quarantine shrink)", got)
			}
			// هر مکان فقط مغایرت خودش را گرفت: main -1 و quarantine -1
			var mainAdj, qAdj int64
			if err := db.QueryRow(`SELECT COALESCE(SUM(sm.quantity_delta),0) FROM stock_movements sm
				JOIN stock_documents sd ON sd.id = sm.stock_document_id
				WHERE sd.document_type IN ('adjustment_out','adjustment_in','damage')
				  AND sm.product_id = ? AND sm.stock_location_id = 'loc-main'`, productID).Scan(&mainAdj); err != nil {
				t.Fatalf("read main adjustments: %v", err)
			}
			if err := db.QueryRow(`SELECT COALESCE(SUM(sm.quantity_delta),0) FROM stock_movements sm
				JOIN stock_documents sd ON sd.id = sm.stock_document_id
				WHERE sd.document_type IN ('adjustment_out','adjustment_in','damage')
				  AND sm.product_id = ? AND sm.stock_location_id = 'loc-quarantine'`, productID).Scan(&qAdj); err != nil {
				t.Fatalf("read quarantine adjustments: %v", err)
			}
			if mainAdj != -1 || qAdj != -1 {
				t.Fatalf("adjustment deltas main=%d quarantine=%d, want -1/-1", mainAdj, qAdj)
			}
			testsupport.AssertInvariants(t, db)

			// شمارش دوم: اضافه‌شمارش قرنطینه. یک برگشت معیوب دیگر → quarantine = 2؛
			// شمارش قرنطینه 3 → +1 با آخرین قیمت خرید ۱۰۰۰ در همان مکان.
			if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "defective"}},
			}); err != nil {
				t.Fatalf("second defective return: %v", err)
			}
			take2, err := svc.Create(ctx, testsupport.FinancialDate, "شمارش دوم")
			if err != nil {
				t.Fatalf("create second stocktake: %v", err)
			}
			if err := svc.SetCountAndUnitCostAt(ctx, take2.Header.ID, productID, "loc-quarantine", 3, nil); err != nil {
				t.Fatalf("set quarantine overage: %v", err)
			}
			if _, err := svc.Post(ctx, take2.Header.ID); err != nil {
				t.Fatalf("post second stocktake: %v", err)
			}
			mainQty, mainValue, err = costing.New(db).LocationStockValue(ctx, productID, "loc-main")
			if err != nil {
				t.Fatalf("main location value after second: %v", err)
			}
			qQty, qValue, err = costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
			if err != nil {
				t.Fatalf("quarantine location value after second: %v", err)
			}
			if mainQty != 5 || mainValue != 5000 {
				t.Fatalf("main after second stocktake = %d/%d, want 5/5000 (untouched)", mainQty, mainValue)
			}
			if qQty != 3 || qValue != 3000 {
				t.Fatalf("quarantine after overage = %d/%d, want 3/3000", qQty, qValue)
			}
			if got := glNetOf(t, db, "1301"); got != 8000 {
				t.Fatalf("1301 = %d, want 8000", got)
			}
			if got := glNetOf(t, db, "5401"); got != 1000 {
				t.Fatalf("5401 = %d, want 1000 (2000 shrink − 1000 quarantine overage credit)", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// سیاست مکان تعدیل انبار: خسارت/کسری در قرنطینه با WriteOff مجاز است (ارزش
// همان مکان به ۵۴۰۱)، اما loc-waste (غیردارایی) برای هر تعدیلی رد می‌شود.
func TestStockAdjustmentLocationPolicy(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-ADJ-"+method, "کالای تعدیل مکان", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری ADJ")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ADJ")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2500}},
			})
			if err != nil {
				t.Fatalf("sale: %v", err)
			}
			var saleItemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
				t.Fatalf("load sale item: %v", err)
			}
			if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "defective"}},
			}); err != nil {
				t.Fatalf("defective return: %v", err)
			}

			// خسارت در قرنطینه: مجاز و با ارزش همان مکان
			if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
				Kind: stockadj.KindDamage, ProductID: productID, Quantity: 1,
				FinancialDate: testsupport.FinancialDate, Reason: "ضایعات قرنطینه",
				LocationID: "loc-quarantine",
			}); err != nil {
				t.Fatalf("damage at quarantine: %v", err)
			}
			qQty, qValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
			if err != nil {
				t.Fatalf("quarantine value: %v", err)
			}
			if qQty != 0 || qValue != 0 {
				t.Fatalf("quarantine after damage = %d/%d, want 0/0", qQty, qValue)
			}
			if got := glNetOf(t, db, "5401"); got != 1000 {
				t.Fatalf("5401 = %d, want 1000", got)
			}
			testsupport.AssertInvariants(t, db)

			// loc-waste مکان دارایی نیست: هر تعدیلی باید رد شود
			for _, kind := range []stockadj.Kind{stockadj.KindDamage, stockadj.KindOut, stockadj.KindIn} {
				req := stockadj.Request{
					Kind: kind, ProductID: productID, Quantity: 1, UnitCost: 1000,
					FinancialDate: testsupport.FinancialDate, Reason: "تست ضایعات",
					LocationID: "loc-waste",
				}
				if _, err := stockadj.New(db).Create(ctx, req); err == nil {
					t.Fatalf("%s at loc-waste must be rejected", kind)
				}
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}
