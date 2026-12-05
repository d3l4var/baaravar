package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-082: برگشت فروش نقدی مشمول مالیات، مالیات خروجی (۲۲۰۰) را معکوس
// می‌کند و صندوق را به اندازه مبلغ ناخالص برمی‌گرداند.
func TestSaleReturnReversesOutputTax(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV82", "کالا", "moving_average")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۲"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
		t.Fatalf("cannot enable tax: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
		t.Fatalf("cannot set tax rate: %v", err)
	}

	// فروش نقدی ۲×۱۰٬۰۰۰ + ۹٪ = ۲۱٬۸۰۰
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 10000}},
		PaidTotal:     21800,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).
		Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	// برگشت ۱ از ۲ → مالیات برگشتی ۹۰۰
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	var taxBalance, cashBalance, revenue int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit),0)-COALESCE(SUM(jl.debit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='2200' AND je.status='posted'`).Scan(&taxBalance); err != nil {
		t.Fatalf("cannot read 2200: %v", err)
	}
	if taxBalance != 900 {
		t.Fatalf("output VAT must drop to 900 after returning half, got %d", taxBalance)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1101' AND je.status='posted'`).Scan(&cashBalance); err != nil {
		t.Fatalf("cannot read 1101: %v", err)
	}
	if cashBalance != 10900 {
		t.Fatalf("cash must be 10900 after refunding 10900, got %d", cashBalance)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit),0)-COALESCE(SUM(jl.debit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='4001' AND je.status='posted'`).Scan(&revenue); err != nil {
		t.Fatalf("cannot read 4001: %v", err)
	}
	if revenue != 20000 {
		t.Fatalf("revenue must stay 20000 (tax excluded), got %d", revenue)
	}
	// برگشت ۱۰٬۰۰۰ به ۴۱۰۱ می‌رود
	var salesReturn int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='4101' AND je.status='posted'`).Scan(&salesReturn); err != nil {
		t.Fatalf("cannot read 4101: %v", err)
	}
	if salesReturn != 10000 {
		t.Fatalf("sales return must be 10000 net, got %d", salesReturn)
	}
}

// REVIEW-083: برگشت فروش نسیه مشمول مالیات، دریافتنی را به مبلغ ناخالص کاهش
// می‌دهد و مالیات خروجی را معکوس می‌کند؛ مازاد به بستانکاری مشتری می‌رود.
func TestCreditSaleReturnWithTax(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV83", "کالا", "moving_average")
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۸۳")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۳"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
		t.Fatalf("cannot enable tax: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
		t.Fatalf("cannot set tax rate: %v", err)
	}
	// فروش نسیه ۲×۱۰٬۰۰۰ + مالیات = ۲۱٬۸۰۰ بدهی مشتری
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 10000}},
	})
	if err != nil {
		t.Fatalf("cannot sell on credit: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).
		Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	// مشتری نیمی از بدهی را می‌پردازد تا برگشت، مازاد بستانکاری بسازد
	var recvID string
	var recvBalance int64
	if err := db.QueryRow(
		`SELECT id, balance FROM receivables WHERE source_document_id = ?`, sale.SaleID).
		Scan(&recvID, &recvBalance); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	half := recvBalance / 2
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: half,
		FinancialDate: testsupport.FinancialDate, Description: "پرداخت بخشی",
		Allocations: []cash.Allocation{{ReceivableID: recvID, Amount: half}},
	}); err != nil {
		t.Fatalf("cannot settle part: %v", err)
	}

	// برگشت کامل ۲ عدد → ۲۱٬۸۰۰
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	var taxBalance, receivable int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit),0)-COALESCE(SUM(jl.debit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='2200' AND je.status='posted'`).Scan(&taxBalance); err != nil {
		t.Fatalf("cannot read 2200: %v", err)
	}
	if taxBalance != 0 {
		t.Fatalf("output VAT must be fully reversed, got %d", taxBalance)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1201' AND je.status='posted'`).Scan(&receivable); err != nil {
		t.Fatalf("cannot read 1201: %v", err)
	}
	if receivable != 0 {
		t.Fatalf("receivable must be settled, got %d", receivable)
	}
	// مازاد بستانکاری ۱۰٬۹۰۰ (نیمه پرداخت‌نشده)
	var credit int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit),0)-COALESCE(SUM(jl.debit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='2300' AND je.status='posted'`).Scan(&credit); err != nil {
		t.Fatalf("cannot read 2300: %v", err)
	}
	if credit != 10900 {
		t.Fatalf("customer credit must be 10900, got %d", credit)
	}
}

// REVIEW-084: برگشت فروش ردپای ممیزی می‌گذارد.
func TestSaleReturnWritesAuditLog(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV84", "کالا", "moving_average")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۴"),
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
	ret, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	})
	if err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'sale_return' AND entity_id = ?`,
		ret.ReturnID).Scan(&n); err != nil {
		t.Fatalf("cannot read audit log: %v", err)
	}
	if n != 1 {
		t.Fatalf("sale return must write exactly one audit row, got %d", n)
	}
}
