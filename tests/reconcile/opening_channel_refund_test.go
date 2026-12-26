package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// R01: موجودی اولیه (opening) — مقدار و ارزش انبار با ۱۳۰۱ و سرمایهٔ ۳۰۰۱
// تطبیق دارد و ترازنامه متوازن می‌ماند.
func TestScenarioR01OpeningInventoryAndCapital(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R01", "کالای اول دوره", method)

			if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
				Kind: stockadj.KindOpening, ProductID: productID, Quantity: 10, UnitCost: 1200,
				FinancialDate: testsupport.FinancialDate, Reason: "موجودی اول دوره",
			}); err != nil {
				t.Fatalf("opening inventory: %v", err)
			}
			if got := glNetOf(t, db, "1301"); got != 12000 {
				t.Fatalf("1301 after opening = %d, want 12000", got)
			}
			if got := glNetOf(t, db, "3001"); got != -12000 {
				t.Fatalf("opening capital 3001 = %d, want -12000 (credit)", got)
			}
			if got := glNetOf(t, db, "4001") + glNetOf(t, db, "4901"); got != 0 {
				t.Fatalf("opening must not create revenue, got %d", got)
			}
			rows, err := reporting.New(db).StockOnHand(ctx)
			if err != nil {
				t.Fatalf("StockOnHand: %v", err)
			}
			for _, r := range rows {
				if r.ProductID == productID && (r.Quantity != 10 || r.Value != 12000) {
					t.Fatalf("opening stock row = %d/%d, want 10/12000", r.Quantity, r.Value)
				}
			}
			bs, err := reporting.New(db).BalanceSheet(ctx, "")
			if err != nil {
				t.Fatalf("BalanceSheet: %v", err)
			}
			if !bs.Balanced {
				t.Fatalf("balance sheet must stay balanced after opening inventory: %+v", bs)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R02: کانال‌های پرداخت خرید — نقد، POS، بانک و نسیه هر کدام فقط حساب خود را
// تغییر می‌دهند و بدهی/مالیات درست ثبت می‌شود.
func TestScenarioR02PurchasePaymentChannels(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R02")
			customerID := testsupport.CreateCustomer(t, db, "مشتری R02")
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R02", "کالای R02", method)

			// تأمین نقدینگی برای کانال‌ها از مسیر رسمی دریافت وجه (دفتر کل هم‌گام می‌ماند)
			for _, acct := range []string{"cash-main", "pos-main", "bank-main"} {
				if _, err := cash.New(db).Receive(ctx, cash.Request{
					CashAccountID: acct, ContactID: customerID, Amount: 100000,
					FinancialDate: testsupport.FinancialDate,
				}); err != nil {
					t.Fatalf("fund %s: %v", acct, err)
				}
			}
			testsupport.AssertInvariants(t, db)

			for _, ch := range []struct {
				name string
				acct string
			}{
				{"cash", "cash-main"}, {"pos", "pos-main"}, {"bank", "bank-main"},
			} {
				before := balanceOfAccount(t, db, ch.acct)
				if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
					SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
					Items:     []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
					PaidTotal: 10000, CashAccountID: ch.acct,
				}); err != nil {
					t.Fatalf("%s purchase: %v", ch.name, err)
				}
				if got := balanceOfAccount(t, db, ch.acct); got != before-10000 {
					t.Fatalf("%s channel balance = %d, want %d", ch.name, got, before-10000)
				}
				testsupport.AssertInvariants(t, db)
			}

			// خرید نسیه: فقط بدهی، بدون تغییر صندوق‌ها
			cashBefore := balanceOfAccount(t, db, "cash-main")
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
			}); err != nil {
				t.Fatalf("credit purchase: %v", err)
			}
			if got := balanceOfAccount(t, db, "cash-main"); got != cashBefore {
				t.Fatalf("credit purchase changed cash-main: %d -> %d", cashBefore, got)
			}
			if got := glNetOf(t, db, "2101"); got != -10000 {
				t.Fatalf("2101 after credit purchase = %d, want -10000", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R12: فروش نقدی و برگشت جزئی/کامل — بازپرداخت از حساب همان فروش، کاهش درآمد
// و بهای تمام‌شده و مقدار فروش‌رفته.
func TestScenarioR12CashSaleRefundAndReturns(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R12", "کالای R12", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R12")
			customerID := testsupport.CreateCustomer(t, db, "مشتری R12")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}}, PaidTotal: 10000,
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			_ = customerID
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				FinancialDate: testsupport.FinancialDate, CashAccountID: "pos-main",
				Items: []sales.Item{{ProductID: productID, Quantity: 4, UnitPrice: 2000}}, PaidTotal: 8000,
			})
			if err != nil {
				t.Fatalf("cash sale: %v", err)
			}
			posBefore := balanceOfAccount(t, db, "pos-main")
			if posBefore != 8000 {
				t.Fatalf("pos-main after sale = %d, want 8000", posBefore)
			}
			var itemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
				t.Fatalf("load sale item: %v", err)
			}

			// برگشت جزئی ۲ واحد: بازپرداخت از همان POS بدون نیاز به حساب صریح
			partial, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 2, QualityStatus: "sellable"}},
			})
			if err != nil {
				t.Fatalf("partial return: %v", err)
			}
			if partial.ReturnTotal != 4000 || partial.RecoveredCost != 2000 {
				t.Fatalf("partial return total/recovered = %d/%d, want 4000/2000", partial.ReturnTotal, partial.RecoveredCost)
			}
			if got := balanceOfAccount(t, db, "pos-main"); got != 4000 {
				t.Fatalf("pos-main after partial refund = %d, want 4000", got)
			}
			testsupport.AssertInvariants(t, db)

			// برگشت کامل باقی‌مانده (۲ واحد) → هر ۴ واحد برگشت، مقدار فروش‌رفته صفر
			full, err := sales.New(db).Return(ctx, sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 2, QualityStatus: "sellable"}},
			})
			if err != nil {
				t.Fatalf("remaining return: %v", err)
			}
			if partial.ReturnTotal+full.ReturnTotal != 8000 {
				t.Fatalf("total returned revenue = %d, want 8000", partial.ReturnTotal+full.ReturnTotal)
			}
			if got := balanceOfAccount(t, db, "pos-main"); got != 0 {
				t.Fatalf("pos-main after full refund = %d, want 0", got)
			}
			var remaining int64
			if err := db.QueryRow(`SELECT quantity - returned_quantity FROM sale_items WHERE id = ?`, itemID).Scan(&remaining); err != nil {
				t.Fatalf("read remaining sold quantity: %v", err)
			}
			if remaining != 0 {
				t.Fatalf("remaining sold quantity = %d, want 0", remaining)
			}
			if got := glNetOf(t, db, "5001"); got != 0 {
				t.Fatalf("COGS 5001 after full return = %d, want 0 (10000? net all returned)", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}
