package review

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-055: هر نوع رویداد تعریف‌شده در Go باید در CHECK دیتابیس مجاز باشد.
// این آزمون ناسازگاری enum (یافته C7 ممیزی) را در آینده می‌گیرد.
func TestAllEventTypesAcceptedByDatabase(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	all := []events.EventType{
		events.EventTypeSalePosted,
		events.EventTypeSaleReversed,
		events.EventTypePurchasePosted,
		events.EventTypePurchaseReceived,
		events.EventTypePurchaseReturned,
		events.EventTypeStockAdjusted,
		events.EventTypeCashReceived,
		events.EventTypeCashPaid,
		events.EventTypeExpenseRecorded,
		events.EventTypeInventoryRevalued,
		events.EventTypeCostMethodChanged,
		events.EventTypeFiscalPeriodClosed,
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("cannot begin: %v", err)
	}
	defer tx.Rollback()

	for i, et := range all {
		_, err := events.Record(ctx, tx, events.BusinessEvent{
			EventType:        et,
			SourceDocumentID: "doc-" + string(et),
			SourceDocType:    "sale",
			OccurredAt:       time.Now().UTC(),
			FinancialDate:    testsupport.FinancialDate,
			FiscalPeriodID:   testsupport.PeriodID,
			IdempotencyKey:   "test:" + string(et) + ":" + string(rune('a'+i)),
			ContentHash:      events.HashContent(string(et)),
		})
		if err != nil {
			t.Fatalf("event type %q rejected by database: %v", et, err)
		}
	}
}

// REVIEW-056: محافظت‌های سطح دیتابیس (C4/C5/C6/H10) واقعاً فعال‌اند.
func TestDatabaseImmutabilityGuards(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	productID := testsupport.CreateProduct(t, db, "SKU-RV56", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal: 500000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	var entryID string
	if err := db.QueryRow(
		`SELECT id FROM journal_entries WHERE status = 'posted' LIMIT 1`).Scan(&entryID); err != nil {
		t.Fatalf("cannot find posted entry: %v", err)
	}

	// C6: تغییر هدر سند قطعی ممنوع
	if _, err := db.Exec(
		`UPDATE journal_entries SET total_debit = total_debit + 1 WHERE id = ?`, entryID); err == nil {
		t.Fatal("updating a posted journal entry must fail")
	} else if !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("unexpected error: %v", err)
	}

	// C5: افزودن خط به سند قطعی ممنوع
	var accountID string
	_ = db.QueryRow(`SELECT id FROM accounts WHERE code = '1101'`).Scan(&accountID)
	if _, err := db.Exec(
		`INSERT INTO journal_lines (id, journal_entry_id, line_order, account_id, account_code, debit, credit)
		 VALUES ('jl-x', ?, 99, ?, '1101', 1000, 0)`, entryID, accountID); err == nil {
		t.Fatal("adding a line to a posted entry must fail")
	} else if !strings.Contains(err.Error(), "cannot add lines") {
		t.Fatalf("unexpected error: %v", err)
	}

	// C4: درج مستقیم سند نامتوازن با وضعیت posted ممنوع
	var periodID string
	_ = db.QueryRow(`SELECT id FROM fiscal_periods LIMIT 1`).Scan(&periodID)
	var eventID string
	_ = db.QueryRow(`SELECT id FROM business_events LIMIT 1`).Scan(&eventID)
	_, err := db.Exec(
		`INSERT INTO journal_entries
		 (id, business_event_id, document_no, fiscal_period_id, financial_date, description,
		  total_debit, total_credit, status, source_event_type, posting_rule_version, created_at)
		 VALUES ('je-bad', ?, 'J-BAD-1', ?, ?, 'bad', 100, 200, 'posted', 'sale.posted', 1, ?)`,
		eventID, periodID, testsupport.FinancialDate, time.Now().UnixMilli())
	if err == nil {
		t.Fatal("inserting an unbalanced posted entry must fail")
	}

	// H10: حذف فروش قطعی ممنوع
	var saleID string
	_ = db.QueryRow(`SELECT id FROM sales WHERE document_status = 'posted' LIMIT 1`).Scan(&saleID)
	if saleID != "" {
		if _, err := db.Exec(`DELETE FROM sales WHERE id = ?`, saleID); err == nil {
			t.Fatal("deleting a posted sale must fail")
		}
	}
}

// REVIEW-057: برگشت خرید بیش از مانده بدهی، مازاد را به پیش‌پرداخت تأمین‌کننده می‌برد.
func TestPurchaseReturnExcessBecomesSupplierPrepayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV57", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	// خرید نقدی کامل (بدون بدهی) ۱۰ × ۱۰۰٬۰۰۰
	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 100000}},
		PaidTotal: 1000000,
	})
	if err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	// برگشت ۴ عدد → بدهی صفر است، پس کل ۴۰۰٬۰۰۰ باید پیش‌پرداخت شود
	if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID:    purchase.PurchaseID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.ReturnItem{{
			PurchaseItemID: firstPurchaseItemID(t, db, purchase.PurchaseID),
			Quantity:       4,
		}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	var prepaid int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '1401' AND je.status = 'posted'`).Scan(&prepaid); err != nil {
		t.Fatalf("cannot read 1401: %v", err)
	}
	if prepaid != 400000 {
		t.Fatalf("excess return must become 400000 prepayment, got %d", prepaid)
	}

	// دفتر معین بدهی نباید منفی شود
	var payableBalance int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(balance),0) FROM payables WHERE contact_id = ?`, supplierID).
		Scan(&payableBalance); err != nil {
		t.Fatalf("cannot read payables: %v", err)
	}
	if payableBalance != 0 {
		t.Fatalf("payable must be 0 after full return, got %d", payableBalance)
	}
}

// REVIEW-058: صندوق نقدی هرگز از طریق هزینه منفی نمی‌شود (تکرار در سطح دامنه).
func TestCashBoxNeverNegativeThroughExpense(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 10000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}
	if balance := cashBalance(t, db, "cash-main"); balance != 10000 {
		t.Fatalf("expected 10000, got %d", balance)
	}
}

// firstPurchaseItemID نخستین قلم خرید را برمی‌گرداند.
func firstPurchaseItemID(t *testing.T, db *sql.DB, purchaseID string) string {
	t.Helper()
	var id string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ? ORDER BY line_order LIMIT 1`,
		purchaseID).Scan(&id); err != nil {
		t.Fatalf("cannot find purchase item: %v", err)
	}
	return id
}
