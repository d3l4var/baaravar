package review

import (
	"context"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-080: برگشت خرید مشمول مالیات، مالیات ورودی (۲۲۰۰) را معکوس می‌کند و
// بدهی تأمین‌کننده را به اندازه مبلغ فاکتور (کالا + مالیات) کاهش می‌دهد.
func TestPurchaseReturnReversesInputTax(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV80", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۰")

	if _, err := db.Exec(`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
		t.Fatalf("cannot enable tax: %v", err)
	}
	if _, err := db.Exec(`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
		t.Fatalf("cannot set tax rate: %v", err)
	}

	// خرید نسیه ۱۰×۱۰٬۰۰۰ + ۹٪ مالیات = ۱۰۹٬۰۰۰
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	var purchaseItemID string
	var purchaseID string
	if err := db.QueryRow(
		`SELECT pi.id, pi.purchase_id FROM purchase_items pi
		   JOIN purchases p ON p.id = pi.purchase_id
		  WHERE pi.product_id = ?`, productID).Scan(&purchaseItemID, &purchaseID); err != nil {
		t.Fatalf("cannot read purchase item: %v", err)
	}

	// برگشت ۵ از ۱۰ → مالیات برگشتی ۴٬۵۰۰
	if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID:    purchaseID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.ReturnItem{{PurchaseItemID: purchaseItemID, Quantity: 5}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	var taxBalance, payableBalance, inventory int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='2200' AND je.status='posted'`).Scan(&taxBalance); err != nil {
		t.Fatalf("cannot read 2200: %v", err)
	}
	// مالیات ورودی خرید ۹٬۰۰۰ بدهکار شد؛ برگشت ۴٬۵۰۰ از آن را بستانکار می‌کند
	if taxBalance != 4500 {
		t.Fatalf("input VAT must be reduced to 4500, got %d", taxBalance)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.credit),0)-COALESCE(SUM(jl.debit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='2101' AND je.status='posted'`).Scan(&payableBalance); err != nil {
		t.Fatalf("cannot read 2101: %v", err)
	}
	// بدهی اولیه ۱۰۹٬۰۰۰؛ برگشت ۵۴٬۵۰۰ (۵۰٬۰۰۰ کالا + ۴٬۵۰۰ مالیات)
	if payableBalance != 54500 {
		t.Fatalf("payable must be reduced by the full invoice share (54500), got %d", payableBalance)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1301' AND je.status='posted'`).Scan(&inventory); err != nil {
		t.Fatalf("cannot read 1301: %v", err)
	}
	if inventory != 50000 {
		t.Fatalf("inventory must be 50000 (5 units left), got %d", inventory)
	}

	stock, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	var stockValue int64
	for _, row := range stock {
		stockValue += row.Value
	}
	if stockValue != inventory {
		t.Fatalf("stock value (%d) must equal 1301 (%d)", stockValue, inventory)
	}
}

// REVIEW-081: صورت جریان نقدی همهٔ رویدادهای استاندارد را برچسب‌دار می‌کند و
// هیچ ردیف «سایر (...» برای عملیات عادی تولید نمی‌شود.
func TestCashFlowLabelsCoverStandardEvents(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV81", "کالا", "moving_average")
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۸۱")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۱")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 5000}},
		PaidTotal:     10000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
		PaidTotal:     10000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	cf, err := reporting.New(db).CashFlow(ctx, "2000-01-01", "2100-01-01")
	if err != nil {
		t.Fatalf("cannot build cash flow: %v", err)
	}
	if len(cf.Lines) == 0 {
		t.Fatal("cash flow must have at least one line")
	}
	for _, l := range cf.Lines {
		if strings.HasPrefix(l.Label, "سایر (") {
			t.Fatalf("standard event must have a label, got %q", l.Label)
		}
	}
}
