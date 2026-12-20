package audit_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/contacts"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/stocktake"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func ledgerBalance(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	bal, err := accounting.New(db).Balance(context.Background(), code, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read ledger %s: %v", code, err)
	}
	return bal
}

func cashAccountBalance(t *testing.T, db *sql.DB, id string) int64 {
	t.Helper()
	var bal int64
	if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = ?`, id).Scan(&bal); err != nil {
		t.Fatalf("cannot read cash account %s: %v", id, err)
	}
	return bal
}

// AUDIT-001: collecting a received cheque must keep the cash-account projection
// aligned with the ledger account it posts to (1101).
func TestChequeCollectionKeepsCashProjectionAligned(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری چک")
	svc := cheques.New(db)
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	c, err := svc.Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: customerID, Amount: 50000,
		DueDate: due, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cannot create cheque: %v", err)
	}
	if _, err := svc.Collect(ctx, c.ID, "audit-cheque-collect-1"); err != nil {
		t.Fatalf("cannot collect cheque: %v", err)
	}

	ledger := ledgerBalance(t, db, "1101")
	projection := cashAccountBalance(t, db, "cash-main")
	if ledger != 50000 {
		t.Fatalf("ledger 1101 must be 50000 after collection, got %d", ledger)
	}
	if projection != ledger {
		t.Fatalf("cash-main projection (%d) diverged from ledger 1101 (%d) after cheque collection", projection, ledger)
	}
	var txCount int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM cash_transactions WHERE cash_account_id = 'cash-main' AND status = 'posted'`).
		Scan(&txCount); err != nil {
		t.Fatalf("cannot count cash transactions: %v", err)
	}
	if txCount != 1 {
		t.Fatalf("cheque collection must record one cash transaction, got %d", txCount)
	}
}

// AUDIT-002: settling a paid cheque must keep the cash-account projection aligned with 1101.
func TestChequeSettlementKeepsCashProjectionAligned(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	// صندوق را با دریافت نقدی پر می‌کنیم تا پرداخت چک ممکن باشد.
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 200000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	svc := cheques.New(db)
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	c, err := svc.Create(ctx, cheques.CreateRequest{
		Direction: "paid", ContactID: supplierID, Amount: 80000,
		DueDate: due, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cannot create paid cheque: %v", err)
	}
	if _, err := svc.Settle(ctx, c.ID, "audit-cheque-settle-1"); err != nil {
		t.Fatalf("cannot settle cheque: %v", err)
	}
	ledger := ledgerBalance(t, db, "1101")
	projection := cashAccountBalance(t, db, "cash-main")
	if ledger != 120000 {
		t.Fatalf("ledger 1101 must be 120000 after settlement, got %d", ledger)
	}
	if projection != ledger {
		t.Fatalf("cash-main projection (%d) diverged from ledger 1101 (%d) after cheque settlement", projection, ledger)
	}
}

// AUDIT-003: returning a discounted line in several partial returns must reverse the
// revenue, tax and cost exactly when the whole line has been returned.
func TestPartialReturnsReverseLineExactly(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD-1", "کالای برگشتی", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-AUD-1")

	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{
			ProductID: productID, Quantity: 3, UnitPrice: 100000, LineDiscount: 1,
		}},
		PaidTotal: 299999,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	if sale.Total != 299999 {
		t.Fatalf("unexpected sale total: %d", sale.Total)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := svc.Return(ctx, sales.ReturnRequest{
			SaleID:        sale.SaleID,
			FinancialDate: testsupport.FinancialDate,
			Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
		}); err != nil {
			t.Fatalf("return %d failed: %v", i+1, err)
		}
	}

	// پس از برگشت کامل، خالص درآمد فروش و بهای تمام‌شده باید صفر شود.
	revenue := -ledgerBalance(t, db, "4001") - ledgerBalance(t, db, "4101") - ledgerBalance(t, db, "4102")
	if revenue != 0 {
		t.Fatalf("net revenue must be zero after full return, got %d (4001=%d 4101=%d 4102=%d)",
			revenue, ledgerBalance(t, db, "4001"), ledgerBalance(t, db, "4101"), ledgerBalance(t, db, "4102"))
	}
	if cogs := ledgerBalance(t, db, "5001"); cogs != 0 {
		t.Fatalf("COGS must be zero after full return, got %d", cogs)
	}
	// seedStock در این آزمون سند حسابداری موجودی ثبت نمی‌کند؛ پس مانده ۱۳۰۱
	// باید به همان مقدار اولیه (صفر) برگردد.
	if inv := ledgerBalance(t, db, "1301"); inv != 0 {
		t.Fatalf("inventory ledger must return to its opening 0 after full return, got %d", inv)
	}
}

// AUDIT-004: returning the whole purchase line in several partial returns must reverse
// the payable and inventory value exactly.
func TestPartialPurchaseReturnsReverseLineExactly(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD-2", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	svc := purchasing.New(db)
	purchase, err := svc.Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{
			ProductID: productID, Quantity: 3, UnitPrice: 100000, LineDiscount: 1,
		}},
	})
	if err != nil {
		t.Fatalf("cannot post purchase: %v", err)
	}
	if purchase.Total != 299999 {
		t.Fatalf("unexpected purchase total: %d", purchase.Total)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read purchase item: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := svc.Return(ctx, purchasing.ReturnRequest{
			PurchaseID:    purchase.PurchaseID,
			FinancialDate: testsupport.FinancialDate,
			Items:         []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
		}); err != nil {
			t.Fatalf("purchase return %d failed: %v", i+1, err)
		}
	}
	if payable := ledgerBalance(t, db, "2101"); payable != 0 {
		t.Fatalf("payable must be zero after full purchase return, got %d", payable)
	}
	if inv := ledgerBalance(t, db, "1301"); inv != 0 {
		t.Fatalf("inventory must be zero after full purchase return, got %d", inv)
	}
}

// seedStock موجودی اولیه را با بهای مشخص از مسیر مستقیم انبار/بهای تمام‌شده وارد می‌کند.
func seedStock(t *testing.T, db *sql.DB, productID string, qty, unitCost int64, docID string) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()
	ev, err := events.Record(ctx, tx, events.BusinessEvent{
		EventType:        events.EventTypePurchasePosted,
		SourceDocumentID: docID,
		SourceDocType:    "purchase",
		OccurredAt:       time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC),
		FinancialDate:    testsupport.FinancialDate,
		FiscalPeriodID:   testsupport.PeriodID,
		IdempotencyKey:   "purchase.posted:" + docID,
		ContentHash:      events.HashContent(docID),
	})
	if err != nil {
		t.Fatalf("cannot record purchase event: %v", err)
	}
	if _, err := inventory.New().PostDocument(ctx, tx, inventory.Document{
		EventID: ev.EventID, DocumentType: "purchase_receipt", FinancialDate: testsupport.FinancialDate,
		SourceDocumentID: docID, SourceDocumentType: "purchase",
	}, []inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: qty}}); err != nil {
		t.Fatalf("cannot post stock: %v", err)
	}
	if _, err := costing.New(db).Receive(ctx, tx, costing.Receipt{
		EventID: ev.EventID, ProductID: productID, FinancialDate: testsupport.FinancialDate,
		Quantity: qty, UnitCost: unitCost, SourceDocumentID: docID, SourceDocumentType: "purchase",
	}); err != nil {
		t.Fatalf("cannot receive cost: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("cannot commit seed: %v", err)
	}
}

// AUDIT-005: returning goods to the supplier must reduce the payable by the invoice
// price of the returned line, not by the current average cost.
func TestPurchaseReturnReducesPayableAtInvoicePrice(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD-3", "کالای خرید", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	svc := purchasing.New(db)
	first, err := svc.Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("cannot post first purchase: %v", err)
	}
	// خرید دوم با قیمت بالاتر میانگین موزون را به ۱۵۰٬۰۰۰ می‌برد.
	if _, err := svc.Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 200000}},
	}); err != nil {
		t.Fatalf("cannot post second purchase: %v", err)
	}
	if payable := -ledgerBalance(t, db, "2101"); payable != 900000 {
		t.Fatalf("payable before return must be 900000, got %d", payable)
	}

	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, first.PurchaseID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read purchase item: %v", err)
	}
	if _, err := svc.Return(ctx, purchasing.ReturnRequest{
		PurchaseID:    first.PurchaseID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
	}); err != nil {
		t.Fatalf("cannot return to supplier: %v", err)
	}

	// بدهی باید فقط به اندازه بهای فاکتور قلم برگشتی (۱۰۰٬۰۰۰) کم شود.
	if payable := -ledgerBalance(t, db, "2101"); payable != 800000 {
		t.Fatalf("payable must drop by invoice price 100000 to 800000, got %d", payable)
	}
	// موجودی به بهای تمام‌شده میانگین (۱۵۰٬۰۰۰) کم می‌شود.
	if inv := ledgerBalance(t, db, "1301"); inv != 750000 {
		t.Fatalf("inventory must drop by average cost 150000 to 750000, got %d", inv)
	}
	// اختلاف بهای فاکتور (۱۰۰٬۰۰۰) و بهای تمام‌شده (۱۵۰٬۰۰۰) نباید گم شود:
	// ۵۰٬۰۰۰ ریال بدهکار به حساب تعدیل ارزش موجودی (۶۰۰۱) ثبت می‌شود.
	if variance := ledgerBalance(t, db, "6001"); variance != 50000 {
		t.Fatalf("return variance must be recorded as 50000 debit to 6001, got %d", variance)
	}
}

// assertCoreInvariants checks the cross-module invariants that must hold after any
// sequence of financial operations.
func assertCoreInvariants(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()

	// ۱) کل دفتر متوازن است و هر سند قطعی متوازن است.
	var debit, credit int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(debit),0), COALESCE(SUM(credit),0)
		FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		WHERE je.status = 'posted'`).Scan(&debit, &credit); err != nil {
		t.Fatalf("cannot sum ledger: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance unbalanced: debit=%d credit=%d", debit, credit)
	}
	var unbalanced int
	if err := db.QueryRow(`SELECT COUNT(*) FROM journal_entries je WHERE je.status = 'posted'
		AND (SELECT COALESCE(SUM(debit),0) FROM journal_lines WHERE journal_entry_id = je.id)
		  <> (SELECT COALESCE(SUM(credit),0) FROM journal_lines WHERE journal_entry_id = je.id)`).Scan(&unbalanced); err != nil {
		t.Fatalf("cannot check entry balance: %v", err)
	}
	if unbalanced != 0 {
		t.Fatalf("found %d unbalanced journal entries", unbalanced)
	}

	// ۲) ارزش انبار (موتور بهای تمام‌شده) با مانده حساب ۱۳۰۱ برابر است و مقدار
	// موجودی انبار با مقدار موتور بهای تمام‌شده هم‌خوان است.
	rows, err := db.Query(`SELECT id, cost_method FROM products`)
	if err != nil {
		t.Fatalf("cannot list products: %v", err)
	}
	type prod struct{ id, method string }
	var products []prod
	for rows.Next() {
		var p prod
		if err := rows.Scan(&p.id, &p.method); err != nil {
			rows.Close()
			t.Fatalf("cannot scan product: %v", err)
		}
		products = append(products, p)
	}
	rows.Close()

	var totalValue int64
	for _, p := range products {
		costQty, costValue, err := costing.New(db).StockValue(ctx, p.id)
		if err != nil {
			t.Fatalf("cannot read stock value for %s: %v", p.id, err)
		}
		invQty, err := inventory.New().Balance(ctx, db, p.id, testsupport.LocationID)
		if err != nil {
			t.Fatalf("cannot read inventory balance for %s: %v", p.id, err)
		}
		if costQty != invQty {
			t.Fatalf("product %s: costing qty %d != inventory qty %d", p.id, costQty, invQty)
		}
		totalValue += costValue
	}
	if ledger := ledgerBalance(t, db, "1301"); ledger != totalValue {
		t.Fatalf("inventory ledger 1301 (%d) != costing stock value (%d)", ledger, totalValue)
	}

	// ۳) جمع مانده مطالبات و بدهی‌ها با حساب‌های دفتر کل برابر است.
	var recvSum, paySum int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(balance),0) FROM receivables WHERE status IN ('open','partial')`).Scan(&recvSum); err != nil {
		t.Fatalf("cannot sum receivables: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(balance),0) FROM payables WHERE status IN ('open','partial')`).Scan(&paySum); err != nil {
		t.Fatalf("cannot sum payables: %v", err)
	}
	if ledger := ledgerBalance(t, db, "1201"); ledger != recvSum {
		t.Fatalf("receivables ledger 1201 (%d) != open receivables (%d)", ledger, recvSum)
	}
	if ledger := -ledgerBalance(t, db, "2101"); ledger != paySum {
		t.Fatalf("payables ledger 2101 (%d) != open payables (%d)", ledger, paySum)
	}

	// ۳.۵) زیردفتر چک‌ها با حساب‌های اسناد دریافتنی/پرداختنی هم‌خوان است.
	var inHandReceived, inHandPaid int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM cheques WHERE direction = 'received' AND status = 'in_hand'`).Scan(&inHandReceived); err != nil {
		t.Fatalf("cannot sum received cheques: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM cheques WHERE direction = 'paid' AND status = 'in_hand'`).Scan(&inHandPaid); err != nil {
		t.Fatalf("cannot sum paid cheques: %v", err)
	}
	if ledger := ledgerBalance(t, db, "1202"); ledger != inHandReceived {
		t.Fatalf("cheque receivable ledger 1202 (%d) != in-hand received cheques (%d)", ledger, inHandReceived)
	}
	if ledger := -ledgerBalance(t, db, "2102"); ledger != inHandPaid {
		t.Fatalf("cheque payable ledger 2102 (%d) != in-hand paid cheques (%d)", ledger, inHandPaid)
	}

	// ۳.۶) ترازنامه متوازن است و سود دوره با جمع حساب‌های سود و زیانی دفتر برابر است.
	bs, err := reporting.New(db).BalanceSheet(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot compute balance sheet: %v", err)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet unbalanced: assets=%d liabilities=%d equity=%d currentProfit=%d",
			bs.TotalAssets, bs.TotalLiabilities, bs.TotalEquity, bs.CurrentProfit)
	}
	var pnlLedger int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(jl.credit - jl.debit),0)
		FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		JOIN accounts a ON a.code = jl.account_code
		WHERE je.status = 'posted' AND a.account_type IN ('revenue','contra_revenue','cost','expense')`).Scan(&pnlLedger); err != nil {
		t.Fatalf("cannot sum P&L ledger: %v", err)
	}
	if pnlLedger != bs.CurrentProfit {
		t.Fatalf("P&L ledger net (%d) != balance-sheet current profit (%d)", pnlLedger, bs.CurrentProfit)
	}

	// ۴) ماندهٔ نمایشی هر حساب صندوق/بانک با مانده همان کد در دفتر کل برابر است.
	cashRows, err := db.Query(`SELECT account_code, COALESCE(SUM(current_balance),0) FROM cash_accounts GROUP BY account_code`)
	if err != nil {
		t.Fatalf("cannot group cash accounts: %v", err)
	}
	type codeBal struct {
		code string
		bal  int64
	}
	var cashTotals []codeBal
	for cashRows.Next() {
		var c codeBal
		if err := cashRows.Scan(&c.code, &c.bal); err != nil {
			cashRows.Close()
			t.Fatalf("cannot scan cash totals: %v", err)
		}
		cashTotals = append(cashTotals, c)
	}
	cashRows.Close()
	for _, c := range cashTotals {
		if ledger := ledgerBalance(t, db, c.code); ledger != c.bal {
			t.Fatalf("cash account code %s projection (%d) != ledger (%d)", c.code, c.bal, ledger)
		}
	}

	// ۴.۵) جمع تراکنش‌های ثبت‌شدهٔ صندوق برای هر کد حساب با دفتر کل برابر است.
	txRows, err := db.Query(`SELECT ca.account_code,
		COALESCE(SUM(CASE
			WHEN t.transaction_type IN ('receipt', 'transfer_in', 'pos_settlement') THEN t.amount
			WHEN t.transaction_type = 'adjustment' AND e.event_type = 'cash.adjustment_increase' THEN t.amount
			ELSE -t.amount END), 0)
		FROM cash_accounts ca
		LEFT JOIN cash_transactions t ON t.cash_account_id = ca.id AND t.status = 'posted'
		LEFT JOIN business_events e ON e.id = t.business_event_id
		GROUP BY ca.account_code`)
	if err != nil {
		t.Fatalf("cannot aggregate cash transactions: %v", err)
	}
	var cashTxTotals []codeBal
	for txRows.Next() {
		var c codeBal
		if err := txRows.Scan(&c.code, &c.bal); err != nil {
			txRows.Close()
			t.Fatalf("cannot scan cash transaction totals: %v", err)
		}
		cashTxTotals = append(cashTxTotals, c)
	}
	txRows.Close()
	for _, c := range cashTxTotals {
		if ledger := ledgerBalance(t, db, c.code); ledger != c.bal {
			t.Fatalf("cash transactions for code %s (%d) != ledger (%d)", c.code, c.bal, ledger)
		}
	}

	// ۴.۶) ماندهٔ هر طرف حساب: مطالبات/بدهی‌ها از زیردفتر و بستانکاری/پیش‌پرداخت
	// از دفتر کل با بُعد contact، و خالص برابر ترکیب آن‌هاست.
	contactRows, err := db.Query(`SELECT id FROM contacts`)
	if err != nil {
		t.Fatalf("cannot list contacts: %v", err)
	}
	var contactIDs []string
	for contactRows.Next() {
		var id string
		if err := contactRows.Scan(&id); err != nil {
			contactRows.Close()
			t.Fatalf("cannot scan contact: %v", err)
		}
		contactIDs = append(contactIDs, id)
	}
	contactRows.Close()
	contactSvc := contacts.New(db)
	for _, id := range contactIDs {
		bal, err := contactSvc.GetBalance(ctx, id)
		if err != nil {
			t.Fatalf("cannot compute balance for contact %s: %v", id, err)
		}
		var subRecv, subPay int64
		if err := db.QueryRow(`SELECT COALESCE(SUM(balance),0) FROM receivables
			WHERE contact_id = ? AND status IN ('open','partial')`, id).Scan(&subRecv); err != nil {
			t.Fatalf("cannot sum receivables for %s: %v", id, err)
		}
		if err := db.QueryRow(`SELECT COALESCE(SUM(balance),0) FROM payables
			WHERE contact_id = ? AND status IN ('open','partial')`, id).Scan(&subPay); err != nil {
			t.Fatalf("cannot sum payables for %s: %v", id, err)
		}
		var ledgerCredit, ledgerPrepaid int64
		if err := db.QueryRow(`SELECT
			COALESCE(SUM(CASE WHEN jl.account_code = '2300' THEN jl.credit - jl.debit ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN jl.account_code = '1401' THEN jl.debit - jl.credit ELSE 0 END), 0)
			FROM journal_lines jl
			WHERE jl.dimension_type = 'contact' AND jl.dimension_ref_id = ?`, id).Scan(&ledgerCredit, &ledgerPrepaid); err != nil {
			t.Fatalf("cannot sum contact ledger balances for %s: %v", id, err)
		}
		if bal.Receivable != subRecv {
			t.Fatalf("contact %s receivable %d != subledger %d", id, bal.Receivable, subRecv)
		}
		if bal.Payable != subPay {
			t.Fatalf("contact %s payable %d != subledger %d", id, bal.Payable, subPay)
		}
		if bal.Credit != ledgerCredit {
			t.Fatalf("contact %s credit %d != ledger 2300 %d", id, bal.Credit, ledgerCredit)
		}
		if bal.Prepaid != ledgerPrepaid {
			t.Fatalf("contact %s prepaid %d != ledger 1401 %d", id, bal.Prepaid, ledgerPrepaid)
		}
		if want := bal.Receivable + bal.Credit - bal.Payable - bal.Prepaid; bal.Net != want {
			t.Fatalf("contact %s net %d != %d", id, bal.Net, want)
		}
	}
}

// AUDIT-006: a mixed sequence of real operations keeps every cross-module invariant.
func TestMixedOperationsKeepInvariants(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	maProduct := testsupport.CreateProduct(t, db, "SKU-MIX-MA", "کالای میانگین", costing.MethodMovingAverage)
	fifoProduct := testsupport.CreateProduct(t, db, "SKU-MIX-FIFO", "کالای FIFO", costing.MethodFIFO)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	// خرید نسیه هر دو کالا
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{
			{ProductID: maProduct, Quantity: 10, UnitPrice: 80000},
			{ProductID: fifoProduct, Quantity: 6, UnitPrice: 90000},
		},
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	// فروش نقدی + نسیه
	saleSvc := sales.New(db)
	cashSale, err := saleSvc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: maProduct, Quantity: 2, UnitPrice: 120000}},
		PaidTotal:     240000,
	})
	if err != nil {
		t.Fatalf("cash sale failed: %v", err)
	}
	creditSale, err := saleSvc.Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: fifoProduct, Quantity: 2, UnitPrice: 150000}},
		PaidTotal:     100000,
	})
	if err != nil {
		t.Fatalf("credit sale failed: %v", err)
	}
	// برگشت جزئی از فروش نقدی
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, cashSale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	if _, err := saleSvc.Return(ctx, sales.ReturnRequest{
		SaleID:        cashSale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("sale return failed: %v", err)
	}
	// دریافت بخشی از مطالبه مشتری
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 50000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("receipt failed: %v", err)
	}
	// انتقال به بانک و تسویه کارت‌خوان
	if _, err := cash.New(db).Transfer(ctx, cash.TransferRequest{
		FromAccountID: "cash-main", ToAccountID: "bank-main", Amount: 100000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("transfer failed: %v", err)
	}
	// هزینه
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 30000,
		FinancialDate: testsupport.FinancialDate, Description: "اجاره",
	}); err != nil {
		t.Fatalf("expense failed: %v", err)
	}
	// تعدیل انبار: اضافه‌شمارش کالای FIFO
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindIn, ProductID: fifoProduct, Quantity: 2, UnitCost: 95000,
		FinancialDate: testsupport.FinancialDate, Reason: "اضافه‌شمارش",
	}); err != nil {
		t.Fatalf("stock adjustment failed: %v", err)
	}
	// انبارگردانی و قطعی‌سازی
	takeSvc := stocktake.New(db)
	take, err := takeSvc.Create(ctx, testsupport.FinancialDate, "شمارش")
	if err != nil {
		t.Fatalf("stocktake create failed: %v", err)
	}
	if err := takeSvc.SetCount(ctx, take.Header.ID, maProduct, 7); err != nil {
		t.Fatalf("set count failed: %v", err)
	}
	if _, err := takeSvc.Post(ctx, take.Header.ID, ""); err != nil {
		t.Fatalf("stocktake post failed: %v", err)
	}
	// چک دریافتی و وصول آن
	due := time.Now().AddDate(0, 0, 5).Format("2006-01-02")
	chequeSvc := cheques.New(db)
	chq, err := chequeSvc.Create(ctx, cheques.CreateRequest{
		Direction: "received", ContactID: customerID, Amount: 70000,
		DueDate: due, FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cheque create failed: %v", err)
	}
	if _, err := chequeSvc.Collect(ctx, chq.ID, ""); err != nil {
		t.Fatalf("cheque collect failed: %v", err)
	}

	assertCoreInvariants(t, db)
	_ = creditSale
}

// AUDIT-007: closing the period zeroes every P&L account, moves the result to
// retained earnings (3002), and keeps the ledger balanced.
func TestClosingPeriodZeroesProfitAndLoss(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-AUD-CLOSE", "کالای بستن", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 120000}},
		PaidTotal:     360000,
	}); err != nil {
		t.Fatalf("sale failed: %v", err)
	}
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 20000,
		FinancialDate: testsupport.FinancialDate, Description: "اجاره",
	}); err != nil {
		t.Fatalf("expense failed: %v", err)
	}
	_ = customerID

	pnlBefore, err := reportingProfit(db, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("cannot compute pnl: %v", err)
	}
	if pnlBefore != 100000 {
		t.Fatalf("expected net profit 100000 before closing, got %d", pnlBefore)
	}

	res, err := closing.New(db).Close(ctx, testsupport.PeriodID, "بستن پایان دوره", "")
	if err != nil {
		t.Fatalf("period close failed: %v", err)
	}
	if res.NetProfit != 100000 {
		t.Fatalf("closing must report net profit 100000, got %d", res.NetProfit)
	}

	// همه حساب‌های سود و زیانی باید صفر شوند.
	for _, code := range []string{"4001", "4101", "4102", "5001", "5101"} {
		if bal := ledgerBalance(t, db, code); bal != 0 {
			t.Fatalf("P&L account %s must be zero after closing, got %d", code, bal)
		}
	}
	if re := -ledgerBalance(t, db, "3002"); re != 100000 {
		t.Fatalf("retained earnings 3002 must be 100000 credit after closing, got %d", re)
	}

	// تراز دفتر و توازن اسناد باید حفظ شود.
	var debit, credit int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(debit),0), COALESCE(SUM(credit),0)
		FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		WHERE je.status = 'posted'`).Scan(&debit, &credit); err != nil {
		t.Fatalf("cannot sum ledger: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance unbalanced after closing: debit=%d credit=%d", debit, credit)
	}

	// پس از بستن، ثبت سند جدید در همان دوره باید رد شود.
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 1000,
		FinancialDate: testsupport.FinancialDate,
	}); err == nil {
		t.Fatal("posting into a closed period must be rejected")
	}
}

func reportingProfit(db *sql.DB, date string) (int64, error) {
	pnl, err := reporting.New(db).ProfitAndLoss(context.Background(), date, date)
	if err != nil {
		return 0, err
	}
	return pnl.NetProfit, nil
}

// AUDIT-008: full reconciliation of ledger against every subledger in a scenario
// that exercises landed cost, credit sale with over-return credit, cheques with
// and without matching open items, bounce, expense and cash movement.
func TestLedgerSubledgerReconciliation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-REC-1", "کالای تطبیق", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده تطبیق")
	customerID := testsupport.CreateCustomer(t, db, "مشتری تطبیق")

	// خرید نسیه با هزینه جانبی
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		LandedCost:    50000,
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	// فروش نسیه ۵ قلم (مطالبه ۶۰۰٬۰۰۰)
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 120000}},
	})
	if err != nil {
		t.Fatalf("credit sale failed: %v", err)
	}
	// دریافت ۲۰۰٬۰۰۰ از مشتری (تخصیص به مطالبه)
	var receivableID, saleItemID string
	if err := db.QueryRow(`SELECT id FROM receivables WHERE source_document_id = ?`, sale.SaleID).Scan(&receivableID); err != nil {
		t.Fatalf("cannot find receivable: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? ORDER BY line_order LIMIT 1`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot find sale item: %v", err)
	}
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		IdempotencyKey: "rec-receive-1",
		CashAccountID:  "cash-main",
		ContactID:      customerID,
		Amount:         200000,
		FinancialDate:  testsupport.FinancialDate,
		Allocations:    []cash.Allocation{{ReceivableID: receivableID, Amount: 200000}},
	}); err != nil {
		t.Fatalf("receipt failed: %v", err)
	}
	// چک دریافتی ۱۰۰٬۰۰۰ از مشتری با مطالبه باز → تخصیص به ۱۲۰۱
	chqSvc := cheques.New(db)
	chq, err := chqSvc.Create(ctx, cheques.CreateRequest{
		IdempotencyKey: "rec-cheque-1", Direction: "received", ContactID: customerID,
		Amount: 100000, DueDate: "2026-07-10", ChequeNo: "700001", BankName: "ملت",
		FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("cheque create failed: %v", err)
	}
	if _, err := chqSvc.CollectOn(ctx, chq.ID, "2026-06-20", "rec-cheque-collect"); err != nil {
		t.Fatalf("cheque collect failed: %v", err)
	}
	// چک پرداختی ۵۰٬۰۰۰ به تأمین‌کننده با بدهی باز → تخصیص به ۲۱۰۱، سپس تسویه
	paidChq, err := chqSvc.Create(ctx, cheques.CreateRequest{
		IdempotencyKey: "rec-cheque-2", Direction: "paid", ContactID: supplierID,
		Amount: 50000, DueDate: "2026-07-15", ChequeNo: "700002", BankName: "ملت",
		FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("paid cheque create failed: %v", err)
	}
	if _, err := chqSvc.SettleOn(ctx, paidChq.ID, "2026-06-21", "rec-cheque-settle"); err != nil {
		t.Fatalf("cheque settle failed: %v", err)
	}
	// چک دریافتی دوم که بعداً برمی‌گردد (تخصیص به مطالبه و سپس بازگشایی مطالبه)
	bounced, err := chqSvc.Create(ctx, cheques.CreateRequest{
		IdempotencyKey: "rec-cheque-3", Direction: "received", ContactID: customerID,
		Amount: 30000, DueDate: "2026-07-20", ChequeNo: "700003", BankName: "ملت",
		FinancialDate: testsupport.FinancialDate,
	})
	if err != nil {
		t.Fatalf("bounced cheque create failed: %v", err)
	}
	if _, err := chqSvc.BounceOn(ctx, bounced.ID, "2026-06-22", "rec-cheque-bounce"); err != nil {
		t.Fatalf("cheque bounce failed: %v", err)
	}
	// برگشت ۱ قلم از فروش نسیه (مطالبه کاهش می‌یابد)
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		IdempotencyKey: "rec-return-1",
		SaleID:         sale.SaleID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("sale return failed: %v", err)
	}
	// هزینه نقدی
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		IdempotencyKey:     "rec-expense-1",
		ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 15000,
		FinancialDate: testsupport.FinancialDate, Description: "هزینه تطبیق",
	}); err != nil {
		t.Fatalf("expense failed: %v", err)
	}

	assertCoreInvariants(t, db)
}

// AUDIT-013: return tax stored on return items (sales and purchase) reconciles
// with the ledger tax account and with sales reports, including invoice-level
// discount and tax computed after discount allocation.
func TestReturnTaxReconcilesWithLedgerAndReports(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	for _, kv := range [][2]string{{"enabled", "1"}, {"rate_bp", "900"}} {
		if _, err := db.Exec(
			`INSERT INTO settings (id, category, key, value, created_at, updated_at)
			 VALUES (?, 'tax', ?, ?, 1, 1)
			 ON CONFLICT(category, key) DO UPDATE SET value = excluded.value`,
			"audit-tax-"+kv[0], kv[0], kv[1]); err != nil {
			t.Fatalf("cannot enable tax: %v", err)
		}
	}
	productID := testsupport.CreateProduct(t, db, "SKU-AUD-TAX", "کالای مالیاتی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده مالیاتی")
	customerID := testsupport.CreateCustomer(t, db, "مشتری مالیاتی")

	// خرید نسیه ۱۰ عدد ۸۰٬۰۰۰ + ۹٪ مالیات = ۸۷۲٬۰۰۰
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("purchase failed: %v", err)
	}
	var purchaseID, purchaseItemID string
	if err := db.QueryRow(`SELECT id FROM purchases ORDER BY created_at LIMIT 1`).Scan(&purchaseID); err != nil {
		t.Fatalf("cannot find purchase: %v", err)
	}
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchaseID).Scan(&purchaseItemID); err != nil {
		t.Fatalf("cannot find purchase item: %v", err)
	}
	// برگشت ۲ عدد به تأمین‌کننده
	if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		IdempotencyKey: "audit-pret-1",
		PurchaseID:     purchaseID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.ReturnItem{{PurchaseItemID: purchaseItemID, Quantity: 2}},
	}); err != nil {
		t.Fatalf("purchase return failed: %v", err)
	}
	var purchaseReturnTax int64
	if err := db.QueryRow(`SELECT return_tax FROM purchase_return_items`).Scan(&purchaseReturnTax); err != nil {
		t.Fatalf("cannot read purchase return tax: %v", err)
	}
	if purchaseReturnTax != 14400 {
		t.Fatalf("purchase return tax = %d, want 14400", purchaseReturnTax)
	}

	// فروش نقدی ۳ عدد ۱۰۰٬۰۰۰ با تخفیف کل ۱۰۰ و مالیات ۹٪ پس از تخفیف
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:           customerID,
		FinancialDate:        testsupport.FinancialDate,
		InvoiceDiscountTotal: 100,
		Items:                []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
		PaidTotal:            326891,
	})
	if err != nil {
		t.Fatalf("sale failed: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot find sale item: %v", err)
	}
	// برگشت ۱ عدد از فروش
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		IdempotencyKey: "audit-sret-1",
		SaleID:         sale.SaleID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("sale return failed: %v", err)
	}
	var saleReturnTax, saleReturnAmount int64
	if err := db.QueryRow(`SELECT return_tax, return_amount FROM sales_return_items`).Scan(&saleReturnTax, &saleReturnAmount); err != nil {
		t.Fatalf("cannot read sale return: %v", err)
	}
	// taxable = 300000 − 100 = 299900 → tax = 26991؛ برگشت یک‌سوم: floor(26991/3) = 8997
	if saleReturnTax != 8997 {
		t.Fatalf("sale return tax = %d, want 8997", saleReturnTax)
	}

	// حساب مالیات ۲۲۰۰: +۷۲۰۰۰ خرید −۱۴۴۰۰ برگشت خرید −۲۶۹۹۱ فروش +۸۹۹۷ برگشت فروش
	if got := ledgerBalance(t, db, "2200"); got != 39606 {
		t.Fatalf("tax account 2200 = %d, want 39606", got)
	}
	if got := ledgerBalance(t, db, "2101"); got != -(872000 - 174400) {
		t.Fatalf("payables 2101 = %d, want %d", got, -(872000 - 174400))
	}
	// ۸۰۰٬۰۰۰ خرید − ۱۶۰٬۰۰۰ برگشت خرید − ۲۴۰٬۰۰۰ بهای فروش + ۸۰٬۰۰۰ برگشت فروش
	if got := ledgerBalance(t, db, "1301"); got != 480000 {
		t.Fatalf("inventory 1301 = %d, want 480000", got)
	}
	if got := ledgerBalance(t, db, "4102"); got != 100 {
		t.Fatalf("sales discount 4102 = %d, want 100", got)
	}

	// گزارش کالا باید برگشت خالص بدون مالیات (return_amount − return_tax) را نشان دهد.
	byProduct, err := reporting.New(db).SalesByProduct(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("SalesByProduct failed: %v", err)
	}
	if len(byProduct) != 1 {
		t.Fatalf("expected 1 product row, got %d", len(byProduct))
	}
	row := byProduct[0]
	if row.Revenue != 299900 || row.Returns != saleReturnAmount-saleReturnTax {
		t.Fatalf("product report revenue/returns = %d/%d, want 299900/%d", row.Revenue, row.Returns, saleReturnAmount-saleReturnTax)
	}
	if row.NetRevenue != 299900-(saleReturnAmount-saleReturnTax) {
		t.Fatalf("net revenue = %d, want %d", row.NetRevenue, 299900-(saleReturnAmount-saleReturnTax))
	}
	pnl, err := reporting.New(db).ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("ProfitAndLoss failed: %v", err)
	}
	if pnl.NetRevenue != row.NetRevenue || pnl.GrossProfit != row.GrossProfit {
		t.Fatalf("P&L net/gross = %d/%d, product report = %d/%d",
			pnl.NetRevenue, pnl.GrossProfit, row.NetRevenue, row.GrossProfit)
	}
	assertCoreInvariants(t, db)
}
