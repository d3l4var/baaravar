package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUD-044: گزارش پایان روز باید تخفیف فروش (حساب ۴۱۰۲) را مثل صورت سود و زیان
// از درآمد کم کند؛ وگرنه سود ناخالص/خالص روز بیش از واقع است.
func TestAUD044DayClosingIncludesSalesDiscount(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD44", "کالای تخفیف‌دار", costing.MethodMovingAverage)
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD44"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
		PaidTotal:     100000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	// فروش ۱ عدد به قیمت ۳۰۰ با تخفیف کل ۵۰ → دریافت ۲۵۰
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate:        testsupport.FinancialDate,
		Items:                []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 300}},
		InvoiceDiscountTotal: 50,
		PaidTotal:            250,
	}); err != nil {
		t.Fatalf("cannot sell with discount: %v", err)
	}
	z, err := reporting.New(db).DayClosing(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot build day closing: %v", err)
	}
	if z.Revenue != 250 {
		t.Fatalf("day revenue must be net of discount 250, got %d", z.Revenue)
	}
	if z.GrossProfit != 250-10000 {
		t.Fatalf("gross profit must be %d, got %d", 250-10000, z.GrossProfit)
	}
}

// AUD-045: سند اختتامیهٔ دوره در تاریخ پایان دوره نباید در هزینه‌های گزارش
// پایان روز همان تاریخ دیده شود؛ وگرنه هزینه منفی و سود کاذب نمایش می‌دهد.
func TestAUD045DayClosingExcludesPeriodClosingEntry(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD45", "کالای بستن دوره", costing.MethodMovingAverage)
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: testsupport.CreateCustomer(t, db, "مشتری AUD45"),
		Amount: 100000, FinancialDate: testsupport.FinancialDate, Description: "تأمین صندوق AUD45",
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده AUD45"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
		PaidTotal:     50000,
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
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5105", CashAccountID: "cash-main", Amount: 5000,
		FinancialDate: testsupport.FinancialDate, Description: "هزینه AUD45",
	}); err != nil {
		t.Fatalf("cannot post expense: %v", err)
	}
	if _, err := closing.New(db).Close(ctx, testsupport.PeriodID, "بستن آزمون AUD45", "review"); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	// تاریخ پایان دوره (CloseDate) فقط سند اختتامیه دارد و معاملهٔ واقعی ندارد
	z, err := reporting.New(db).DayClosing(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot build day closing on close date: %v", err)
	}
	if z.Expenses != 0 {
		t.Fatalf("closing entry must not appear as day expenses, got %d", z.Expenses)
	}
	if z.Revenue != 0 {
		t.Fatalf("closing entry must not appear as day revenue, got %d", z.Revenue)
	}
	if z.NetProfit != 0 {
		t.Fatalf("day net profit on close date must be zero, got %d", z.NetProfit)
	}
}
