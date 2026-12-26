package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stocktransfer"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// انتقال main→quarantine و برگشت: ارزش با همان بهای دفتری جابه‌جا می‌شود،
// ۱۳۰۱ و سود/زیان تغییری نمی‌کنند و گزارش ارزش هر مکان درست است.
func TestTransferMainToQuarantineMovingAverage(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-TR-MA", "کالای انتقال MA", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده انتقال")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 1000}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	res, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
		ProductID: productID, FromLocationID: "loc-main", ToLocationID: "loc-quarantine",
		Quantity: 1, FinancialDate: testsupport.FinancialDate, Reason: "مشکوک به نقص",
	})
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if res.ValueMoved != 1000 {
		t.Fatalf("value moved = %d, want 1000", res.ValueMoved)
	}
	if got := glNetOf(t, db, "1301"); got != 3000 {
		t.Fatalf("1301 after transfer = %d, want 3000 (unchanged)", got)
	}
	for _, acct := range []string{"5001", "5401", "4001"} {
		if got := glNetOf(t, db, acct); got != 0 {
			t.Fatalf("account %s after transfer = %d, want 0 (no P&L effect)", acct, got)
		}
	}
	testsupport.AssertInvariants(t, db)

	rows, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("stock on hand: %v", err)
	}
	for _, r := range rows {
		if r.ProductID == productID {
			if r.MainValue != 2000 || r.QuarantineValue != 1000 || r.Value != 3000 {
				t.Fatalf("reported values main/quarantine/total = %d/%d/%d, want 2000/1000/3000",
					r.MainValue, r.QuarantineValue, r.Value)
			}
		}
	}

	// برگشت از قرنطینه به main با همان ارزش
	back, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
		ProductID: productID, FromLocationID: "loc-quarantine", ToLocationID: "loc-main",
		Quantity: 1, FinancialDate: testsupport.FinancialDate, Reason: "بازرسی مجدد",
	})
	if err != nil {
		t.Fatalf("transfer back: %v", err)
	}
	if back.ValueMoved != 1000 {
		t.Fatalf("value moved back = %d, want 1000", back.ValueMoved)
	}
	mQty, mValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-main")
	if err != nil {
		t.Fatalf("main value: %v", err)
	}
	qQty, qValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
	if err != nil {
		t.Fatalf("quarantine value: %v", err)
	}
	if mQty != 3 || mValue != 3000 || qQty != 0 || qValue != 0 {
		t.Fatalf("values after transfer back: main=%d/%d quarantine=%d/%d, want main 3/3000 quarantine 0/0",
			mQty, mValue, qQty, qValue)
	}
	testsupport.AssertInvariants(t, db)
}

// FIFO: انتقال از قدیمی‌ترین لایه مصرف می‌کند و لایهٔ مقصد همان بهای واحد و سن
// لایه را حفظ می‌کند؛ فروش loc-main هرگز از لایه‌های قرنطینه مصرف نمی‌کند.
func TestTransferFIFOPreservesLayerAgeAndNeverFeedsMainSales(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-TR-FIFO", "کالای انتقال FIFO", costing.MethodFIFO)
	customerID := testsupport.CreateCustomer(t, db, "مشتری انتقال FIFO")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده انتقال FIFO")

	for _, price := range []int64{100, 150} {
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: price}},
		}); err != nil {
			t.Fatalf("purchase @ %d: %v", price, err)
		}
	}
	var originalLayerDate string
	if err := db.QueryRow(`SELECT layer_date FROM valuation_layers
		WHERE product_id = ? AND stock_location_id = 'loc-main' AND unit_cost = 100
		ORDER BY sequence_no LIMIT 1`, productID).Scan(&originalLayerDate); err != nil {
		t.Fatalf("load original layer date: %v", err)
	}

	for i := 0; i < 2; i++ {
		if _, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
			ProductID: productID, FromLocationID: "loc-main", ToLocationID: "loc-quarantine",
			Quantity: 1, FinancialDate: testsupport.FinancialDate, Reason: "قرنطینه",
		}); err != nil {
			t.Fatalf("transfer %d: %v", i+1, err)
		}
	}
	// لایه‌های قرنطینه: دو واحد ۱۰۰ با همان تاریخ لایهٔ اصلی
	var qLayers, qValue int64
	var qUnitCost int64
	var qLayerDate string
	if err := db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(remaining_value),0), MAX(unit_cost), MIN(layer_date)
		FROM valuation_layers WHERE product_id = ? AND stock_location_id = 'loc-quarantine'`,
		productID).Scan(&qLayers, &qValue, &qUnitCost, &qLayerDate); err != nil {
		t.Fatalf("quarantine layers: %v", err)
	}
	if qLayers != 2 || qValue != 200 || qUnitCost != 100 || qLayerDate != originalLayerDate {
		t.Fatalf("quarantine layers count/value/unit/date = %d/%d/%d/%s, want 2/200/100/%s",
			qLayers, qValue, qUnitCost, qLayerDate, originalLayerDate)
	}
	testsupport.AssertInvariants(t, db)

	// فروش ۲ واحد از loc-main: فقط لایه‌های ۱۵۰ مصرف می‌شوند (COGS=300)، نه ۱۰۰های قرنطینه.
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 300}},
	})
	if err != nil {
		t.Fatalf("sale: %v", err)
	}
	if sale.Cost != 300 {
		t.Fatalf("sale COGS = %d, want 300 (must consume main 150 layers, not quarantine 100 layers)", sale.Cost)
	}
	if got := glNetOf(t, db, "1301"); got != 200 {
		t.Fatalf("1301 after sale = %d, want 200 (quarantine value only)", got)
	}
	testsupport.AssertInvariants(t, db)
}

// انتقال بیش از موجودی مکان مبدأ رد می‌شود و هیچ اثری نمی‌گذارد.
func TestTransferInsufficientStockRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-TR-INS", "کالای انتقال ناموفق", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده انتقال ۲")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	var movementsBefore int
	_ = db.QueryRow(`SELECT COUNT(*) FROM stock_movements WHERE product_id = ?`, productID).Scan(&movementsBefore)

	if _, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
		ProductID: productID, FromLocationID: "loc-main", ToLocationID: "loc-quarantine",
		Quantity: 2, FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("transfer exceeding source valuation quantity must be rejected")
	}
	var movementsAfter int
	_ = db.QueryRow(`SELECT COUNT(*) FROM stock_movements WHERE product_id = ?`, productID).Scan(&movementsAfter)
	if movementsAfter != movementsBefore {
		t.Fatalf("rejected transfer left stock movements: before=%d after=%d", movementsBefore, movementsAfter)
	}
	mQty, mValue, err := costing.New(db).LocationStockValue(ctx, productID, "loc-main")
	if err != nil {
		t.Fatalf("main value: %v", err)
	}
	if mQty != 1 || mValue != 100 {
		t.Fatalf("main value after rejected transfer = %d/%d, want 1/100", mQty, mValue)
	}
	testsupport.AssertInvariants(t, db)
}

// میانگین موزون: ارزش متناسب منتقل می‌شود و باقی‌ماندهٔ گردکردن در مبدأ می‌ماند.
func TestTransferMovingAverageKeepsRoundingRemainderInSource(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-TR-RND", "کالای گردکردن", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده گردکردن")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:      []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100}},
		LandedCost: 2,
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	// ارزش کل ۳۰۲ برای ۳ واحد → انتقال ۱ واحد: سهم = floor(302*1/3) = 100
	res, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
		ProductID: productID, FromLocationID: "loc-main", ToLocationID: "loc-quarantine",
		Quantity: 1, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if res.ValueMoved != 100 {
		t.Fatalf("value moved = %d, want 100", res.ValueMoved)
	}
	mQty, mValue, _ := costing.New(db).LocationStockValue(ctx, productID, "loc-main")
	qQty, qValue, _ := costing.New(db).LocationStockValue(ctx, productID, "loc-quarantine")
	if mQty != 2 || mValue != 202 || qQty != 1 || qValue != 100 {
		t.Fatalf("values after transfer: main=%d/%d quarantine=%d/%d, want main 2/202 quarantine 1/100",
			mQty, mValue, qQty, qValue)
	}
	if got := glNetOf(t, db, "1301"); got != 302 {
		t.Fatalf("1301 after transfer = %d, want 302", got)
	}
	// انتقال برگشت: باقی‌ماندهٔ گردکردن دوباره در main جمع می‌شود
	if _, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
		ProductID: productID, FromLocationID: "loc-quarantine", ToLocationID: "loc-main",
		Quantity: 1, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("transfer back: %v", err)
	}
	mQty, mValue, _ = costing.New(db).LocationStockValue(ctx, productID, "loc-main")
	if mQty != 3 || mValue != 302 {
		t.Fatalf("main value after transfer back = %d/%d, want 3/302", mQty, mValue)
	}
	testsupport.AssertInvariants(t, db)
}
