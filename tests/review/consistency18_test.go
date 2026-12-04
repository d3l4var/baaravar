package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-059: سند با تاریخ گذشته در دوره باز ثبت می‌شود و در گزارش همان تاریخ دیده می‌شود.
func TestBackdatedDocumentsLandInTheirDate(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV59", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	// موجودی اولیه با تاریخ گذشته
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 10,
		UnitCost: 50000, FinancialDate: "2026-06-01", Reason: "اول دوره",
	}); err != nil {
		t.Fatalf("cannot post backdated opening: %v", err)
	}

	// فروش با تاریخ گذشته (۲ روز بعد از موجودی اولیه)
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: "2026-06-03",
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 80000}},
		PaidTotal:     160000,
	}); err != nil {
		t.Fatalf("cannot post backdated sale: %v", err)
	}

	// ترازنامه تا ۲۰۲۶-۰۶-۰۲ نباید فروش را ببیند
	before, err := reporting.New(db).BalanceSheet(ctx, "2026-06-02")
	if err != nil {
		t.Fatalf("cannot compute balance sheet: %v", err)
	}
	var cashBefore int64
	for _, l := range before.Assets {
		if l.Code == "1101" {
			cashBefore = l.Amount
		}
	}
	if cashBefore != 0 {
		t.Fatalf("cash before the sale must be 0, got %d", cashBefore)
	}

	// تا ۲۰۲۶-۰۶-۰۳ باید ۱۶۰٬۰۰۰ صندوق باشد
	after, err := reporting.New(db).BalanceSheet(ctx, "2026-06-03")
	if err != nil {
		t.Fatalf("cannot compute balance sheet: %v", err)
	}
	var cashAfter int64
	for _, l := range after.Assets {
		if l.Code == "1101" {
			cashAfter = l.Amount
		}
	}
	if cashAfter != 160000 {
		t.Fatalf("cash on the sale date must be 160000, got %d", cashAfter)
	}

	// گردش کالا باید هر دو سطر را با تاریخ درست نشان دهد
	cardex, err := reporting.New(db).StockCardex(ctx, productID, "", "")
	if err != nil {
		t.Fatalf("cannot compute cardex: %v", err)
	}
	if len(cardex.Lines) != 2 {
		t.Fatalf("expected 2 movements, got %d", len(cardex.Lines))
	}
	if cardex.Lines[0].Date != "2026-06-01" || cardex.Lines[1].Date != "2026-06-03" {
		t.Fatalf("movement dates wrong: %v / %v", cardex.Lines[0].Date, cardex.Lines[1].Date)
	}
	_ = supplierID
	_ = customerID
}

// REVIEW-060: سند در دوره بسته‌شده رد می‌شود (هر ماژول).
func TestDocumentsRejectedInClosedPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV60", "کالا", "moving_average")

	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 5,
		UnitCost: 10000, FinancialDate: "2026-06-01",
	}); err != nil {
		t.Fatalf("cannot post opening: %v", err)
	}

	// یک فروش ثبت می‌کنیم تا دوره مانده سود و زیان داشته باشد و قابل بستن شود
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err != nil {
		t.Fatalf("cannot sell before closing: %v", err)
	}

	// بستن دوره تست
	if _, err := closing.New(db).Close(ctx, testsupport.PeriodID, "بستن دوره", "review"); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}

	// هزینه در دوره بسته‌شده
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main",
		Amount: 1000, FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("expense in a closed period must be rejected")
	}

	// فروش در دوره بسته‌شده
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err == nil {
		t.Fatal("sale in a closed period must be rejected")
	}

	// تعدیل انبار در دوره بسته‌شده
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindDamage, ProductID: productID, Quantity: 1,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("stock adjustment in a closed period must be rejected")
	}

	// دریافت نقدی در دوره بسته‌شده
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 1000,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("cash receipt in a closed period must be rejected")
	}
}
