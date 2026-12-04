package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-049: موجودی اولیه ارزش انبار و حساب ۱۳۰۱ را هم‌زمان بالا می‌برد.
func TestOpeningBalanceKeepsInventoryValueInSync(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV49", "کالا", costing.MethodMovingAverage)

	res, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind:          stockadj.KindOpening,
		ProductID:     productID,
		Quantity:      40,
		UnitCost:      50000,
		FinancialDate: testsupport.FinancialDate,
		Reason:        "موجودی اولیه",
	})
	if err != nil {
		t.Fatalf("cannot post opening balance: %v", err)
	}
	if res.Value != 2000000 {
		t.Fatalf("opening value must be 2000000, got %d", res.Value)
	}

	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 40 || value != 2000000 {
		t.Fatalf("stock must be 40 @ 2000000, got %d @ %d", qty, value)
	}

	var accountBalance int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '1301' AND je.status = 'posted'`).Scan(&accountBalance); err != nil {
		t.Fatalf("cannot read 1301: %v", err)
	}
	if accountBalance != value {
		t.Fatalf("inventory value %d must equal account 1301 %d", value, accountBalance)
	}

	bs, err := reporting.New(db).BalanceSheet(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute balance sheet: %v", err)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet must stay balanced after opening: %+v", bs)
	}
}

// REVIEW-050: ضایعات ارزش انبار و ۱۳۰۱ را هم‌زمان کم می‌کند و هزینه ثبت می‌شود.
func TestDamageKeepsInventoryValueInSync(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV50", "کالا", costing.MethodMovingAverage)

	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 10,
		UnitCost: 30000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot post opening: %v", err)
	}

	res, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindDamage, ProductID: productID, Quantity: 4,
		FinancialDate: testsupport.FinancialDate, Reason: "ضایعات",
	})
	if err != nil {
		t.Fatalf("cannot post damage: %v", err)
	}
	if res.Value != 120000 {
		t.Fatalf("damage value must be 120000, got %d", res.Value)
	}

	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 6 || value != 180000 {
		t.Fatalf("stock must be 6 @ 180000, got %d @ %d", qty, value)
	}

	var accountBalance int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '1301' AND je.status = 'posted'`).Scan(&accountBalance); err != nil {
		t.Fatalf("cannot read 1301: %v", err)
	}
	if accountBalance != value {
		t.Fatalf("inventory value %d must equal account 1301 %d", value, accountBalance)
	}

	// سند همین ضایعات: بدهکار ۵۴۰۱ و بستانکار ۱۳۰۱ هر دو ۱۲۰٬۰۰۰
	var lossDebit, invCredit int64
	if err := db.QueryRow(
		`SELECT
		   COALESCE(SUM(CASE WHEN jl.account_code = '5401' THEN jl.debit ELSE 0 END), 0),
		   COALESCE(SUM(CASE WHEN jl.account_code = '1301' THEN jl.credit ELSE 0 END), 0)
		   FROM journal_lines jl
		   JOIN journal_entries je ON je.id = jl.journal_entry_id
		   JOIN business_events be ON be.id = je.business_event_id
		  WHERE be.source_document_id = ? AND je.status = 'posted'`,
		res.StockDocumentID).Scan(&lossDebit, &invCredit); err != nil {
		t.Fatalf("cannot read damage entry: %v", err)
	}
	if lossDebit != 120000 || invCredit != 120000 {
		t.Fatalf("damage entry must debit 5401 and credit 1301 by 120000: debit=%d credit=%d",
			lossDebit, invCredit)
	}

	bs, err := reporting.New(db).BalanceSheet(ctx, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute balance sheet: %v", err)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet must stay balanced after damage: %+v", bs)
	}
}
