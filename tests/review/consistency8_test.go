// Package review — آزمون‌های بازبینی (دور هشتم): برگشت کالای معیوب،
// تخصیص متقاطع، اضافه‌پرداخت خرید و برگشت پس از بستن دوره.
package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-030: برگشت کالای معیوب نباید موجودی قابل‌فروش را زیاد کند.
func TestUnsellableReturnDoesNotIncreaseSellableStock(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV30", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
		PaidTotal:     40000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}

	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "unsellable"}},
	}); err != nil {
		t.Fatalf("return failed: %v", err)
	}

	// موجودی کل: ۵ − ۲ + ۱ = ۴؛ اما موجودی قابل‌فروش باید ۳ باشد
	var mainQty, wasteQty int64
	if err := db.QueryRow(
		`SELECT COALESCE(quantity_balance, 0) FROM stock_balances
		  WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&mainQty); err != nil {
		t.Fatalf("cannot read main stock: %v", err)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(quantity_balance, 0) FROM stock_balances
		  WHERE product_id = ? AND stock_location_id = 'loc-waste'`, productID).Scan(&wasteQty); err != nil {
		t.Fatalf("cannot read waste stock: %v", err)
	}
	if mainQty != 3 {
		t.Fatalf("sellable stock must stay 3, got %d", mainQty)
	}
	if wasteQty != 1 {
		t.Fatalf("unsellable return must land in waste (1), got %d", wasteQty)
	}
}

// REVIEW-031: دریافت نباید به طلب مشتری دیگری تخصیص یابد.
func TestReceiptCannotAllocateAnotherCustomersReceivable(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV31", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerA := testsupport.CreateCustomer(t, db, "مشتری الف")
	customerB := testsupport.CreateCustomer(t, db, "مشتری ب")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	saleA, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerA, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var receivableA string
	if err := db.QueryRow(`SELECT id FROM receivables WHERE source_document_id = ?`, saleA.SaleID).
		Scan(&receivableA); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}

	// دریافت از مشتری ب با تخصیص به طلب مشتری الف
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerB, Amount: 20000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableA, Amount: 20000}},
	}); err == nil {
		t.Fatal("allocating a receipt to another customer's receivable must fail")
	}

	// طلب مشتری الف باید دست‌نخورده بماند
	var balance int64
	if err := db.QueryRow(`SELECT balance FROM receivables WHERE id = ?`, receivableA).Scan(&balance); err != nil {
		t.Fatalf("cannot read receivable balance: %v", err)
	}
	if balance != 20000 {
		t.Fatalf("receivable must stay 20000, got %d", balance)
	}
}

// REVIEW-032: اضافه‌پرداخت در خرید باید صریحاً رد شود (نه بدهی منفی).
func TestPurchaseOverpaymentHandled(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV32", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 10000}},
		PaidTotal: 30000, // ۱۰٬۰۰۰ بیشتر از مبلغ فاکتور
	}); err == nil {
		t.Fatal("overpayment must be rejected explicitly")
	}

	// خرید درست ثبت می‌شود و بدهی صفر می‌ماند
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 10000}},
		PaidTotal: 20000,
	}); err != nil {
		t.Fatalf("valid purchase failed: %v", err)
	}

	// مبلغ اضافه نباید به‌عنوان بدهی منفی ثبت شود
	var payableDue int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(balance), 0) FROM payables WHERE contact_id = ?`, supplierID).
		Scan(&payableDue); err != nil {
		t.Fatalf("cannot read payables: %v", err)
	}
	if payableDue < 0 {
		t.Fatalf("payables must not go negative, got %d", payableDue)
	}
}

// REVIEW-033: برگشت از فروش پس از بستن دوره باید رد شود.
func TestReturnAfterPeriodCloseRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV33", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
		PaidTotal:     40000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}

	if _, err := closing.New(db).Close(ctx, testsupport.PeriodID, "بستن", "review"); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}

	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err == nil {
		t.Fatal("return into a closed period must be rejected")
	}
}
