package reconcile_test

import (
	"context"
	"database/sql"
	"math/rand"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stocktake"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func balanceOfAccount(t *testing.T, db *sql.DB, accountID string) int64 {
	t.Helper()
	var bal int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = ?`, accountID).Scan(&bal); err != nil {
		t.Fatalf("read cash balance %s: %v", accountID, err)
	}
	return bal
}

// R14/R15: دریافت از مشتری، انتقال بین حساب‌ها، فروش کارت‌خوان و تسویهٔ POS با
// کارمزد — انتقال و تسویه نباید درآمد/هزینهٔ ساختگی بسازند جز کارمزد اعلام‌شده.
func TestScenarioR14R15TransfersAndPOSSettlement(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R15", "کالای R15", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R15")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R15")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			if _, err := cash.New(db).Receive(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 100000,
				FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("receive cash: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := cash.New(db).Transfer(ctx, cash.TransferRequest{
				FromAccountID: "cash-main", ToAccountID: "bank-main", Amount: 30000,
				FinancialDate: testsupport.FinancialDate, Description: "انتقال به بانک",
			}); err != nil {
				t.Fatalf("transfer: %v", err)
			}
			if got := balanceOfAccount(t, db, "cash-main"); got != 70000 {
				t.Fatalf("cash-main after transfer = %d, want 70000", got)
			}
			if got := balanceOfAccount(t, db, "bank-main"); got != 30000 {
				t.Fatalf("bank-main after transfer = %d, want 30000", got)
			}
			testsupport.AssertInvariants(t, db)

			// فروش کارت‌خوان: ۲ × ۱۵۰۰۰ → pos-main += ۳۰۰۰۰
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				FinancialDate: testsupport.FinancialDate, CashAccountID: "pos-main",
				Items:     []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 15000}},
				PaidTotal: 30000,
			}); err != nil {
				t.Fatalf("POS sale: %v", err)
			}
			if got := balanceOfAccount(t, db, "pos-main"); got != 30000 {
				t.Fatalf("pos-main after sale = %d, want 30000", got)
			}
			testsupport.AssertInvariants(t, db)

			// تسویهٔ POS: واریز ۲۹۵۰۰ به بانک با کارمزد ۵۰۰
			if _, err := cash.New(db).SettlePOS(ctx, cash.POSSettlementRequest{
				POSAccountID: "pos-main", BankAccountID: "bank-main", Amount: 29500, Fee: 500,
				FinancialDate: testsupport.FinancialDate, Description: "تسویه کارت‌خوان",
			}); err != nil {
				t.Fatalf("POS settlement: %v", err)
			}
			if got := balanceOfAccount(t, db, "pos-main"); got != 0 {
				t.Fatalf("pos-main after settlement = %d, want 0", got)
			}
			if got := balanceOfAccount(t, db, "bank-main"); got != 59500 {
				t.Fatalf("bank-main after settlement = %d, want 59500", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R18: هزینه و تعدیل صندوق — جهت حساب‌ها و کفایت موجودی و مغایرت‌گیری صندوق/دفتر کل.
func TestScenarioR18ExpenseAndCashAdjustment(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			customerID := testsupport.CreateCustomer(t, db, "مشتری R18")

			if _, err := cash.New(db).Receive(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 50000,
				FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("receive cash: %v", err)
			}
			if _, err := expenses.New(db).Create(ctx, expenses.Request{
				ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 12000,
				FinancialDate: testsupport.FinancialDate, Description: "اجاره",
			}); err != nil {
				t.Fatalf("expense: %v", err)
			}
			if got := balanceOfAccount(t, db, "cash-main"); got != 38000 {
				t.Fatalf("cash-main after expense = %d, want 38000", got)
			}
			testsupport.AssertInvariants(t, db)

			// کسری صندوق: مانده دفتری ۳۸۰۰۰ → واقعی ۳۷۰۰۰ (هزینهٔ ۱۰۰۰)
			if _, err := cash.New(db).AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
				ActualBalance: 37000, Reason: "کسری شمارش", FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("shortage adjustment: %v", err)
			}
			if got := balanceOfAccount(t, db, "cash-main"); got != 37000 {
				t.Fatalf("cash-main after shortage = %d, want 37000", got)
			}
			testsupport.AssertInvariants(t, db)

			// اضافه‌صندوق: ۳۷۰۰۰ → ۳۸۰۰۰
			if _, err := cash.New(db).AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
				ActualBalance: 38000, Reason: "اضافه شمارش", FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("overage adjustment: %v", err)
			}
			if got := balanceOfAccount(t, db, "cash-main"); got != 38000 {
				t.Fatalf("cash-main after overage = %d, want 38000", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R19: انبارگردانی با حرکت هم‌زمان — فروش بین snapshot و شمارش نباید دوباره
// شمرده شود و مغایرت واقعی باید فقط یک بار به همان محل اعمال شود.
func TestScenarioR19StocktakeWithConcurrentMovement(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R19", "کالای R19", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R19")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R19")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 2000}},
			}); err != nil {
				t.Fatalf("sale: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			// سند شمارش گرفته می‌شود (انتظار ۷)، سپس فروش ۲ واحدی هم‌زمان رخ می‌دهد و
			// شمارش فیزیکی ۵ ثبت می‌شود؛ تطبیق باید بدون تعدیل اضافه باشد.
			take, err := stocktake.New(db).Create(ctx, testsupport.FinancialDate, "شمارش هم‌زمان")
			if err != nil {
				t.Fatalf("create stocktake: %v", err)
			}
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2000}},
			}); err != nil {
				t.Fatalf("concurrent sale: %v", err)
			}
			if err := stocktake.New(db).SetCount(ctx, take.Header.ID, productID, 5); err != nil {
				t.Fatalf("set count: %v", err)
			}
			if _, err := stocktake.New(db).Post(ctx, take.Header.ID); err != nil {
				t.Fatalf("post stocktake: %v", err)
			}
			var stock int64
			if err := db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&stock); err != nil {
				t.Fatalf("read stock: %v", err)
			}
			if stock != 5 {
				t.Fatalf("stock after concurrent stocktake = %d, want 5 (no double count)", stock)
			}
			testsupport.AssertInvariants(t, db)

			// مغایرت واقعی: شمارش ۴ در برابر ۵ → تعدیل خروج ۱ واحد
			second, err := stocktake.New(db).Create(ctx, testsupport.FinancialDate, "شمارش با مغایرت")
			if err != nil {
				t.Fatalf("create second stocktake: %v", err)
			}
			if err := stocktake.New(db).SetCount(ctx, second.Header.ID, productID, 4); err != nil {
				t.Fatalf("set count 4: %v", err)
			}
			if _, err := stocktake.New(db).Post(ctx, second.Header.ID); err != nil {
				t.Fatalf("post second stocktake: %v", err)
			}
			if err := db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&stock); err != nil {
				t.Fatalf("read stock: %v", err)
			}
			if stock != 4 {
				t.Fatalf("stock after variance stocktake = %d, want 4", stock)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R22: لایه‌های FIFO — مصرف جزئی/کامل لایه‌ها و برگشت با حفظ بقایای گردکردن.
// همین سناریو تحت میانگین موزون هم اجرا می‌شود تا ماتریس دو روش R01..R25 کامل شود
// (FIFO: ۳۲۰ = ۲×۱۰۰ + ۱×۱۲۰؛ میانگین: ۳۳۰ = ۳×۱۱۰).
func TestScenarioR22FifoLayersAndReturns(t *testing.T) {
	cases := []struct {
		method     string
		cogs       int64
		firstBack  int64
		secondBack int64
	}{
		{costing.MethodFIFO, 320, 213, 107},
		{costing.MethodMovingAverage, 330, 220, 110},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R22-"+tc.method, "کالای R22", tc.method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R22")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R22")

			for _, price := range []int64{100, 120} {
				if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
					SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
					Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: price}},
				}); err != nil {
					t.Fatalf("purchase @ %d: %v", price, err)
				}
			}
			// فروش ۳ واحد: FIFO لایه اول (۲×۱۰۰) کامل + ۱×۱۲۰؛ میانگین ۳×۱۱۰
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 200}},
			})
			if err != nil {
				t.Fatalf("sale: %v", err)
			}
			if sale.Cost != tc.cogs {
				t.Fatalf("%s COGS = %d, want %d", tc.method, sale.Cost, tc.cogs)
			}
			testsupport.AssertInvariants(t, db)

			var itemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
				t.Fatalf("load sale item: %v", err)
			}
			first, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 2, QualityStatus: "sellable"}},
			})
			if err != nil {
				t.Fatalf("partial return: %v", err)
			}
			if first.RecoveredCost != tc.firstBack {
				t.Fatalf("%s partial return recovered = %d, want %d (floor of %d*2/3)",
					tc.method, first.RecoveredCost, tc.firstBack, tc.cogs)
			}
			testsupport.AssertInvariants(t, db)

			second, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
			})
			if err != nil {
				t.Fatalf("remaining return: %v", err)
			}
			if second.RecoveredCost != tc.secondBack {
				t.Fatalf("%s remaining return recovered = %d, want %d (%d-%d)",
					tc.method, second.RecoveredCost, tc.secondBack, tc.cogs, tc.firstBack)
			}
			if first.RecoveredCost+second.RecoveredCost != sale.Cost {
				t.Fatalf("%s returned recovered cost sum %d != original COGS %d",
					tc.method, first.RecoveredCost+second.RecoveredCost, sale.Cost)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R24: بستن دوره مالی، بارگذاری سند پس از بازگشایی، و بستن دوباره.
func TestScenarioR24FiscalCloseReopenReclose(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R24", "کالای R24", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R24")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R24")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2000}},
			}); err != nil {
				t.Fatalf("sale: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := closing.New(db).Close(ctx, testsupport.PeriodID, "بستن آزمایشی", "tester"); err != nil {
				t.Fatalf("close period: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			if err := closing.New(db).Reopen(ctx, testsupport.PeriodID, "بازگشایی آزمایشی", "tester"); err != nil {
				t.Fatalf("reopen period: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			// سند جدید پس از بازگشایی
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 2000}},
			}); err != nil {
				t.Fatalf("post after reopen: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := closing.New(db).Close(ctx, testsupport.PeriodID, "بستن مجدد", "tester"); err != nil {
				t.Fatalf("reclose period: %v", err)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R25: توالی تصادفی قطعی از عملیات خرید/فروش/برگشت با بررسی نامتغیرها پس از هر گام.
func TestScenarioR25RandomizedMixedOperations(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R25", "کالای R25", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R25")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R25")

			type item struct {
				id        string
				remaining int64
			}
			var purchaseItems, saleItems []*item
			rng := rand.New(rand.NewSource(20261225))

			doPurchase := func(step int) {
				qty := int64(1 + rng.Intn(3))
				price := int64(1000 + 100*rng.Intn(10))
				if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
					SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
					Items: []purchasing.Item{{ProductID: productID, Quantity: qty, UnitPrice: price}},
				}); err != nil {
					t.Fatalf("step %d purchase: %v", step, err)
				}
				var pi string
				if err := db.QueryRow(`SELECT id FROM purchase_items ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&pi); err != nil {
					t.Fatalf("step %d load purchase item: %v", step, err)
				}
				purchaseItems = append(purchaseItems, &item{id: pi, remaining: qty})
			}
			doSale := func(step int, cash bool) {
				qty := int64(1 + rng.Intn(2))
				req := sales.SaleRequest{
					CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
					Items: []sales.Item{{ProductID: productID, Quantity: qty, UnitPrice: 2500}},
				}
				if cash {
					req.CustomerID = ""
					req.CashAccountID = "cash-main"
					req.PaidTotal = qty * 2500
				}
				sale, err := sales.New(db).Post(ctx, req)
				if err != nil {
					t.Fatalf("step %d sale: %v", step, err)
				}
				var si string
				if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).Scan(&si); err != nil {
					t.Fatalf("step %d load sale item: %v", step, err)
				}
				saleItems = append(saleItems, &item{id: si, remaining: qty})
			}

			for step := 0; step < 24; step++ {
				op := rng.Intn(6)
				switch {
				case len(purchaseItems) == 0 && (op == 1 || op == 2 || op == 5):
					op = 0
				case len(saleItems) == 0 && (op == 2 || op == 3):
					op = 0
				}
				// فروش بدون موجودی و بدون بهای مبنا رد می‌شود؛ در این حالت خرید ثبت می‌شود.
				if op == 1 || op == 5 {
					var stock int64
					if err := db.QueryRow(`SELECT COALESCE(SUM(quantity_balance),0) FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&stock); err != nil {
						t.Fatalf("step %d stock: %v", step, err)
					}
					if stock <= 0 {
						op = 0
					}
				}
				switch op {
				case 0:
					doPurchase(step)
				case 1:
					doSale(step, false)
				case 2:
					var target *item
					for _, it := range saleItems {
						if it.remaining > 0 {
							target = it
							break
						}
					}
					if target == nil {
						continue
					}
					var saleID string
					if err := db.QueryRow(`SELECT sale_id FROM sale_items WHERE id = ?`, target.id).Scan(&saleID); err != nil {
						t.Fatalf("step %d load sale id: %v", step, err)
					}
					if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
						SaleID: saleID, FinancialDate: testsupport.FinancialDate,
						Items: []sales.ReturnItem{{SaleItemID: target.id, Quantity: 1, QualityStatus: "sellable"}},
					}); err != nil {
						t.Fatalf("step %d sale return: %v", step, err)
					}
					target.remaining--
				case 3:
					var target *item
					for _, it := range purchaseItems {
						if it.remaining > 0 {
							target = it
							break
						}
					}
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
						CashAccountID: "cash-main", ContactID: customerID, Amount: int64(500 + 100*rng.Intn(5)),
						FinancialDate: testsupport.FinancialDate,
					}); err != nil {
						t.Fatalf("step %d receipt: %v", step, err)
					}
				case 5:
					doSale(step, true)
				}
				testsupport.AssertInvariants(t, db)
			}
		})
	}
}
