package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// آزمون‌های سناریوی دروازهٔ تطبیق مالی (FINANCIAL_RECONCILIATION_GATE).
// هر سناریو پس از هر مرحله نامتغیرهای پایه را با testsupport.AssertInvariants
// بررسی می‌کند؛ روش بهای تمام‌شده در جایی که پشتیبانی می‌شود هر دو است.

func TestScenarioR05PurchaseReturnWithTaxAndLanded(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R05-"+method, "کالای R05", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R05")
			if _, err := db.ExecContext(ctx,
				`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
				t.Fatalf("enable tax: %v", err)
			}
			if _, err := db.ExecContext(ctx,
				`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
				t.Fatalf("set tax rate: %v", err)
			}
			purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items:      []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 10000}},
				LandedCost: 800,
			})
			if err != nil {
				t.Fatalf("purchase: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			var itemID string
			if err := db.QueryRowContext(ctx,
				`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
				t.Fatalf("load purchase item: %v", err)
			}
			if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
				PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 2}},
			}); err != nil {
				t.Fatalf("return: %v", err)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

func TestScenarioR07R08SalesWithTaxAndPartialReceipt(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-R07", "کالای R07", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری R07")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R07")
	if _, err := db.ExecContext(ctx,
		`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
		t.Fatalf("set tax rate: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
		t.Fatalf("enable tax: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	testsupport.AssertInvariants(t, db)

	// R07: فروش نقدی ۲ قلم + مالیات
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 15000}},
		PaidTotal:     32700,
	}); err != nil {
		t.Fatalf("cash sale: %v", err)
	}
	testsupport.AssertInvariants(t, db)

	// R08: فروش نسیه ۳ قلم، دریافت جزئی ۲۰٬۰۰۰
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 15000}},
	})
	if err != nil {
		t.Fatalf("credit sale: %v", err)
	}
	testsupport.AssertInvariants(t, db)
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 20000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("partial receipt: %v", err)
	}
	testsupport.AssertInvariants(t, db)
	_ = sale
}

func TestScenarioR21NegativeStockSaleIsRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-R21", "کالای R21", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری R21")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R21")

	// وضعیت فعلی شاخه: فروش بدون موجودی و بدون بهای مبنا با خطای «بهای
	// تمام‌شده نامشخص» رد می‌شود، پس هیچ اثر مالی/انبار نیمه‌کاره نمی‌ماند.
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 15000}},
	}); err == nil {
		t.Fatal("sale without any cost basis must be rejected until R21 provisional path is implemented")
	}
	testsupport.AssertInvariants(t, db)

	// پس از خرید، فروش همان کالا کامل و متوازن ثبت می‌شود.
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 12000}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 15000}},
	}); err != nil {
		t.Fatalf("sale after purchase: %v", err)
	}
	testsupport.AssertInvariants(t, db)
}
