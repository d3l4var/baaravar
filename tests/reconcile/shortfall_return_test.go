package reconcile_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// سناریوهای انتهابه‌انتهای برگشت فروشِ کسری موجودی (R21+): برگشت قبل و بعد از
// تسویه، جزئی/کامل، مقصدهای main/quarantine/waste، و امتناع از برگشت اضافه.
// پس از هر گام نامتغیرها/حساب‌های ۱۳۰۱ و ۵۰۰۱/۵۴۰۱ و ارزش موجودی بررسی می‌شوند.

type shortfallFixture struct {
	db        *sql.DB
	ctx       context.Context
	t         *testing.T
	method    string
	productID string
	customer  string
	supplier  string
	saleID    string
	saleItem  string
}

func newShortfallFixture(t *testing.T, method string) *shortfallFixture {
	t.Helper()
	db := testsupport.OpenDB(t)
	f := &shortfallFixture{
		db: db, ctx: context.Background(), t: t, method: method,
		productID: testsupport.CreateProduct(t, db, "SKU-SFR-"+method, "کالای برگشت کسری", method),
		customer:  testsupport.CreateCustomer(t, db, "مشتری برگشت کسری"),
		supplier:  testsupport.CreateSupplier(t, db, "تأمین‌کننده برگشت کسری"),
	}
	return f
}

func (f *shortfallFixture) purchase(qty, price int64) purchasing.Result {
	f.t.Helper()
	res, err := purchasing.New(f.db).Post(f.ctx, purchasing.PurchaseRequest{
		SupplierID: f.supplier, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: f.productID, Quantity: qty, UnitPrice: price}},
	})
	if err != nil {
		f.t.Fatalf("purchase %dx%d: %v", qty, price, err)
	}
	return res
}

// seedSaleWithShortfall: خرید ۱ @ ۱۲۰۰۰ سپس فروش ۳ @ ۱۵۰۰۰ → کسری ۲ واحد @ ۱۲۰۰۰.
func (f *shortfallFixture) seedSaleWithShortfall() {
	f.t.Helper()
	f.purchase(1, 12000)
	sale, err := sales.New(f.db).Post(f.ctx, sales.SaleRequest{
		CustomerID: f.customer, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: f.productID, Quantity: 3, UnitPrice: 15000}},
	})
	if err != nil {
		f.t.Fatalf("provisional sale: %v", err)
	}
	if !sale.Provisional || sale.Cost != 36000 {
		f.t.Fatalf("sale must be provisional with COGS 36000, got %+v", sale)
	}
	if err := f.db.QueryRowContext(f.ctx,
		`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&f.saleItem); err != nil {
		f.t.Fatalf("load sale item: %v", err)
	}
	f.saleID = sale.SaleID
}

func (f *shortfallFixture) ret(qty int64, quality string) sales.ReturnResult {
	f.t.Helper()
	res, err := sales.New(f.db).Return(f.ctx, sales.ReturnRequest{
		SaleID: f.saleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: f.saleItem, Quantity: qty, QualityStatus: quality}},
	})
	if err != nil {
		f.t.Fatalf("return %d %s: %v", qty, quality, err)
	}
	return res
}

func (f *shortfallFixture) glNet(code string) int64 {
	f.t.Helper()
	var v int64
	if err := f.db.QueryRowContext(f.ctx,
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = ? AND je.status = 'posted'`, code).Scan(&v); err != nil {
		f.t.Fatalf("read GL %s: %v", code, err)
	}
	return v
}

func (f *shortfallFixture) stockRow() reporting.StockRow {
	f.t.Helper()
	rows, err := reporting.New(f.db).StockOnHand(f.ctx)
	if err != nil {
		f.t.Fatalf("StockOnHand: %v", err)
	}
	for _, row := range rows {
		if row.ProductID == f.productID {
			return row
		}
	}
	f.t.Fatal("product missing from StockOnHand")
	return reporting.StockRow{}
}

func (f *shortfallFixture) shortfallState() (status string, qty, settled, returned, wasteReturned, settledReturned, provisionalTotal int64) {
	f.t.Helper()
	if err := f.db.QueryRowContext(f.ctx,
		`SELECT status, shortfall_quantity, settled_quantity, COALESCE(returned_quantity,0),
		        COALESCE(waste_returned_quantity,0), COALESCE(settled_returned_quantity,0),
		        COALESCE(provisional_total, 0)
		   FROM negative_stock_shortfalls WHERE product_id = ?`, f.productID).
		Scan(&status, &qty, &settled, &returned, &wasteReturned, &settledReturned, &provisionalTotal); err != nil {
		f.t.Fatalf("read shortfall: %v", err)
	}
	return
}

// برگشت قبل از تسویه: کسری باز با بهای موقت برمی‌گردد و خرید بعدی فقط کسریِ
// بازِ باقی‌مانده را تسویه می‌کند؛ جمع COGS و ۱۳۰۱ باید دقیق باشد.
func TestShortfallReturnBeforeSettlement(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			f := newShortfallFixture(t, method)
			f.seedSaleWithShortfall()

			res := f.ret(1, "sellable")
			if res.RecoveredCost != 12000 {
				t.Fatalf("sellable provisional return recovered cost = %d, want 12000", res.RecoveredCost)
			}
			status, qty, settled, returned, _, _, _ := f.shortfallState()
			if status != "partial" || qty != 2 || settled != 0 || returned != 1 {
				t.Fatalf("shortfall after return: status=%s qty=%d settled=%d returned=%d", status, qty, settled, returned)
			}
			row := f.stockRow()
			if row.Quantity != -1 || row.Value != -12000 {
				t.Fatalf("stock after provisional return = %d/%d, want -1/-12000", row.Quantity, row.Value)
			}
			if got := f.glNet("1301"); got != -12000 {
				t.Fatalf("1301 after provisional return = %d, want -12000", got)
			}
			testsupport.AssertInvariants(t, f.db)

			// خرید ۱ @ ۱۴۰۰۰ فقط یک کسریِ باز را تسویه می‌کند: تعدیل ۲۰۰۰
			p := f.purchase(1, 14000)
			if p.CostAdjustment != 2000 {
				t.Fatalf("settlement adjustment = %d, want 2000", p.CostAdjustment)
			}
			status, qty, settled, returned, _, _, _ = f.shortfallState()
			if status != "settled" || qty != 2 || settled != 1 || returned != 1 {
				t.Fatalf("shortfall after settlement: status=%s qty=%d settled=%d returned=%d", status, qty, settled, returned)
			}
			row = f.stockRow()
			if row.Quantity != 0 || row.Value != 0 {
				t.Fatalf("stock after settlement = %d/%d, want 0/0", row.Quantity, row.Value)
			}
			if got := f.glNet("1301"); got != 0 {
				t.Fatalf("1301 after settlement = %d, want 0", got)
			}
			if got := f.glNet("5001"); got != 26000 {
				t.Fatalf("COGS after return + settlement = %d, want 26000 (36000-12000+2000)", got)
			}
			testsupport.AssertInvariants(t, f.db)
		})
	}
}

// برگشت بعد از تسویه: ارزش بازیافتی باید بهای واقعی تسویه (۱۴۰۰۰) باشد نه موقت.
func TestShortfallReturnAfterSettlement(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			f := newShortfallFixture(t, method)
			f.seedSaleWithShortfall()
			p := f.purchase(2, 14000)
			if p.CostAdjustment != 4000 {
				t.Fatalf("settlement adjustment = %d, want 4000", p.CostAdjustment)
			}
			status, _, settled, _, _, _, _ := f.shortfallState()
			if status != "settled" || settled != 2 {
				t.Fatalf("shortfall must be settled/2, got %s/%d", status, settled)
			}

			res := f.ret(1, "sellable")
			if res.RecoveredCost != 14000 {
				t.Fatalf("settled return recovered cost = %d, want actual settled cost 14000", res.RecoveredCost)
			}
			status, _, _, _, _, settledReturned, _ := f.shortfallState()
			if settledReturned != 1 {
				t.Fatalf("settled_returned_quantity = %d, want 1", settledReturned)
			}
			row := f.stockRow()
			if row.Quantity != 1 || row.Value != 14000 {
				t.Fatalf("stock after settled return = %d/%d, want 1/14000", row.Quantity, row.Value)
			}
			if got := f.glNet("1301"); got != 14000 {
				t.Fatalf("1301 after settled return = %d, want 14000", got)
			}
			if got := f.glNet("5001"); got != 26000 {
				t.Fatalf("COGS after settled return = %d, want 26000 (36000+4000-14000)", got)
			}
			testsupport.AssertInvariants(t, f.db)

			// برگشت اضافه روی همان قلم باید رد شود و چیزی تغییر نکند
			if _, err := sales.New(f.db).Return(f.ctx, sales.ReturnRequest{
				SaleID: f.saleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: f.saleItem, Quantity: 3, QualityStatus: "sellable"}},
			}); err == nil {
				t.Fatal("over-return must be rejected")
			}
			if row := f.stockRow(); row.Quantity != 1 || row.Value != 14000 {
				t.Fatalf("rejected return changed stock: %d/%d", row.Quantity, row.Value)
			}
			testsupport.AssertInvariants(t, f.db)
		})
	}
}

// برگشت به قرنطینه (کالای معیوب) دارایی می‌ماند؛ برگشت به ضایعات از موجودی
// خارج و به هزینهٔ ۵۴۰۱ منتقل می‌شود و کسریِ ضایعات‌شده همچنان با خرید تسویه می‌شود.
func TestShortfallReturnToQuarantineAndWaste(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			f := newShortfallFixture(t, method)
			f.seedSaleWithShortfall()

			q := f.ret(1, "defective")
			if q.RecoveredCost != 12000 {
				t.Fatalf("quarantine return recovered cost = %d, want 12000", q.RecoveredCost)
			}
			if _, _, _, returned, _, _, _ := f.shortfallState(); returned != 1 {
				t.Fatalf("returned_quantity after defective return = %d, want 1", returned)
			}
			row := f.stockRow()
			if row.QuarantineQuantity != 1 {
				t.Fatalf("quarantine quantity = %d, want 1", row.QuarantineQuantity)
			}
			if row.Value != -12000 || f.glNet("1301") != -12000 {
				t.Fatalf("quarantine must remain an asset: value=%d 1301=%d want -12000", row.Value, f.glNet("1301"))
			}
			testsupport.AssertInvariants(t, f.db)

			w := f.ret(1, "unsellable")
			if w.RecoveredCost != 12000 {
				t.Fatalf("waste return recovered cost = %d, want 12000", w.RecoveredCost)
			}
			status, qty, settled, returned, wasteReturned, _, _ := f.shortfallState()
			if status != "partial" || qty != 2 || settled != 0 || returned != 1 || wasteReturned != 1 {
				t.Fatalf("shortfall after waste return: %s qty=%d settled=%d returned=%d waste=%d",
					status, qty, settled, returned, wasteReturned)
			}
			row = f.stockRow()
			if row.ScrapQuantity != 1 {
				t.Fatalf("scrap quantity = %d, want 1", row.ScrapQuantity)
			}
			// ضایعات از ۱۳۰۱ خارج و به ۵۴۰۱ منتقل می‌شود (بدون تغییر ارزش کسریِ باز)
			if got := f.glNet("1301"); got != -12000 {
				t.Fatalf("1301 after waste return = %d, want -12000 (unchanged)", got)
			}
			if got := f.glNet("5401"); got != 12000 {
				t.Fatalf("waste write-off 5401 = %d, want 12000", got)
			}
			testsupport.AssertInvariants(t, f.db)

			// ضایعات‌شده همچنان کسری باز است؛ خرید ۱ واحد یکی از دو واحد را تسویه می‌کند
			p := f.purchase(1, 14000)
			if p.CostAdjustment != 2000 {
				t.Fatalf("settlement after waste return = %d, want 2000", p.CostAdjustment)
			}
			testsupport.AssertInvariants(t, f.db)
		})
	}
}
