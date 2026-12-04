package review

import (
	"context"
	"sync"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-051: دو هزینه هم‌زمان از یک صندوق نباید بیش از موجودی خرج کنند.
func TestConcurrentExpensesCannotOverspend(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 100000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot receive cash: %v", err)
	}

	svc := expenses.New(db)
	var wg sync.WaitGroup
	results := make([]error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := svc.Create(ctx, expenses.Request{
				ExpenseAccountCode: "5101", CashAccountID: "cash-main",
				Amount: 40000, FinancialDate: testsupport.FinancialDate,
			})
			results[idx] = err
		}(i)
	}
	wg.Wait()

	successes := 0
	for _, err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 2 {
		t.Fatalf("exactly 2 of 4 expenses (100000/40000) must succeed, got %d", successes)
	}

	balance := cashBalance(t, db, "cash-main")
	if balance != 20000 {
		t.Fatalf("cash must be 20000 after two 40000 expenses, got %d", balance)
	}
	if balance < 0 {
		t.Fatalf("cash box must never go negative, got %d", balance)
	}
}

// REVIEW-052: ضایعات بیش از موجودی مجاز است (ADR-004) و ارزش منفی نمی‌شود.
func TestDamageBeyondStockKeepsValueConsistent(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV52", "کالا", "moving_average")

	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 3,
		UnitCost: 100000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot post opening: %v", err)
	}

	// ضایعات ۵ عدد از موجودی ۳ → موجودی منفی ۲
	res, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindDamage, ProductID: productID, Quantity: 5,
		FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("damage beyond stock must be allowed (ADR-004): %v", err)
	}
	if res.Value < 0 {
		t.Fatalf("damage value must not be negative, got %d", res.Value)
	}

	var qty int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`,
		productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read quantity: %v", err)
	}
	if qty != -2 {
		t.Fatalf("stock must be -2, got %d", qty)
	}

	bs, err := reporting.New(db).BalanceSheet(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute balance sheet: %v", err)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet must stay balanced with negative stock: %+v", bs)
	}
}

// REVIEW-053: هزینه از حساب بانکی می‌تواند موجودی را منفی کند (اضافه‌برداشت).
func TestBankExpenseAllowsOverdraft(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	res, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5103", CashAccountID: "bank-main",
		Amount: 50000, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("bank expense must be allowed even with zero balance: %v", err)
	}
	if res.Amount != 50000 {
		t.Fatalf("unexpected amount %d", res.Amount)
	}
	if balance := cashBalance(t, db, "bank-main"); balance != -50000 {
		t.Fatalf("bank balance must be -50000, got %d", balance)
	}
}

// REVIEW-054: ترازنامه تاریخی (asOf در گذشته) فقط اسناد تا آن تاریخ را می‌بیند.
func TestBalanceSheetHistoricalAsOf(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	rep := reporting.New(db)

	productID := testsupport.CreateProduct(t, db, "SKU-RV54", "کالا", "moving_average")
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 10,
		UnitCost: 100000, FinancialDate: "2026-06-01",
	}); err != nil {
		t.Fatalf("cannot post opening: %v", err)
	}

	before, err := rep.BalanceSheet(ctx, "2026-05-31")
	if err != nil {
		t.Fatalf("cannot compute historical balance sheet: %v", err)
	}
	if before.TotalAssets != 0 {
		t.Fatalf("balance sheet before the opening must be empty, got assets %d", before.TotalAssets)
	}

	after, err := rep.BalanceSheet(ctx, "2026-06-01")
	if err != nil {
		t.Fatalf("cannot compute balance sheet on the date: %v", err)
	}
	if after.TotalAssets != 1000000 {
		t.Fatalf("assets on 2026-06-01 must be 1000000, got %d", after.TotalAssets)
	}
	if !after.Balanced {
		t.Fatalf("historical balance sheet must balance: %+v", after)
	}
}
