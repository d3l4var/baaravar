package review

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/contacts"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/jalali"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-070: قیمت جدید در همان میلی‌ثانیه قیمت قبلی پذیرفته می‌شود (بازه‌ها
// هم‌پوشانی نمی‌کنند)، ولی زمان گذشته همچنان رد می‌شود.
func TestSetPriceSameMillisecondAndPast(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV70", "کالا", "moving_average")

	var unitRowID string
	if err := db.QueryRow(
		`SELECT id FROM product_units WHERE product_id = ? AND is_base = 1`, productID).
		Scan(&unitRowID); err != nil {
		t.Fatalf("cannot read base unit: %v", err)
	}
	base := time.Now().Add(-time.Hour)
	if err := products.New(db).SetPrice(ctx, productID, unitRowID, "sale", 10000, base); err != nil {
		t.Fatalf("cannot set initial price: %v", err)
	}
	fromMs := base.UnixMilli()

	// همان میلی‌ثانیه: باید پذیرفته و یک میلی‌ثانیه جلو برود
	if err := products.New(db).SetPrice(ctx, productID, unitRowID, "sale", 20000,
		time.UnixMilli(fromMs)); err != nil {
		t.Fatalf("same-millisecond price must be accepted: %v", err)
	}
	var newFrom int64
	if err := db.QueryRow(
		`SELECT valid_from FROM product_prices WHERE product_id = ? ORDER BY valid_from DESC LIMIT 1`,
		productID).Scan(&newFrom); err != nil {
		t.Fatalf("cannot read new price: %v", err)
	}
	if newFrom != fromMs+1 {
		t.Fatalf("new price must start at prev+1 (%d), got %d", fromMs+1, newFrom)
	}

	// زمان گذشته: باید رد شود
	if err := products.New(db).SetPrice(ctx, productID, unitRowID, "sale", 30000,
		time.UnixMilli(fromMs)); err == nil {
		t.Fatal("past effective time must be rejected")
	}
}

// REVIEW-071: برگشت جزئی فروش، رویداد فروش را معکوس نمی‌کند؛ برگشت کامل
// رویداد را reversed می‌کند و reversed_by_event_id را پر می‌کند (ADR-008).
func TestPartialReturnDoesNotReverseFullReturnDoes(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV71", "کالا", "moving_average")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     testsupport.CreateCustomer(t, db, "مشتری صندوق ۷۱"),
		Amount:        500000,
		FinancialDate: testsupport.FinancialDate, Description: "تأمین صندوق",
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۷۱"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 4, UnitPrice: 20000}},
		PaidTotal:     80000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	var originalEvent string
	if err := db.QueryRow(`SELECT business_event_id FROM sales WHERE id = ?`, sale.SaleID).
		Scan(&originalEvent); err != nil {
		t.Fatalf("cannot read sale event: %v", err)
	}

	// شناسه قلم فروش برای برگشت
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).
		Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	// برگشت جزئی: ۱ از ۴
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot partial return: %v", err)
	}
	var status string
	var reversedBy *string
	if err := db.QueryRow(`SELECT status, reversed_by_event_id FROM business_events WHERE id = ?`, originalEvent).
		Scan(&status, &reversedBy); err != nil {
		t.Fatalf("cannot read event: %v", err)
	}
	if status != "posted" || reversedBy != nil {
		t.Fatalf("partial return must keep event posted, got status=%q reversedBy=%v", status, reversedBy)
	}

	// برگشت کامل باقی‌مانده: ۳ از ۴
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 3, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot full return: %v", err)
	}
	if err := db.QueryRow(`SELECT status, reversed_by_event_id FROM business_events WHERE id = ?`, originalEvent).
		Scan(&status, &reversedBy); err != nil {
		t.Fatalf("cannot re-read event: %v", err)
	}
	if status != "reversed" || reversedBy == nil || *reversedBy == "" {
		t.Fatalf("full return must mark event reversed with reversed_by_event_id, got status=%q reversedBy=%v", status, reversedBy)
	}
}

// REVIEW-072: بستانکاری مشتری از برگشت نسیه در مانده طرف حساب دیده می‌شود.
func TestContactBalanceIncludesCustomerCredit(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV72", "کالا", "moving_average")
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۷۲")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۷۲"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	// فروش نسیه کامل: ۲ × ۲۰٬۰۰۰ = ۴۰٬۰۰۰ بدهی مشتری
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
	})
	if err != nil {
		t.Fatalf("cannot sell on credit: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? LIMIT 1`, sale.SaleID).
		Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	// مشتری بخشی از بدهی را تسویه می‌کند (۳۰٬۰۰۰ باقی می‌ماند) تا برگشت،
	// بستانکاری مشتری بسازد: ۳۰٬۰۰۰ به مطالبه اعمال و ۱۰٬۰۰۰ بستانکاری می‌شود.
	var recvID string
	var recvBalance int64
	if err := db.QueryRow(
		`SELECT id, balance FROM receivables WHERE source_document_id = ?`, sale.SaleID).
		Scan(&recvID, &recvBalance); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 10000,
		FinancialDate: testsupport.FinancialDate, Description: "پرداخت جزئی بدهی",
		Allocations: []cash.Allocation{{ReceivableID: recvID, Amount: 10000}},
	}); err != nil {
		t.Fatalf("cannot partially settle receivable: %v", err)
	}
	// برگشت کامل: ۳۰٬۰۰۰ تسویهٔ مطالبه + ۱۰٬۰۰۰ بستانکاری مشتری
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	bal, err := contacts.New(db).GetBalance(ctx, customerID)
	if err != nil {
		t.Fatalf("cannot read balance: %v", err)
	}
	if bal.Receivable != 0 {
		t.Fatalf("receivable must be settled, got %d", bal.Receivable)
	}
	if bal.Credit != 10000 {
		t.Fatalf("customer credit must be 10000, got %d", bal.Credit)
	}
	if bal.Net != 10000 {
		t.Fatalf("net must be +10000 (shop owes customer), got %d", bal.Net)
	}
}

// REVIEW-073: انتقال بین صندوق‌ها نوع رویداد درست (cash.transfer) ثبت می‌کند
// و با source_event_type سند حسابداری هم‌خوان است.
func TestCashTransferEventTypeConsistent(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     testsupport.CreateCustomer(t, db, "مشتری صندوق ۷۳"),
		Amount:        100000,
		FinancialDate: testsupport.FinancialDate, Description: "تأمین صندوق",
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	if _, err := cash.New(db).Transfer(ctx, cash.TransferRequest{
		FromAccountID: "cash-main", ToAccountID: "bank-main", Amount: 30000,
		FinancialDate: testsupport.FinancialDate, Description: "واریز به بانک",
	}); err != nil {
		t.Fatalf("cannot transfer: %v", err)
	}

	var mismatches int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM journal_entries je
		   JOIN business_events be ON be.id = je.business_event_id
		  WHERE be.event_type = 'cash.transfer'
		    AND je.source_event_type <> 'cash.transfer'`).Scan(&mismatches); err != nil {
		t.Fatalf("cannot check consistency: %v", err)
	}
	if mismatches != 0 {
		t.Fatalf("cash.transfer events must match journal source_event_type, %d mismatches", mismatches)
	}
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM business_events WHERE event_type = 'cash.transfer'`).Scan(&n); err != nil {
		t.Fatalf("cannot count events: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 cash.transfer event, got %d", n)
	}
	if !events.EventTypeCashTransfer.IsValid() {
		t.Fatal("cash.transfer must be a valid event type")
	}
}

// REVIEW-074: شماره‌گذاری هزینه از document_sequences اتمیک استفاده می‌کند.
func TestExpenseNumberingUsesAtomicSequence(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     testsupport.CreateCustomer(t, db, "مشتری صندوق ۷۴"),
		Amount:        500000,
		FinancialDate: testsupport.FinancialDate, Description: "تأمین صندوق",
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	svc := expenses.New(db)
	var numbers []string
	for i := 0; i < 3; i++ {
		res, err := svc.Create(ctx, expenses.Request{
			ExpenseAccountCode: "5105", CashAccountID: "cash-main", Amount: 1000,
			FinancialDate: testsupport.FinancialDate, Description: "لوازم مصرفی",
		})
		if err != nil {
			t.Fatalf("cannot post expense %d: %v", i, err)
		}
		numbers = append(numbers, res.DocumentNo)
	}
	seen := map[string]bool{}
	for _, n := range numbers {
		if seen[n] {
			t.Fatalf("duplicate expense document number %q", n)
		}
		seen[n] = true
	}
	var seqType string
	if err := db.QueryRow(
		`SELECT document_type FROM document_sequences WHERE document_type = 'expense'`).Scan(&seqType); err != nil {
		t.Fatalf("expense sequence must exist in document_sequences: %v", err)
	}
}

// REVIEW-075: تاریخ میلادی نامعتبر (۳۱ فوریه) رد می‌شود.
func TestJalaliRejectsInvalidGregorianDate(t *testing.T) {
	if _, _, _, err := jalali.FromGregorian("2026-02-31"); err == nil {
		t.Fatal("31 February must be rejected")
	}
	if _, _, _, err := jalali.FromGregorian("2026-02-28"); err != nil {
		t.Fatalf("28 February must be accepted: %v", err)
	}
	if _, _, _, err := jalali.FromGregorian("2024-02-29"); err != nil {
		t.Fatalf("29 February 2024 (leap) must be accepted: %v", err)
	}
	if _, _, _, err := jalali.FromGregorian("2025-02-29"); err == nil {
		t.Fatal("29 February 2025 (non-leap) must be rejected")
	}
}

// REVIEW-076: عملیات مالی اصلی ردپای ممیزی در audit_logs می‌گذارند.
func TestAuditLogCoversCoreOperations(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV76", "کالا", "moving_average")
	customerID := testsupport.CreateCustomer(t, db, "مشتری ۷۶")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۷۶")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 1000000,
		FinancialDate: testsupport.FinancialDate, Description: "تأمین صندوق",
	}); err != nil {
		t.Fatalf("cannot fund cash: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
		PaidTotal:     40000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	if _, err := expenses.New(db).Create(ctx, expenses.Request{
		ExpenseAccountCode: "5105", CashAccountID: "cash-main", Amount: 5000,
		FinancialDate: testsupport.FinancialDate, Description: "لوازم",
	}); err != nil {
		t.Fatalf("cannot post expense: %v", err)
	}
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindIn, ProductID: productID, Quantity: 1,
		UnitCost: 10000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot adjust stock: %v", err)
	}

	// ایجاد کالا و طرف حساب از مسیر سرویس (نه helper تست) تا ردپا ثبت شود
	if _, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-RV76-B", Name: "کالای ممیزی", CostMethod: "moving_average",
	}); err != nil {
		t.Fatalf("cannot create product via service: %v", err)
	}
	if _, err := contacts.New(db).Create(ctx, contacts.CreateRequest{
		Name: "طرف حساب ممیزی", Type: "individual", Roles: []string{"customer"},
	}); err != nil {
		t.Fatalf("cannot create contact via service: %v", err)
	}

	want := []string{"cash_transaction", "purchase", "sale", "expense", "stock_document", "product", "contact"}
	for _, et := range want {
		var n int
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM audit_logs WHERE entity_type = ?`, et).Scan(&n); err != nil {
			t.Fatalf("cannot count audit rows for %s: %v", et, err)
		}
		if n == 0 {
			t.Fatalf("audit_logs must have a row for entity_type=%s", et)
		}
	}
}
