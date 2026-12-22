package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUD-041: وقتی کسری یک فروش پیش از برگشت با خرید تسویه شده باشد، واحدهای
// برگشتی باید با بهای واقعی تسویه ارزش‌گذاری شوند، نه نرخ موقت اولیه؛ وگرنه
// COGS و ارزش موجودی به اندازهٔ تعدیل تسویه جابه‌جا می‌شوند.
func TestAUD041ReturnAfterSettlementUsesActualCost(t *testing.T) {
	t.Run("moving_average", func(t *testing.T) {
		db := testsupport.OpenDB(t)
		ctx := context.Background()
		productID := testsupport.CreateProduct(t, db, "SKU-AUD41-MA", "کالای برگشت پس از تسویه", costing.MethodMovingAverage)
		supplier := testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD41MA")

		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		}); err != nil {
			t.Fatalf("cannot purchase: %v", err)
		}
		sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
			FinancialDate: testsupport.FinancialDate,
			Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
			PaidTotal:     12 * 100000,
		})
		if err != nil {
			t.Fatalf("cannot sell: %v", err)
		}
		if !sale.Provisional {
			t.Fatalf("expected provisional sale, got %+v", sale)
		}
		// تسویهٔ کسری ۲ واحدی با خرید ۲@۹۰٬۰۰۰ (تعدیل +۲۰٬۰۰۰)
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 90000}},
		}); err != nil {
			t.Fatalf("cannot purchase settlement units: %v", err)
		}
		var saleItemID string
		if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
			t.Fatalf("cannot read sale item: %v", err)
		}
		if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
			SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
			Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
		}); err != nil {
			t.Fatalf("cannot return settled shortfall units: %v", err)
		}

		invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
		if err != nil {
			t.Fatalf("cannot read inventory: %v", err)
		}
		qty, value, err := costing.New(db).StockValue(ctx, productID)
		if err != nil {
			t.Fatalf("cannot read stock value: %v", err)
		}
		if invQty != 2 || qty != 2 || value != 180000 {
			t.Fatalf("expected 2 units worth 180000 (settled cost), got inventory=%d costingQty=%d value=%d",
				invQty, qty, value)
		}
		if ledger := balanceOf(t, db, "1301"); ledger != 180000 {
			t.Fatalf("inventory ledger 1301 must be 180000, got %d", ledger)
		}
		if cogs := balanceOf(t, db, "5001"); cogs != 800000 {
			t.Fatalf("net COGS must be 800000 (10 original units), got %d", cogs)
		}
	})

	t.Run("fifo_mixed", func(t *testing.T) {
		db := testsupport.OpenDB(t)
		ctx := context.Background()
		productID := testsupport.CreateProduct(t, db, "SKU-AUD41-FIFO", "کالای برگشت پس از تسویه FIFO", costing.MethodFIFO)
		supplier := testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD41F")

		for _, price := range []int64{80000, 100000} {
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: price}},
			}); err != nil {
				t.Fatalf("cannot purchase at %d: %v", price, err)
			}
		}
		sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
			FinancialDate: testsupport.FinancialDate,
			Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 150000}},
			PaidTotal:     12 * 150000,
		})
		if err != nil {
			t.Fatalf("cannot sell: %v", err)
		}
		// تسویهٔ کسری ۲ واحدی با خرید ۲@۹۵٬۰۰۰ (تعدیل ‎−۱۰٬۰۰۰‎ نسبت به موقت ۱۰۰٬۰۰۰)
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 95000}},
		}); err != nil {
			t.Fatalf("cannot purchase settlement units: %v", err)
		}
		var saleItemID string
		if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
			t.Fatalf("cannot read sale item: %v", err)
		}
		if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
			SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
			Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
		}); err != nil {
			t.Fatalf("cannot return settled shortfall units: %v", err)
		}
		invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
		if err != nil {
			t.Fatalf("cannot read inventory: %v", err)
		}
		qty, value, err := costing.New(db).StockValue(ctx, productID)
		if err != nil {
			t.Fatalf("cannot read stock value: %v", err)
		}
		if invQty != 2 || qty != 2 || value != 190000 {
			t.Fatalf("expected 2 units worth 190000 (settled cost), got inventory=%d costingQty=%d value=%d",
				invQty, qty, value)
		}
		if ledger := balanceOf(t, db, "1301"); ledger != 190000 {
			t.Fatalf("inventory ledger 1301 must be 190000, got %d", ledger)
		}
		if cogs := balanceOf(t, db, "5001"); cogs != 900000 {
			t.Fatalf("net COGS must be 900000 (10 original units), got %d", cogs)
		}
	})

	t.Run("mixed_open_and_settled", func(t *testing.T) {
		db := testsupport.OpenDB(t)
		ctx := context.Background()
		productID := testsupport.CreateProduct(t, db, "SKU-AUD41-PART", "کالای برگشت ترکیبی", costing.MethodMovingAverage)
		supplier := testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD41P")

		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		}); err != nil {
			t.Fatalf("cannot purchase: %v", err)
		}
		sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
			FinancialDate: testsupport.FinancialDate,
			Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
			PaidTotal:     12 * 100000,
		})
		if err != nil {
			t.Fatalf("cannot sell: %v", err)
		}
		var saleItemID string
		if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
			t.Fatalf("cannot read sale item: %v", err)
		}
		// برگشت ۱ واحد از کسری باز (با نرخ موقت ۸۰٬۰۰۰)
		if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
			SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
			Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
		}); err != nil {
			t.Fatalf("cannot return first unit: %v", err)
		}
		// تسویهٔ کسری باقی‌مانده (۱ واحد) با خرید ۱@۹۰٬۰۰۰
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 90000}},
		}); err != nil {
			t.Fatalf("cannot purchase settlement unit: %v", err)
		}
		// برگشت ۲ واحد دیگر: ۱ واحد تسویه‌شده با بهای ۹۰٬۰۰۰ + ۱ واحد واقعی ۸۰٬۰۰۰
		if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
			SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
			Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
		}); err != nil {
			t.Fatalf("cannot return mixed units: %v", err)
		}
		invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
		if err != nil {
			t.Fatalf("cannot read inventory: %v", err)
		}
		qty, value, err := costing.New(db).StockValue(ctx, productID)
		if err != nil {
			t.Fatalf("cannot read stock value: %v", err)
		}
		if invQty != 2 || qty != 2 || value != 170000 {
			t.Fatalf("expected 2 units worth 170000 (1 settled@90k + 1 real@80k), got inventory=%d costingQty=%d value=%d",
				invQty, qty, value)
		}
		if ledger := balanceOf(t, db, "1301"); ledger != 170000 {
			t.Fatalf("inventory ledger 1301 must be 170000, got %d", ledger)
		}
		if cogs := balanceOf(t, db, "5001"); cogs != 720000 {
			t.Fatalf("net COGS must be 720000, got %d", cogs)
		}
		var settledReturned int64
		if err := db.QueryRow(`SELECT settled_returned_quantity FROM negative_stock_shortfalls WHERE sale_item_id = ?`, saleItemID).
			Scan(&settledReturned); err != nil {
			t.Fatalf("cannot read settled_returned_quantity: %v", err)
		}
		if settledReturned != 1 {
			t.Fatalf("expected settled_returned_quantity=1, got %d", settledReturned)
		}
	})
}
