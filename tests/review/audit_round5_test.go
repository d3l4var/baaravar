package review_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUD-034: برگشت کسری در FIFO با لایه‌های بهای متفاوت.
// provisional_unit_cost کسری از آخرین لایه (۱۰۰٬۰۰۰) می‌آید، اما سهم میانگین
// بهای قلم (۹۱٬۶۶۶) کمتر است؛ اگر برگشت از میانگین استفاده کند، پس از رفع
// کسری مانده حساب ۱۳۰۱ منفی و ناسازگار با StockValue باقی می‌ماند.
func TestAUD034MixedFIFOReturnResolvesShortfallExact(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD34", "کالای لایه‌ای", costing.MethodFIFO)
	p := purchasing.New(db)
	supplier := testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD34")

	for _, price := range []int64{80000, 100000} {
		if _, err := p.Post(ctx, purchasing.PurchaseRequest{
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
	if !sale.Provisional || sale.Cost != 1100000 {
		t.Fatalf("expected cost 900000 real + 200000 provisional = 1100000, got %+v", sale)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return shortfall units: %v", err)
	}
	invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
	if err != nil {
		t.Fatalf("cannot read inventory: %v", err)
	}
	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if invQty != 0 || qty != 0 || value != 0 {
		t.Fatalf("after returning all shortfall units stock must be zero: inventory=%d costingQty=%d value=%d", invQty, qty, value)
	}
	if ledger := balanceOf(t, db, "1301"); ledger != 0 {
		t.Fatalf("inventory ledger 1301 must be zero after resolving shortfall, got %d", ledger)
	}
	if cogs := balanceOf(t, db, "5001"); cogs != 900000 {
		t.Fatalf("net COGS must be 900000 (10 original units), got %d", cogs)
	}
}

// AUD-035: برگشت بیش از مقدار کسری؛ ابتدا کسری رفع و فقط مازاد وارد موجودی
// می‌شود. هم روش میانگین و هم FIFO باید ناوردای ۱۳۰۱ را حفظ کنند.
func TestAUD035ReturnExceedsShortfall(t *testing.T) {
	cases := []struct {
		name                           string
		method                         string
		setup                          func(t *testing.T, db *sql.DB, ctx context.Context, productID string)
		wantStock, wantValue, wantCOGS int64
	}{
		{
			name: "moving_average", method: costing.MethodMovingAverage,
			setup: func(t *testing.T, db *sql.DB, ctx context.Context, productID string) {
				if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
					SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD35MA"),
					FinancialDate: testsupport.FinancialDate,
					Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
				}); err != nil {
					t.Fatalf("cannot purchase: %v", err)
				}
			},
			wantStock: 3, wantValue: 240000, wantCOGS: 560000,
		},
		{
			name: "fifo_mixed", method: costing.MethodFIFO,
			setup: func(t *testing.T, db *sql.DB, ctx context.Context, productID string) {
				supplier := testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD35F")
				for _, price := range []int64{80000, 100000} {
					if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
						SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
						Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: price}},
					}); err != nil {
						t.Fatalf("cannot purchase at %d: %v", price, err)
					}
				}
			},
			// shortfall 2*x100000 + 3 real at average 90000 = 470000 reversed;
			// COGS = 1100000 - 470000 = 630000, stock 270000.
			wantStock: 3, wantValue: 270000, wantCOGS: 630000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-AUD35-"+tc.name, "کالای برگشت مازاد", tc.method)
			tc.setup(t, db, ctx, productID)

			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				FinancialDate: testsupport.FinancialDate,
				Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 150000}},
				PaidTotal:     12 * 150000,
			})
			if err != nil {
				t.Fatalf("cannot sell: %v", err)
			}
			if !sale.Provisional {
				t.Fatalf("expected provisional sale, got %+v", sale)
			}
			var saleItemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
				t.Fatalf("cannot read sale item: %v", err)
			}
			if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 5, QualityStatus: "sellable"}},
			}); err != nil {
				t.Fatalf("cannot return 5 units: %v", err)
			}
			invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
			if err != nil {
				t.Fatalf("cannot read inventory: %v", err)
			}
			qty, value, err := costing.New(db).StockValue(ctx, productID)
			if err != nil {
				t.Fatalf("cannot read stock value: %v", err)
			}
			if invQty != tc.wantStock || qty != tc.wantStock || value != tc.wantValue {
				t.Fatalf("expected stock %d units worth %d, got inventory=%d costingQty=%d value=%d",
					tc.wantStock, tc.wantValue, invQty, qty, value)
			}
			if ledger := balanceOf(t, db, "1301"); ledger != value {
				t.Fatalf("inventory ledger 1301 (%d) != stock value (%d)", ledger, value)
			}
			if cogs := balanceOf(t, db, "5001"); cogs != tc.wantCOGS {
				t.Fatalf("expected net COGS %d, got %d", tc.wantCOGS, cogs)
			}
			var open int
			if err := db.QueryRow(`SELECT COUNT(*) FROM negative_stock_shortfalls
				WHERE product_id = ? AND status IN ('pending','partial')`, productID).Scan(&open); err != nil {
				t.Fatalf("cannot count open shortfalls: %v", err)
			}
			if open != 0 {
				t.Fatalf("shortfall must be fully resolved by return, %d open", open)
			}
		})
	}
}

// AUD-031: برگشت خرید پس از فروش که موجودی را منفی می‌کند؛ کسری باید با
// خرید بعدی تسویه شود و ناوردای ۱۳۰۱ برقرار بماند.
func TestAUD031PurchaseReturnAfterSaleSettlesCorrectly(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD31", "کالای برگشت خرید", costing.MethodMovingAverage)
	supplier := testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD31")

	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	})
	if err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 120000}},
		PaidTotal:     600000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var purchaseItemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ? LIMIT 1`, purchase.PurchaseID).Scan(&purchaseItemID); err != nil {
		t.Fatalf("cannot read purchase item: %v", err)
	}
	ret, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.ReturnItem{{PurchaseItemID: purchaseItemID, Quantity: 7}},
	})
	if err != nil {
		t.Fatalf("cannot return 7 units to supplier: %v", err)
	}
	if ret.RemovedValue != 560000 {
		t.Fatalf("expected removed value 560000 (7 x 80000), got %d", ret.RemovedValue)
	}
	invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
	if err != nil {
		t.Fatalf("cannot read inventory: %v", err)
	}
	if invQty != -2 {
		t.Fatalf("expected physical shortfall -2, got %d", invQty)
	}
	var open int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(shortfall_quantity - settled_quantity - returned_quantity), 0)
		FROM negative_stock_shortfalls WHERE product_id = ? AND status IN ('pending','partial')`, productID).Scan(&open); err != nil {
		t.Fatalf("cannot read open shortfall: %v", err)
	}
	if open != 2 {
		t.Fatalf("expected open shortfall 2, got %d", open)
	}

	// خرید بعدی کسری را تسویه می‌کند
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplier, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 90000}},
	}); err != nil {
		t.Fatalf("cannot purchase settlement units: %v", err)
	}
	invQty, err = inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
	if err != nil {
		t.Fatalf("cannot read inventory: %v", err)
	}
	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if invQty != 0 || qty != 0 || value != 0 {
		t.Fatalf("expected zero stock after settlement, got inventory=%d costingQty=%d value=%d", invQty, qty, value)
	}
	if ledger := balanceOf(t, db, "1301"); ledger != 0 {
		t.Fatalf("inventory ledger 1301 must be zero, got %d", ledger)
	}
	if cogs := balanceOf(t, db, "5001"); cogs != 420000 {
		t.Fatalf("net COGS must be 420000 (400000 + 20000 settlement adjustment), got %d", cogs)
	}
}

// AUD-036: کالای غیرفعال دارای موجودی نباید از گزارش ارزش انبار حذف شود؛
// ارزش گزارش باید با مانده حساب ۱۳۰۱ هم‌خوان بماند، اما هشدار کمبود برای
// کالای غیرفعال نباید پیشنهاد خرید بدهد.
func TestAUD036InactiveProductWithStockStaysInStockReport(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD36", "کالای غیرفعال دارای موجودی", costing.MethodMovingAverage)
	if _, err := db.Exec(`UPDATE products SET min_stock = 10 WHERE id = ?`, productID); err != nil {
		t.Fatalf("cannot set min stock: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD36"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if err := products.New(db).Deactivate(ctx, productID); err != nil {
		t.Fatalf("cannot deactivate product: %v", err)
	}

	rep := reporting.New(db)
	stock, err := rep.StockOnHand(ctx)
	if err != nil {
		t.Fatalf("cannot compute stock on hand: %v", err)
	}
	var found bool
	var totalValue int64
	for _, r := range stock {
		totalValue += r.Value
		if r.ProductID == productID {
			found = true
			if r.Quantity != 5 || r.Value != 50000 {
				t.Fatalf("inactive product row wrong: %+v", r)
			}
		}
	}
	if !found {
		t.Fatal("inactive product with stock must remain in the stock valuation report")
	}
	if ledger := balanceOf(t, db, "1301"); totalValue != ledger {
		t.Fatalf("stock report value %d != inventory ledger 1301 %d", totalValue, ledger)
	}

	low, err := rep.LowStock(ctx)
	if err != nil {
		t.Fatalf("cannot compute low stock: %v", err)
	}
	for _, r := range low {
		if r.ProductID == productID {
			t.Fatal("deactivated product must not appear in low-stock alerts / purchase suggestions")
		}
	}
}

// AUD-037: برگشت‌های چندمرحله‌ای FIFO با لایه‌های مخلوط؛ مجموع ارزش بازیافتی
// باید در هر مرحله با مانده ۱۳۰۱ و ارزش لایه‌ها هم‌خوان و در پایان کامل باشد.
func TestAUD037FIFOMixedMultiStepReturns(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD37", "کالای برگشت چندمرحله‌ای", costing.MethodFIFO)
	supplier := testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD37")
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
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	steps := []struct {
		qty                          int64
		wantInv, wantValue, wantCOGS int64
		expectOpenShortfall          bool
	}{
		{qty: 1, wantInv: -1, wantValue: 0, wantCOGS: 1000000, expectOpenShortfall: true},
		{qty: 1, wantInv: 0, wantValue: 0, wantCOGS: 900000},
		{qty: 2, wantInv: 2, wantValue: 180000, wantCOGS: 720000},
		{qty: 8, wantInv: 10, wantValue: 900000, wantCOGS: 0},
	}
	for i, st := range steps {
		if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
			SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
			Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: st.qty, QualityStatus: "sellable"}},
		}); err != nil {
			t.Fatalf("step %d: return failed: %v", i+1, err)
		}
		invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
		if err != nil {
			t.Fatalf("step %d: cannot read inventory: %v", i+1, err)
		}
		qty, value, err := costing.New(db).StockValue(ctx, productID)
		if err != nil {
			t.Fatalf("step %d: cannot read stock value: %v", i+1, err)
		}
		if st.expectOpenShortfall {
			if invQty != st.wantInv {
				t.Fatalf("step %d: expected physical inventory %d, got %d", i+1, st.wantInv, invQty)
			}
		} else if invQty != st.wantInv || qty != st.wantInv || value != st.wantValue {
			t.Fatalf("step %d: expected stock %d units worth %d, got inventory=%d costingQty=%d value=%d",
				i+1, st.wantInv, st.wantValue, invQty, qty, value)
		}
		if cogs := balanceOf(t, db, "5001"); cogs != st.wantCOGS {
			t.Fatalf("step %d: expected COGS %d, got %d", i+1, st.wantCOGS, cogs)
		}
		if !st.expectOpenShortfall {
			if ledger := balanceOf(t, db, "1301"); ledger != value {
				t.Fatalf("step %d: inventory ledger 1301 (%d) != stock value (%d)", i+1, ledger, value)
			}
		}
	}
}

// AUD-038: رفع کسری بدون مبنای بها با برگشت فروش باید رکورد ارزش‌گذاری معلق
// را cancelled کند (نه pending رها کند) و مقدار کسری را ببندد.
func TestAUD038PendingValuationCancelledByReturn(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD38", "کالای بدون بها AUD38", costing.MethodMovingAverage)
	e := costing.New(db)

	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		ev := recordCostEvent(t, db, tx, "sale.posted:aud38", events.EventTypeSalePosted, "sale", "sale-aud38")
		res, err := e.Issue(ctx, tx, costing.IssueRequest{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			Quantity: 2, SourceDocumentID: "sale-aud38", SourceDocumentType: "sale",
			SaleItemID: "si-aud38",
		})
		if err != nil {
			return err
		}
		if res.ShortfallID == "" {
			t.Fatalf("expected shortfall, got %+v", res)
		}
		return nil
	})
	var shortfallID string
	if err := db.QueryRow(`SELECT id FROM negative_stock_shortfalls WHERE product_id = ?`, productID).Scan(&shortfallID); err != nil {
		t.Fatalf("cannot read shortfall: %v", err)
	}
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		ev := recordCostEvent(t, db, tx, "sale.returned:aud38", events.EventTypeSaleReversed, "sale", "sret-aud38")
		return e.Restore(ctx, tx, costing.RestoreRequest{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			Quantity: 2, Value: 0, SourceDocumentID: "sret-aud38", SourceDocumentType: "sale",
			SaleItemID: "si-aud38",
		})
	})
	var status string
	var resolvedQty int64
	var resolvedAt sql.NullInt64
	if err := db.QueryRow(`SELECT status, resolved_quantity, resolved_at FROM pending_valuations WHERE shortfall_id = ?`, shortfallID).
		Scan(&status, &resolvedQty, &resolvedAt); err != nil {
		t.Fatalf("cannot read pending valuation: %v", err)
	}
	if status != "cancelled" || resolvedQty != 2 || !resolvedAt.Valid {
		t.Fatalf("expected cancelled/2/resolved_at, got status=%q resolved=%d resolvedAt=%v", status, resolvedQty, resolvedAt)
	}
	var shStatus string
	var returned int64
	if err := db.QueryRow(`SELECT status, returned_quantity FROM negative_stock_shortfalls WHERE id = ?`, shortfallID).
		Scan(&shStatus, &returned); err != nil {
		t.Fatalf("cannot read shortfall: %v", err)
	}
	if shStatus != "settled" || returned != 2 {
		t.Fatalf("expected shortfall settled with returned=2, got status=%q returned=%d", shStatus, returned)
	}
	qty, value, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("expected zero stock after return, got qty=%d value=%d", qty, value)
	}
}

// AUD-039: حاصل‌ضرب مقدار × بهای واحد در تعدیل ورودی انبار باید checked باشد
// تا سرریز به مبلغ مثبت نادرست تبدیل نشود.
func TestAUD039StockAdjustmentRejectsOverflow(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD39", "کالای سرریز تعدیل", costing.MethodMovingAverage)
	_, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindIn, ProductID: productID,
		Quantity: 5_000_000_000, UnitCost: 4_000_000_000,
		FinancialDate: testsupport.FinancialDate, Reason: "سرریز",
	})
	if err == nil {
		t.Fatal("expected stock adjustment total multiplication overflow to be rejected")
	}
}

// AUD-040: تعدیل ورودی انبار که کسری موجودی را تسویه می‌کند باید تعدیل
// ارزش‌گذاری (inventory.revalued) را نیز ثبت کند؛ وگرنه ۱۳۰۱ با StockValue
// واگرا می‌شود.
func TestAUD040StockAdjustmentSettlesShortfallWithRevaluation(t *testing.T) {
	cases := []struct {
		name      string
		unitCost  int64
		wantStock int64
		wantCOGS  int64
	}{
		{name: "higher_than_provisional", unitCost: 100000, wantStock: 800000, wantCOGS: 1000000},
		{name: "lower_than_provisional", unitCost: 60000, wantStock: 480000, wantCOGS: 920000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-AUD40-"+tc.name, "کالای تعدیل کسری", costing.MethodMovingAverage)
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD40"),
				FinancialDate: testsupport.FinancialDate,
				Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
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
			if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
				Kind: stockadj.KindIn, ProductID: productID,
				Quantity: 10, UnitCost: tc.unitCost,
				FinancialDate: testsupport.FinancialDate, Reason: "اصلاح موجودی",
			}); err != nil {
				t.Fatalf("stock adjustment failed: %v", err)
			}
			invQty, err := inventory.New().Balance(ctx, db, productID, testsupport.LocationID)
			if err != nil {
				t.Fatalf("cannot read inventory: %v", err)
			}
			qty, value, err := costing.New(db).StockValue(ctx, productID)
			if err != nil {
				t.Fatalf("cannot read stock value: %v", err)
			}
			if invQty != 8 || qty != 8 || value != tc.wantStock {
				t.Fatalf("expected 8 units worth %d, got inventory=%d costingQty=%d value=%d",
					tc.wantStock, invQty, qty, value)
			}
			if ledger := balanceOf(t, db, "1301"); ledger != value {
				t.Fatalf("inventory ledger 1301 (%d) != stock value (%d)", ledger, value)
			}
			if cogs := balanceOf(t, db, "5001"); cogs != tc.wantCOGS {
				t.Fatalf("expected net COGS %d, got %d", tc.wantCOGS, cogs)
			}
			var open int
			if err := db.QueryRow(`SELECT COUNT(*) FROM negative_stock_shortfalls
				WHERE product_id = ? AND status IN ('pending','partial')`, productID).Scan(&open); err != nil {
				t.Fatalf("cannot count open shortfalls: %v", err)
			}
			if open != 0 {
				t.Fatalf("shortfall must be settled by the stock adjustment, %d open", open)
			}
		})
	}
}
