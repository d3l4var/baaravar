// Package review — آزمون‌های بازبینی (دور هفتم): دوره مالی، کالای غیرفعال،
// مرز هشدار موجودی و مقصد نامعتبر انتقال.
package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-026: بستن دوباره دوره باید رد شود و بازگشایی با دلیل کار کند.
func TestCloseTwiceAndReopen(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV26", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	svc := closing.New(db)
	if _, err := svc.Close(ctx, testsupport.PeriodID, "پایان دوره", "review"); err != nil {
		t.Fatalf("first close failed: %v", err)
	}
	if _, err := svc.Close(ctx, testsupport.PeriodID, "دوباره", "review"); err == nil {
		t.Fatal("closing an already closed period must fail")
	}

	// بازگشایی بدون دلیل رد می‌شود
	if err := svc.Reopen(ctx, testsupport.PeriodID, "", "review"); err == nil {
		t.Fatal("reopen without reason must fail")
	}
	if err := svc.Reopen(ctx, testsupport.PeriodID, "اصلاح سند", "review"); err != nil {
		t.Fatalf("reopen failed: %v", err)
	}

	// پس از بازگشایی، ثبت سند مجاز است
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err != nil {
		t.Fatalf("posting after reopen failed: %v", err)
	}

	// بستن دوباره پس از بازگشایی مجاز است (چرخه دوم)
	if _, err := svc.Close(ctx, testsupport.PeriodID, "بستن دوباره", "review"); err != nil {
		t.Fatalf("second close after reopen failed: %v", err)
	}
}

// REVIEW-027: کالای غیرفعال نباید در فروش/خرید جدید پذیرفته شود.
func TestInactiveProductCannotBeSold(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV27", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if err := products.New(db).Deactivate(ctx, productID); err != nil {
		t.Fatalf("cannot deactivate: %v", err)
	}

	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err == nil {
		t.Fatal("selling an inactive product must be rejected")
	}
}

// REVIEW-028: مرز هشدار موجودی — برابر با حداقل، هشدار نیست؛ کمتر از حداقل، هشدار است.
func TestLowStockBoundary(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	// محصول با حداقل موجودی ۳
	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-RV28", Name: "کالا", BaseUnitID: "unit-piece",
		CostMethod: "moving_average", MinStock: 3,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: p.ID, Quantity: 3, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	rep := reporting.New(db)
	low, err := rep.LowStock(ctx)
	if err != nil {
		t.Fatalf("cannot read low stock: %v", err)
	}
	for _, r := range low {
		if r.ProductID == p.ID {
			t.Fatalf("stock equal to minimum must not be flagged, got %+v", r)
		}
	}

	// فروش یک عدد → موجودی ۲ < ۳ → هشدار
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: p.ID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	low, err = rep.LowStock(ctx)
	if err != nil {
		t.Fatalf("cannot read low stock: %v", err)
	}
	found := false
	for _, r := range low {
		if r.ProductID == p.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("stock below minimum must be flagged")
	}
}

// REVIEW-029: انتقال به حساب ناموجود یا با مبلغ بیش از موجودی باید رد شود.
func TestTransferValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	svc := cash.New(db)

	if _, err := svc.Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 50000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}

	if _, err := svc.Transfer(ctx, cash.TransferRequest{
		FromAccountID: "cash-main", ToAccountID: "no-such-account", Amount: 1000,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("transfer to unknown account must fail")
	}

	if _, err := svc.Transfer(ctx, cash.TransferRequest{
		FromAccountID: "cash-main", ToAccountID: "bank-main", Amount: 900000,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("transfer exceeding balance must fail")
	}

	var balance int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&balance); err != nil {
		t.Fatalf("cannot read balance: %v", err)
	}
	if balance != 50000 {
		t.Fatalf("balance must stay 50000 after rejected transfers, got %d", balance)
	}
}
