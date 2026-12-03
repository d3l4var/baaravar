// Package review — آزمون‌های بازبینی یکپارچگی مالی
//
// این تست‌ها رفتارهای حساسی را بررسی می‌کنند که در بازبینی دوره‌ای ممکن است
// بی‌سر‌و‌صدا خراب شوند: بازگشایی و بستن دوباره دوره، برگشت فروش نسیه،
// و یکپارچگی دفتر کل و Projection موجودی پس از یک چرخه کامل.
package review_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func balanceOf(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	bal, err := accounting.New(db).Balance(context.Background(), code, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read account %s: %v", code, err)
	}
	return bal
}

// assertLedgerIntact هر سند قطعی باید متوازن باشد و تراز کل برابر.
func assertLedgerIntact(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(
		`SELECT je.id,
		        (SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE journal_entry_id = je.id),
		        (SELECT COALESCE(SUM(credit), 0) FROM journal_lines WHERE journal_entry_id = je.id)
		   FROM journal_entries je WHERE je.status = 'posted'`)
	if err != nil {
		t.Fatalf("cannot read entries: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var debit, credit int64
		if err := rows.Scan(&id, &debit, &credit); err != nil {
			t.Fatalf("cannot scan entry: %v", err)
		}
		if debit != credit {
			t.Fatalf("entry %s is unbalanced: %d != %d", id, debit, credit)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows error: %v", err)
	}

	debit, credit, err := accounting.New(db).TrialBalance(context.Background(), testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance must be equal: %d != %d", debit, credit)
	}
}

// REVIEW-001: بستن → بازگشایی → ثبت جدید → بستن دوباره باید کار کند.
func TestRecloseAfterReopen(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV1", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal:     500000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	svc := closing.New(db)
	first, err := svc.Close(ctx, testsupport.PeriodID, "بستن اول", "مدیر")
	if err != nil {
		t.Fatalf("first close failed: %v", err)
	}
	if first.NetProfit != 100000 {
		t.Fatalf("expected profit 100000, got %d", first.NetProfit)
	}

	if err := svc.Reopen(ctx, testsupport.PeriodID, "اصلاح", "مدیر"); err != nil {
		t.Fatalf("cannot reopen: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
		PaidTotal:     200000,
	}); err != nil {
		t.Fatalf("cannot sell after reopen: %v", err)
	}

	second, err := svc.Close(ctx, testsupport.PeriodID, "بستن دوم", "مدیر")
	if err != nil {
		t.Fatalf("second close failed: %v", err)
	}
	if second.NetProfit != 40000 {
		t.Fatalf("expected second-period profit 40000, got %d", second.NetProfit)
	}
	// ۱۰۰٬۰۰۰ + ۴۰٬۰۰۰ = ۱۴۰٬۰۰۰ سود انباشته
	if got := balanceOf(t, db, "3002"); got != -140000 {
		t.Fatalf("expected retained earnings 140000 credit, got %d", got)
	}
	assertLedgerIntact(t, db)
}

// REVIEW-002: برگشت فروش نسیه باید دریافتنی را کاهش دهد، نه صندوق را.
func TestCreditSaleReturnCreditsReceivable(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV2", "کالا", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("cannot post credit sale: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}

	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	if got := balanceOf(t, db, "1101"); got != 0 {
		t.Fatalf("return of credit sale must not touch cash, got %d", got)
	}
	// دریافتنی: ۳۰۰٬۰۰۰ بدهکار − ۱۰۰٬۰۰۰ بستانکار (برگشت) = ۲۰۰٬۰۰۰
	if got := balanceOf(t, db, "1201"); got != 200000 {
		t.Fatalf("expected net receivable 200000, got %d", got)
	}
	if got := balanceOf(t, db, "4101"); got != 100000 {
		t.Fatalf("expected sales return debit 100000, got %d", got)
	}

	var balance int64
	var status string
	if err := db.QueryRow(`SELECT balance, status FROM receivables WHERE source_document_id = ?`, sale.SaleID).
		Scan(&balance, &status); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	if balance != 200000 || status != "partial" {
		t.Fatalf("expected receivable 200000/partial, got %d/%s", balance, status)
	}
	assertLedgerIntact(t, db)
}

// REVIEW-003: یکپارچگی کامل پس از چرخه خرید/فروش/برگشت/دریافت/بستن.
func TestLedgerIntegrityAcrossFullCycle(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV3", "کالا", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	pur := purchasing.New(db)
	if _, err := pur.Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 20, UnitPrice: 70000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	cashSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal:     500000,
	})
	if err != nil {
		t.Fatalf("cannot cash sale: %v", err)
	}
	creditSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 4, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("cannot credit sale: %v", err)
	}

	var receivableID string
	if err := db.QueryRow(`SELECT id FROM receivables WHERE source_document_id = ?`, creditSale.SaleID).
		Scan(&receivableID); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 200000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 200000}},
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}

	var cashItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, cashSale.SaleID).Scan(&cashItemID); err != nil {
		t.Fatalf("cannot read cash sale item: %v", err)
	}
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        cashSale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: cashItemID, Quantity: 1, QualityStatus: "defective"}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	assertLedgerIntact(t, db)

	// Projection موجودی باید دقیقاً از گردش‌ها بازسازی شود
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()
	mismatches, err := inventory.New().RebuildBalances(ctx, tx)
	if err != nil {
		t.Fatalf("cannot rebuild balances: %v", err)
	}
	if mismatches != 0 {
		t.Fatalf("expected 0 stock projection mismatches, got %d", mismatches)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("cannot rollback: %v", err)
	}

	// مانده حساب موجودی کالا باید با ارزش انبار برابر باشد
	_, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if got := balanceOf(t, db, "1301"); got != value {
		t.Fatalf("inventory account (%d) must equal stock value (%d)", got, value)
	}

	// بستن دوره باید بدون خطا انجام شود
	if _, err := closing.New(db).Close(ctx, testsupport.PeriodID, "پایان", "مدیر"); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	assertLedgerIntact(t, db)
}

// REVIEW-004: مانده نمایشی صندوق باید از تراکنش‌ها بازسازی‌شدنی باشد.
func TestCashProjectionRebuildable(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 250000,
		FinancialDate: testsupport.FinancialDate, Description: "پیش‌دریافت",
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}

	var balance int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&balance); err != nil {
		t.Fatalf("cannot read cash account: %v", err)
	}
	if balance != 250000 {
		t.Fatalf("expected cash projection 250000, got %d", balance)
	}

	// خراب کردن عمدی Projection و بازسازی آن
	if _, err := db.Exec(`UPDATE cash_accounts SET current_balance = 1 WHERE id = 'cash-main'`); err != nil {
		t.Fatalf("cannot corrupt projection: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	mismatches, err := cash.New(db).RebuildBalances(ctx, tx)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("cannot rebuild: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("cannot commit: %v", err)
	}
	if mismatches != 1 {
		t.Fatalf("expected 1 mismatched account, got %d", mismatches)
	}
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&balance); err != nil {
		t.Fatalf("cannot read cash account: %v", err)
	}
	if balance != 250000 {
		t.Fatalf("expected rebuilt projection 250000, got %d", balance)
	}
}
