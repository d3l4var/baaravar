// Package review — آزمون‌های بازبینی (دور ششم): اعتبارسنجی مقادیر مرزی
// در برگشت، صندوق و طرف حساب‌ها.
package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-023: مقدار برگشت باید بزرگ‌تر از صفر باشد.
func TestReturnQuantityMustBePositive(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV23", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 20000}},
		PaidTotal:     60000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}

	for _, qty := range []int64{0, -1} {
		if _, err := svc.Return(ctx, sales.ReturnRequest{
			SaleID:        sale.SaleID,
			FinancialDate: testsupport.FinancialDate,
			Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: qty, QualityStatus: "sellable"}},
		}); err == nil {
			t.Fatalf("expected error for return quantity %d", qty)
		}
	}
}

// REVIEW-024: مبلغ دریافت/پرداخت باید بزرگ‌تر از صفر باشد و صندوق ناموجود رد شود.
func TestCashAmountAndAccountValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	svc := cash.New(db)

	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 0,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("expected zero amount to be rejected")
	}

	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: -5000,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("expected negative amount to be rejected")
	}

	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "no-such-account", ContactID: customerID, Amount: 1000,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("expected unknown cash account to be rejected")
	}
}

// REVIEW-025: فروش با مقدار صفر یا منفی و خرید از تأمین‌کننده ناموجود رد شود.
func TestSaleAndPurchaseBoundaryValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV25", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 0, UnitPrice: 10000}},
		PaidTotal:     0,
	}); err == nil {
		t.Fatal("expected zero quantity sale to be rejected")
	}

	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: -2, UnitPrice: 10000}},
		PaidTotal:     0,
	}); err == nil {
		t.Fatal("expected negative quantity sale to be rejected")
	}

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    "no-such-supplier",
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
	}); err == nil {
		t.Fatal("expected unknown supplier to be rejected")
	}

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: "no-such-product", Quantity: 1, UnitPrice: 10000}},
	}); err == nil {
		t.Fatal("expected unknown product to be rejected")
	}
}
