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

// REVIEW-047: ترازنامه پس از هر نوع عملیات متوازن می‌ماند.
func TestBalanceSheetStaysBalanced(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	rep := reporting.New(db)

	check := func(stage string) {
		t.Helper()
		bs, err := rep.BalanceSheet(ctx, testsupport.FinancialDate)
		if err != nil {
			t.Fatalf("%s: cannot compute balance sheet: %v", stage, err)
		}
		if !bs.Balanced {
			t.Fatalf("%s: balance sheet is not balanced: assets=%d liabilities=%d equity=%d profit=%d",
				stage, bs.TotalAssets, bs.TotalLiabilities, bs.TotalEquity, bs.CurrentProfit)
		}
	}

	check("empty database")

	productID := testsupport.CreateProduct(t, db, "SKU-RV47", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	// خرید نسیه → دارایی و بدهی هر دو بالا می‌روند
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 100000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	check("after credit purchase")

	// فروش نقدی
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 150000}},
		PaidTotal:     450000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	check("after cash sale")

	// دریافت از مشتری و پرداخت به تأمین‌کننده
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 100000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}
	check("after receipt")

	// هزینه
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main",
		Amount: 20000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot create expense: %v", err)
	}
	check("after expense")

	// رابطه دقیق: دارایی = بدهی + حقوق مالکانه + سود دوره
	bs, err := rep.BalanceSheet(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute final balance sheet: %v", err)
	}
	if bs.TotalAssets != bs.TotalLiabilities+bs.TotalEquity+bs.CurrentProfit {
		t.Fatalf("identity broken: %d != %d + %d + %d",
			bs.TotalAssets, bs.TotalLiabilities, bs.TotalEquity, bs.CurrentProfit)
	}
	// موجودی کالا باید در دارایی‌ها باشد
	var inventoryInAssets bool
	for _, line := range bs.Assets {
		if line.Code == "1301" && line.Amount > 0 {
			inventoryInAssets = true
		}
	}
	if !inventoryInAssets {
		t.Fatal("inventory (1301) must appear in assets")
	}
}

// REVIEW-048: گردش کالا با مانده تجمعی و شماره سند درست است.
func TestStockCardexRunningBalance(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV48", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 60000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 90000}},
		PaidTotal:     180000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	cardex, err := reporting.New(db).StockCardex(ctx, productID, "", "")
	if err != nil {
		t.Fatalf("cannot compute cardex: %v", err)
	}
	if cardex.OpeningQty != 0 {
		t.Fatalf("opening must be 0, got %d", cardex.OpeningQty)
	}
	if len(cardex.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(cardex.Lines))
	}
	if cardex.Lines[0].Quantity != 5 || cardex.Lines[0].RunningBalance != 5 {
		t.Fatalf("first line wrong: %+v", cardex.Lines[0])
	}
	if cardex.Lines[1].Quantity != -2 || cardex.Lines[1].RunningBalance != 3 {
		t.Fatalf("second line wrong: %+v", cardex.Lines[1])
	}
	if cardex.ClosingQty != 3 || cardex.TotalIn != 5 || cardex.TotalOut != 2 {
		t.Fatalf("totals wrong: closing=%d in=%d out=%d",
			cardex.ClosingQty, cardex.TotalIn, cardex.TotalOut)
	}
	if cardex.Lines[1].DocumentNo == "" {
		t.Fatal("sale line must carry the document number")
	}

	// بازه‌ای که فقط فروش را شامل شود → مانده ابتدا ۵
	cardex, err = reporting.New(db).StockCardex(ctx, productID,
		testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute ranged cardex: %v", err)
	}
	if cardex.OpeningQty != 0 || cardex.ClosingQty != 3 {
		t.Fatalf("same-day range: opening=%d closing=%d", cardex.OpeningQty, cardex.ClosingQty)
	}
}
