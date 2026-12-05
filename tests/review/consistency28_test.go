package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-085: گزارش پایان روز (Z-Report) اعداد روز را درست تجمیع می‌کند و
// هیچ اثری روی داده نمی‌گذارد.
func TestDayClosingReport(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV85", "کالا", "moving_average")
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۸۵")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۵")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 500000,
		FinancialDate: testsupport.FinancialDate, Description: "تأمین صندوق",
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
		PaidTotal:     100000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	// فروش نقدی ۲×۲۰٬۰۰۰
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
		PaidTotal:     40000,
	}); err != nil {
		t.Fatalf("cannot sell cash: %v", err)
	}
	// فروش نسیه ۱×۲۰٬۰۰۰
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
	}); err != nil {
		t.Fatalf("cannot sell credit: %v", err)
	}
	// هزینه ۵٬۰۰۰
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5105", CashAccountID: "cash-main", Amount: 5000,
		FinancialDate: testsupport.FinancialDate, Description: "لوازم",
	}); err != nil {
		t.Fatalf("cannot post expense: %v", err)
	}

	z, err := reporting.New(db).DayClosing(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot build day closing: %v", err)
	}

	if z.SalesCount != 2 {
		t.Fatalf("sales count must be 2, got %d", z.SalesCount)
	}
	if z.SalesTotal != 60000 {
		t.Fatalf("sales total must be 60000, got %d", z.SalesTotal)
	}
	if z.CashReceived != 40000 {
		t.Fatalf("cash received must be 40000, got %d", z.CashReceived)
	}
	if z.CreditTotal != 20000 {
		t.Fatalf("credit total must be 20000, got %d", z.CreditTotal)
	}
	if z.Revenue != 60000 {
		t.Fatalf("revenue must be 60000, got %d", z.Revenue)
	}
	// بهای ۳ عدد: ۳ × ۱۰٬۰۰۰
	if z.COGS != 30000 {
		t.Fatalf("cogs must be 30000, got %d", z.COGS)
	}
	if z.GrossProfit != 30000 {
		t.Fatalf("gross profit must be 30000, got %d", z.GrossProfit)
	}
	if z.Expenses != 5000 {
		t.Fatalf("expenses must be 5000, got %d", z.Expenses)
	}
	if z.NetProfit != 25000 {
		t.Fatalf("net profit must be 25000, got %d", z.NetProfit)
	}
	// صندوق: ۵۰۰٬۰۰۰ - ۱۰۰٬۰۰۰ (خرید نقدی) + ۴۰٬۰۰۰ (فروش نقدی) - ۵٬۰۰۰
	if z.CashBalance != 435000 {
		t.Fatalf("cash balance must be 435000, got %d", z.CashBalance)
	}
	if z.ReturnsCount != 0 || z.ReturnsTotal != 0 {
		t.Fatalf("no returns expected, got count=%d total=%d", z.ReturnsCount, z.ReturnsTotal)
	}

	// گزارش نباید داده‌ای تغییر دهد: اجرای دوباره همان اعداد را می‌دهد
	z2, err := reporting.New(db).DayClosing(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot rebuild day closing: %v", err)
	}
	if z2 != z {
		t.Fatalf("day closing must be stable: %+v != %+v", z2, z)
	}
}

// REVIEW-086: برگشت فروش و مالیات در Z-Report دیده می‌شوند.
func TestDayClosingIncludesReturns(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV86", "کالا", "moving_average")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۶"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
		PaidTotal:     40000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).
		Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	z, err := reporting.New(db).DayClosing(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot build day closing: %v", err)
	}
	if z.ReturnsCount != 1 {
		t.Fatalf("returns count must be 1, got %d", z.ReturnsCount)
	}
	if z.ReturnsTotal != 20000 {
		t.Fatalf("returns total must be 20000, got %d", z.ReturnsTotal)
	}
	// درآمد خالص = ۴۰٬۰۰۰ فروش - ۲۰٬۰۰۰ برگشت
	if z.Revenue != 20000 {
		t.Fatalf("net revenue must be 20000 after return, got %d", z.Revenue)
	}
}
