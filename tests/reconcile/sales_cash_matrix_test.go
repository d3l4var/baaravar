package reconcile_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func rowBalance(t *testing.T, db *sql.DB, table, docID string) int64 {
	t.Helper()
	var bal int64
	if err := db.QueryRow(`SELECT balance FROM `+table+` WHERE source_document_id = ?`, docID).Scan(&bal); err != nil {
		t.Fatalf("read %s balance: %v", table, err)
	}
	return bal
}

// R03: خرید با پرداخت جزئی و سپس تسویهٔ ماندهٔ بدهی با تخصیص صریح.
func TestScenarioR03PurchasePartialPaymentAndSettlement(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R03", "کالای R03", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R03")
			customerID := testsupport.CreateCustomer(t, db, "مشتری R03")

			if _, err := cash.New(db).Receive(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 10000,
				FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("fund cash: %v", err)
			}
			purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 1000}}, PaidTotal: 2000,
			})
			if err != nil {
				t.Fatalf("purchase with partial payment: %v", err)
			}
			if purchase.Paid != 2000 || purchase.Due != 3000 {
				t.Fatalf("purchase paid/due = %d/%d, want 2000/3000", purchase.Paid, purchase.Due)
			}
			if got := rowBalance(t, db, "payables", purchase.PurchaseID); got != 3000 {
				t.Fatalf("payable after partial payment = %d, want 3000", got)
			}
			if got := glNetOf(t, db, "2101"); got != -3000 {
				t.Fatalf("2101 after partial payment = %d, want -3000", got)
			}
			testsupport.AssertInvariants(t, db)

			var payableID string
			if err := db.QueryRow(`SELECT id FROM payables WHERE source_document_id = ?`, purchase.PurchaseID).Scan(&payableID); err != nil {
				t.Fatalf("load payable: %v", err)
			}
			if _, err := cash.New(db).Pay(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: supplierID, Amount: 3000,
				FinancialDate: testsupport.FinancialDate,
				Allocations:   []cash.Allocation{{PayableID: payableID, Amount: 3000}},
			}); err != nil {
				t.Fatalf("settle payable: %v", err)
			}
			if got := rowBalance(t, db, "payables", purchase.PurchaseID); got != 0 {
				t.Fatalf("payable after settlement = %d, want 0", got)
			}
			if got := balanceOfAccount(t, db, "cash-main"); got != 5000 {
				t.Fatalf("cash-main after settlement = %d, want 5000", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R04: پرداخت بیش از بدهی (یا بدون بدهی) به پیش‌پرداخت تأمین‌کننده (۱۴۰۱) می‌رود.
func TestScenarioR04SupplierPrepaymentOnExcessPayment(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R04", "کالای R04", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R04")
			customerID := testsupport.CreateCustomer(t, db, "مشتری R04")

			if _, err := cash.New(db).Receive(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 10000,
				FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("fund cash: %v", err)
			}
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 1000}}, PaidTotal: 1000,
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			res, err := cash.New(db).Pay(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: supplierID, Amount: 1500,
				FinancialDate: testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("excess payment to supplier: %v", err)
			}
			if res.Allocated != 0 || res.Unallocated != 1500 {
				t.Fatalf("excess payment allocation = %d/%d, want 0/1500", res.Allocated, res.Unallocated)
			}
			if got := glNetOf(t, db, "1401"); got != 1500 {
				t.Fatalf("supplier prepayment 1401 = %d, want 1500 (debit)", got)
			}
			if got := glNetOf(t, db, "2101"); got != 0 {
				t.Fatalf("2101 must stay 0 (no negative payable), got %d", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R09: فاکتور جدید با دریافتی بیشتر از جمع خود، بدهی قبلی همان مشتری را تسویه می‌کند.
func TestScenarioR09NewSaleSettlesPriorDebt(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R09", "کالای R09", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R09")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R09")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			first, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2000}},
			})
			if err != nil {
				t.Fatalf("first credit sale: %v", err)
			}
			if got := rowBalance(t, db, "receivables", first.SaleID); got != 4000 {
				t.Fatalf("first receivable = %d, want 4000", got)
			}
			// فاکتور دوم ۴۰۰۰ با دریافتی ۶۰۰۰: ۴۰۰۰ برای خود فاکتور + ۲۰۰۰ بدهی قبلی
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2000}}, PaidTotal: 6000,
			}); err != nil {
				t.Fatalf("second sale settling prior debt: %v", err)
			}
			if got := rowBalance(t, db, "receivables", first.SaleID); got != 2000 {
				t.Fatalf("prior receivable after settlement = %d, want 2000", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R10: دریافت بیش از بدهی مشتری → پیش‌دریافت مشتری (۲۳۰۰)، بدون مطالبهٔ منفی.
func TestScenarioR10CustomerOverpayment(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R10", "کالای R10", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R10")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R10")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 2000}},
			})
			if err != nil {
				t.Fatalf("credit sale: %v", err)
			}
			res, err := cash.New(db).Receive(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 5000,
				FinancialDate: testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("customer overpayment: %v", err)
			}
			if res.Allocated != 2000 || res.Unallocated != 3000 {
				t.Fatalf("overpayment allocation = %d/%d, want 2000/3000", res.Allocated, res.Unallocated)
			}
			if got := rowBalance(t, db, "receivables", sale.SaleID); got != 0 {
				t.Fatalf("receivable after overpayment = %d, want 0", got)
			}
			if got := glNetOf(t, db, "2300"); got != -3000 {
				t.Fatalf("customer prepayment 2300 = %d, want -3000 (credit)", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R11: برگشت فروش نسیه — پیش از تسویه از مطالبه کم می‌شود و پس از تسویه باید
// با حساب بازپرداخت صریح نقد برگردد.
func TestScenarioR11CreditSaleReturnBeforeAndAfterSettlement(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R11", "کالای R11", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R11")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R11")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 4, UnitPrice: 2000}},
			})
			if err != nil {
				t.Fatalf("credit sale: %v", err)
			}
			var itemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
				t.Fatalf("load sale item: %v", err)
			}

			// برگشت ۱ واحد پیش از هر دریافتی → کاهش مطالبه به ۶۰۰۰
			if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
			}); err != nil {
				t.Fatalf("return before settlement: %v", err)
			}
			if got := rowBalance(t, db, "receivables", sale.SaleID); got != 6000 {
				t.Fatalf("receivable after pre-settlement return = %d, want 6000", got)
			}
			testsupport.AssertInvariants(t, db)

			// تسویهٔ کامل مطالبه (۶۰۰۰) و سپس برگشت ۱ واحد دیگر → بازپرداخت نقدی صریح
			if _, err := cash.New(db).Receive(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 6000,
				FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("settle receivable: %v", err)
			}
			if got := rowBalance(t, db, "receivables", sale.SaleID); got != 0 {
				t.Fatalf("receivable after settlement = %d, want 0", got)
			}
			if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate, CashAccountID: "cash-main",
				Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
			}); err != nil {
				t.Fatalf("return after settlement with refund account: %v", err)
			}
			if got := balanceOfAccount(t, db, "cash-main"); got != 4000 {
				t.Fatalf("cash-main after refund = %d, want 4000", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R13: مقصد برگشت — قابل فروش به loc-main، معیوب به loc-quarantine (دارایی)،
// ضایعات به loc-waste با انتقال ارزش به هزینهٔ ۵۴۰۱.
func TestScenarioR13ReturnDestinationValuation(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R13", "کالای R13", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R13")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R13")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 6, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 6, UnitPrice: 2000}},
			})
			if err != nil {
				t.Fatalf("sale: %v", err)
			}
			var itemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
				t.Fatalf("load sale item: %v", err)
			}
			for _, quality := range []string{"sellable", "defective", "unsellable"} {
				if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
					SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
					Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: quality}},
				}); err != nil {
					t.Fatalf("return %s: %v", quality, err)
				}
				testsupport.AssertInvariants(t, db)
			}
			var row reporting.StockRow
			rows, err := reporting.New(db).StockOnHand(ctx)
			if err != nil {
				t.Fatalf("StockOnHand: %v", err)
			}
			for _, r := range rows {
				if r.ProductID == productID {
					row = r
				}
			}
			if row.Quantity != 1 || row.QuarantineQuantity != 1 || row.ScrapQuantity != 1 {
				t.Fatalf("location quantities main/quarantine/waste = %d/%d/%d, want 1/1/1",
					row.Quantity, row.QuarantineQuantity, row.ScrapQuantity)
			}
			// دارایی انبار = main + quarantine = ۲۰۰۰؛ ضایعات ۱۰۰۰ به ۵۴۰۱ رفته است
			if got := glNetOf(t, db, "5401"); got != 1000 {
				t.Fatalf("waste expense 5401 = %d, want 1000", got)
			}
			if got := glNetOf(t, db, "1301"); got != 2000 {
				t.Fatalf("inventory 1301 = %d, want 2000 (excludes waste)", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R06: خرید با واحد جانبی (۱ کارتن = ۱۲ عدد) و مالیات، سپس برگشت جزئی با
// تبدیل دقیق مقدار پایه و مالیات نسبی.
func TestScenarioR06PurchaseReturnAlternateUnitAndTax(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R06", "کالای R06", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R06")
			for _, stmt := range []string{
				`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`,
				`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`,
			} {
				if _, err := db.ExecContext(ctx, stmt); err != nil {
					t.Fatalf("enable tax: %v", err)
				}
			}
			now := int64(1)
			unitID := ids.New("pu")
			if _, err := db.ExecContext(ctx,
				`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator, factor_denominator, is_active, created_at)
		 VALUES (?, ?, 'unit-kg', 0, 12, 1, 1, ?)`, unitID, productID, now); err != nil {
				t.Fatalf("seed alt unit: %v", err)
			}
			purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, ProductUnitID: unitID, Quantity: 2, UnitPrice: 120000}},
			})
			if err != nil {
				t.Fatalf("purchase in packs: %v", err)
			}
			// ۲ کارتن = ۲۴ عدد؛ خالص ۲۴۰٬۰۰۰ + مالیات ۲۱٬۶۰۰ = ۲۶۱٬۶۰۰
			if purchase.Total != 261600 {
				t.Fatalf("purchase total = %d, want 261600 (240000 + 9%% tax)", purchase.Total)
			}
			var itemID string
			if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
				t.Fatalf("load purchase item: %v", err)
			}
			res, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
				PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
			})
			if err != nil {
				t.Fatalf("return one pack: %v", err)
			}
			if res.ReturnTotal != 120000 {
				t.Fatalf("return total for one pack = %d, want 120000 net", res.ReturnTotal)
			}
			if got := glNetOf(t, db, "2101"); got != -130800 {
				t.Fatalf("2101 after returning one pack = %d, want -130800 (261600-130800)", got)
			}
			if got := glNetOf(t, db, "2200"); got != 10800 {
				t.Fatalf("input VAT 2200 after return = %d, want 10800 (21600-10800)", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}
