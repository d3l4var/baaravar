package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-068: موجودی اولیه آورده مالک است (بستانکار ۳۰۰۱)، نه درآمد/تعدیل؛
// بنابراین سود دوره را بالا نمی‌برد.
func TestOpeningBalanceCreditsCapitalNotIncome(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV68", "کالا", "moving_average")

	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 10,
		UnitCost: 100000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot post opening: %v", err)
	}

	var capital, adjustment int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit),0) - COALESCE(SUM(jl.debit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '3001' AND je.status = 'posted'`).Scan(&capital); err != nil {
		t.Fatalf("cannot read 3001: %v", err)
	}
	if capital != 1000000 {
		t.Fatalf("capital must be credited 1000000, got %d", capital)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '5401' AND je.status = 'posted'`).Scan(&adjustment); err != nil {
		t.Fatalf("cannot read 5401: %v", err)
	}
	if adjustment != 0 {
		t.Fatalf("opening must not touch 5401, got %d", adjustment)
	}

	pnl, err := reporting.New(db).ProfitAndLoss(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute pnl: %v", err)
	}
	if pnl.OperatingExpenses != 0 {
		t.Fatalf("opening must not create operating expenses, got %d", pnl.OperatingExpenses)
	}
	if pnl.NetProfit != 0 {
		t.Fatalf("opening must not create profit, got %d", pnl.NetProfit)
	}

	bs, err := reporting.New(db).BalanceSheet(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute balance sheet: %v", err)
	}
	if !bs.Balanced || bs.TotalEquity != 1000000 {
		t.Fatalf("balance sheet must show 1000000 equity and stay balanced: %+v", bs)
	}
}

// REVIEW-069: اضافه‌شمارش (in) همچنان تعدیل درآمدی است و ضایعات هزینه.
func TestAdjustmentKindsKeepTheirAccounts(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV69", "کالا", "moving_average")

	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 10,
		UnitCost: 50000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot post opening: %v", err)
	}
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindIn, ProductID: productID, Quantity: 2,
		UnitCost: 50000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot post adjustment in: %v", err)
	}
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindDamage, ProductID: productID, Quantity: 1,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot post damage: %v", err)
	}

	var net int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '5401' AND je.status = 'posted'`).Scan(&net); err != nil {
		t.Fatalf("cannot read 5401: %v", err)
	}
	// اضافه‌شمارش ۲×۵۰٬۰۰۰ بستانکار و ضایعات ۱×۵۰٬۰۰۰ بدهکار → خالص ۵۰٬۰۰۰-
	if net != -50000 {
		t.Fatalf("expected net -50000 on 5401, got %d", net)
	}
}
