package sales_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/cash"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/core/money"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// seedStock موجودی اولیه را با بهای مشخص از مسیر خرید وارد می‌کند.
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

func stockOf(t *testing.T, db *sql.DB, productID string) int64 {
	t.Helper()
	bal, err := inventory.New().Balance(context.Background(), db, productID, testsupport.LocationID)
	if err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	return bal
}

func balanceOf(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	bal, err := accounting.New(db).Balance(context.Background(), code, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read account %s: %v", code, err)
	}
	return bal
}

// SALE-001: فروش نقدی — خروج انبار، درآمد، بهای تمام‌شده، وضعیت پرداخت.
func TestSalePostCash(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S1", "شکر", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-1")

	svc := sales.New(db)
	res, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
		PaidTotal:     200000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	if res.Total != 200000 || res.Paid != 200000 || res.Due != 0 {
		t.Fatalf("unexpected totals: %+v", res)
	}
	if res.Cost != 160000 {
		t.Fatalf("expected COGS 160000, got %d", res.Cost)
	}
	if res.DocumentNo != "S-2026-000001" {
		t.Fatalf("expected document no S-2026-000001, got %s", res.DocumentNo)
	}
	if got := stockOf(t, db, productID); got != 8 {
		t.Fatalf("expected stock 8, got %d", got)
	}
	if got := balanceOf(t, db, "4001"); got != -200000 {
		t.Fatalf("expected revenue credit 200000, got %d", got)
	}
	if got := balanceOf(t, db, "5001"); got != 160000 {
		t.Fatalf("expected COGS debit 160000, got %d", got)
	}
	if got := balanceOf(t, db, "1101"); got != 200000 {
		t.Fatalf("expected cash 200000, got %d", got)
	}

	var paymentStatus, docStatus string
	if err := db.QueryRow(`SELECT payment_status, document_status FROM sales WHERE id = ?`, res.SaleID).
		Scan(&paymentStatus, &docStatus); err != nil {
		t.Fatalf("cannot read sale: %v", err)
	}
	if paymentStatus != "paid" || docStatus != "posted" {
		t.Fatalf("expected paid/posted, got %s/%s", paymentStatus, docStatus)
	}
}

// SALE-002: فروش نسیه — ایجاد مطالبه برای مشتری.
func TestSalePostCreditCreatesReceivable(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S2", "برنج", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری تست")
	seedStock(t, db, productID, 10, 80000, "P-2")

	res, err := sales.New(db).Post(context.Background(), sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("cannot post credit sale: %v", err)
	}
	if res.Due != 300000 {
		t.Fatalf("expected due 300000, got %d", res.Due)
	}

	var original, allocated, balance int64
	var status string
	if err := db.QueryRow(
		`SELECT original_amount, allocated_amount, balance, status FROM receivables WHERE source_document_id = ?`,
		res.SaleID).Scan(&original, &allocated, &balance, &status); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	if original != 300000 || allocated != 0 || balance != 300000 || status != "open" {
		t.Fatalf("unexpected receivable: %d/%d/%d/%s", original, allocated, balance, status)
	}
	if got := balanceOf(t, db, "1101"); got != 0 {
		t.Fatalf("credit sale must not touch cash, got %d", got)
	}
	if got := balanceOf(t, db, "1201"); got != 300000 {
		t.Fatalf("expected receivable debit 300000, got %d", got)
	}
}

// SALE-006: فروش با پرداخت جزئی — بخش نقدی به صندوق و باقی به دریافتنی.
func TestSalePartialPayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S8", "کره", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری تست")
	seedStock(t, db, productID, 10, 80000, "P-8")

	res, err := sales.New(db).Post(context.Background(), sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
		PaidTotal:     100000,
	})
	if err != nil {
		t.Fatalf("cannot post partial sale: %v", err)
	}
	if res.Due != 200000 {
		t.Fatalf("expected due 200000, got %d", res.Due)
	}
	if got := balanceOf(t, db, "1101"); got != 100000 {
		t.Fatalf("expected cash 100000, got %d", got)
	}
	// دریافتنی: ۳۰۰٬۰۰۰ بدهکار − ۱۰۰٬۰۰۰ بستانکار = ۲۰۰٬۰۰۰
	if got := balanceOf(t, db, "1201"); got != 200000 {
		t.Fatalf("expected net receivable 200000, got %d", got)
	}
	var paymentStatus string
	if err := db.QueryRow(`SELECT payment_status FROM sales WHERE id = ?`, res.SaleID).Scan(&paymentStatus); err != nil {
		t.Fatalf("cannot read sale: %v", err)
	}
	if paymentStatus != "partial" {
		t.Fatalf("expected partial payment status, got %s", paymentStatus)
	}
}

// فروش نسیه بدون مشتری باید رد شود.
func TestSaleCreditRequiresCustomer(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S3", "چای", costing.MethodMovingAverage)
	seedStock(t, db, productID, 5, 80000, "P-3")

	_, err := sales.New(db).Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
	})
	if err == nil {
		t.Fatal("expected validation error for credit sale without customer")
	}
	if !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("expected validation_failed, got %v", err)
	}
}

// SALE-003: برگشت جزئی — بازگشت موجودی، کاهش درآمد و بازیابی بهای تمام‌شده.
func TestSaleReturnPartial(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S4", "روغن", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-4")

	svc := sales.New(db)
	sale, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 100000}},
		PaidTotal:     500000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}

	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	ret, err := svc.Return(context.Background(), sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 2, QualityStatus: "sellable"}},
	})
	if err != nil {
		t.Fatalf("cannot return: %v", err)
	}
	if ret.ReturnTotal != 200000 {
		t.Fatalf("expected return total 200000, got %d", ret.ReturnTotal)
	}
	if ret.RecoveredCost != 160000 {
		t.Fatalf("expected recovered cost 160000, got %d", ret.RecoveredCost)
	}
	if got := stockOf(t, db, productID); got != 7 {
		t.Fatalf("expected stock 7 (10-5+2), got %d", got)
	}
	if got := balanceOf(t, db, "4101"); got != 200000 {
		t.Fatalf("expected sales return debit 200000, got %d", got)
	}
	if got := balanceOf(t, db, "5001"); got != 240000 {
		t.Fatalf("expected net COGS 240000 (400000-160000), got %d", got)
	}

	var returned int64
	if err := db.QueryRow(`SELECT returned_quantity FROM sale_items WHERE id = ?`, saleItemID).Scan(&returned); err != nil {
		t.Fatalf("cannot read returned quantity: %v", err)
	}
	if returned != 2 {
		t.Fatalf("expected returned_quantity 2, got %d", returned)
	}
}

// SALE-RET-TAX-001: tax allocation must use the quantity returned before this line.
func TestSaleReturnTaxUsesPreviousReturnedQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S-TAX", "کالای مشمول مالیات", costing.MethodMovingAverage)
	seedStock(t, db, productID, 5, 80000, "P-S-TAX")

	svc := sales.New(db)
	sale, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000, Tax: 10001}},
		PaidTotal:     310001,
	})
	if err != nil {
		t.Fatalf("cannot post taxed sale: %v", err)
	}

	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	before := balanceOf(t, db, "2200")
	if _, err := svc.Return(context.Background(), sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("cannot return one unit: %v", err)
	}
	after := balanceOf(t, db, "2200")
	delta := after - before
	if delta < 0 {
		delta = -delta
	}
	expected, err := money.MulDiv(10001, 1, 3)
	if err != nil {
		t.Fatalf("cannot calculate expected tax share: %v", err)
	}
	if delta != expected {
		t.Fatalf("first partial return must reverse tax share %d, got account movement %d (before=%d after=%d)", expected, delta, before, after)
	}
}

// SALE-004: برگشت بیش از مقدار فروش باید رد شود (REV-007).
func TestSaleReturnExceedsOriginalQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S5", "ماست", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-5")

	svc := sales.New(db)
	sale, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
		PaidTotal:     200000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	var saleItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	_, err = svc.Return(context.Background(), sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 3, QualityStatus: "sellable"}},
	})
	if err == nil {
		t.Fatal("expected return-exceeds error")
	}
	if !domainerrors.Is(err, domainerrors.CodeReturnExceedsOrig) {
		t.Fatalf("expected return_exceeds_original, got %v", err)
	}
	if got := stockOf(t, db, productID); got != 8 {
		t.Fatalf("stock must stay 8 after failed return, got %d", got)
	}
}

// SALE-005: ثبت دوباره همان عملیات نباید اثر مالی تکراری ایجاد کند.
func TestSalePostIsIdempotent(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S6", "کنسرو", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-6")

	svc := sales.New(db)
	req := sales.SaleRequest{
		FinancialDate:  testsupport.FinancialDate,
		Items:          []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		PaidTotal:      100000,
		IdempotencyKey: "sale.posted:external-1",
	}
	first, err := svc.Post(context.Background(), req)
	if err != nil {
		t.Fatalf("first post failed: %v", err)
	}
	// با کلید درخواست، ارسال مجدد همان پاسخ قبلی را بازپخش می‌کند (نه خطا).
	second, err := svc.Post(context.Background(), req)
	if err != nil {
		t.Fatalf("duplicate post must replay, got error: %v", err)
	}
	if first != second {
		t.Fatalf("replay must return original result: first=%+v second=%+v", first, second)
	}
	if got := stockOf(t, db, productID); got != 9 {
		t.Fatalf("stock must change only once (9), got %d", got)
	}
}

// ثبت فروش در دوره بسته باید رد شود.
func TestSalePostClosedPeriod(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-S7", "نان", costing.MethodMovingAverage)
	seedStock(t, db, productID, 5, 80000, "P-7")
	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed' WHERE id = ?`, testsupport.PeriodID); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}

	_, err := sales.New(db).Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		PaidTotal:     100000,
	})
	if err == nil {
		t.Fatal("expected period closed error")
	}
	if !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		t.Fatalf("expected period_closed, got %v", err)
	}
	if got := stockOf(t, db, productID); got != 5 {
		t.Fatalf("stock must stay 5 after rejected sale, got %d", got)
	}
}

// DRAFT-001: پیش‌نویس هیچ اثر انبار یا حسابداری ندارد
func TestDraftHasNoSideEffects(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-D1", "شکر", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-D1")

	svc := sales.New(db)
	saleID, docNo, err := svc.CreateDraft(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
		PaidTotal:     200000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if docNo == "" || saleID == "" {
		t.Fatal("draft must have id and document number")
	}

	var status string
	var eventID sql.NullString
	var revenue int64
	if err := db.QueryRow(`SELECT document_status, business_event_id, total FROM sales WHERE id = ?`, saleID).
		Scan(&status, &eventID, &revenue); err != nil {
		t.Fatalf("cannot read draft: %v", err)
	}
	if status != "draft" || eventID.Valid {
		t.Fatalf("expected draft without business event, got %s/%v", status, eventID)
	}
	if revenue != 200000 {
		t.Fatalf("expected draft total 200000, got %d", revenue)
	}
	if got := stockOf(t, db, productID); got != 10 {
		t.Fatalf("draft must not move stock, got %d", got)
	}
	if got := balanceOf(t, db, "4001"); got != 0 {
		t.Fatalf("draft must not post revenue, got %d", got)
	}
	var entries int
	if err := db.QueryRow(`SELECT COUNT(*) FROM journal_entries`).Scan(&entries); err != nil {
		t.Fatalf("cannot count entries: %v", err)
	}
	if entries != 0 {
		t.Fatalf("draft must not create journal entries, got %d", entries)
	}
}

// DRAFT-002: قطعی‌سازی پیش‌نویس تمام اثرات را اعمال می‌کند
func TestPostDraftAppliesEffects(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-D2", "برنج", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-D2")

	svc := sales.New(db)
	saleID, _, err := svc.CreateDraft(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
		PaidTotal:     300000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}

	res, err := svc.PostDraft(context.Background(), saleID, "")
	if err != nil {
		t.Fatalf("cannot post draft: %v", err)
	}
	if res.Total != 300000 || res.Cost != 240000 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := stockOf(t, db, productID); got != 7 {
		t.Fatalf("expected stock 7, got %d", got)
	}
	if got := balanceOf(t, db, "4001"); got != -300000 {
		t.Fatalf("expected revenue credit 300000, got %d", got)
	}

	var status string
	if err := db.QueryRow(`SELECT document_status FROM sales WHERE id = ?`, saleID).Scan(&status); err != nil {
		t.Fatalf("cannot read sale: %v", err)
	}
	if status != "posted" {
		t.Fatalf("expected posted, got %s", status)
	}
}

// DRAFT-003: قطعی‌سازی دوباره پیش‌نویس باید رد شود
func TestPostDraftTwiceRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-D3", "چای", costing.MethodMovingAverage)
	seedStock(t, db, productID, 5, 80000, "P-D3")

	svc := sales.New(db)
	saleID, _, err := svc.CreateDraft(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		PaidTotal:     100000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if _, err := svc.PostDraft(context.Background(), saleID, ""); err != nil {
		t.Fatalf("cannot post draft: %v", err)
	}
	if _, err := svc.PostDraft(context.Background(), saleID, ""); err == nil {
		t.Fatal("expected conflict on second post")
	}
	if got := stockOf(t, db, productID); got != 4 {
		t.Fatalf("stock must change once (4), got %d", got)
	}
}

// DRAFT-004: حذف پیش‌نویس مجاز و حذف سند قطعی ممنوع است
func TestDeleteDraftOnly(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-D4", "روغن", costing.MethodMovingAverage)
	seedStock(t, db, productID, 5, 80000, "P-D4")

	svc := sales.New(db)
	draftID, _, err := svc.CreateDraft(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		PaidTotal:     100000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if err := svc.DeleteDraft(context.Background(), draftID); err != nil {
		t.Fatalf("cannot delete draft: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales WHERE id = ?`, draftID).Scan(&count); err != nil {
		t.Fatalf("cannot count: %v", err)
	}
	if count != 0 {
		t.Fatal("draft must be deleted")
	}

	posted, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		PaidTotal:     100000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	if err := svc.DeleteDraft(context.Background(), posted.SaleID); err == nil {
		t.Fatal("posted sale must not be deletable")
	}
}

// DRAFT-005: افزودن/حذف قلم پیش‌نویس، مبالغ را بازمحاسبه می‌کند
func TestDraftEditRecalculatesTotals(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-D5", "کالا", costing.MethodMovingAverage)
	otherID := testsupport.CreateProduct(t, db, "SKU-D5B", "کالای دوم", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-D5")
	seedStock(t, db, otherID, 10, 50000, "P-D5B")

	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	svc := sales.New(db)
	saleID, _, err := svc.CreateDraft(context.Background(), sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}

	if err := svc.AddItem(context.Background(), saleID, sales.Item{
		ProductID: otherID, Quantity: 3, UnitPrice: 60000,
	}); err != nil {
		t.Fatalf("cannot add item: %v", err)
	}
	var total, due int64
	if err := db.QueryRow(`SELECT total, due_total FROM sales WHERE id = ?`, saleID).Scan(&total, &due); err != nil {
		t.Fatalf("cannot read draft: %v", err)
	}
	if total != 380000 || due != 380000 {
		t.Fatalf("expected total/due 380000, got %d/%d", total, due)
	}

	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? ORDER BY line_order LIMIT 1`, saleID).
		Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}
	if err := svc.RemoveItem(context.Background(), saleID, itemID); err != nil {
		t.Fatalf("cannot remove item: %v", err)
	}
	if err := db.QueryRow(`SELECT total, due_total FROM sales WHERE id = ?`, saleID).Scan(&total, &due); err != nil {
		t.Fatalf("cannot read draft: %v", err)
	}
	if total != 180000 || due != 180000 {
		t.Fatalf("expected total/due 180000, got %d/%d", total, due)
	}
	if got := stockOf(t, db, productID); got != 10 {
		t.Fatalf("draft editing must not move stock, got %d", got)
	}
}

// DRAFT-006: ویرایش سند قطعی ممنوع است
func TestDraftEditRejectedAfterPosting(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-D6", "کالا", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-D6")

	svc := sales.New(db)
	sale, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		PaidTotal:     100000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	if err := svc.AddItem(context.Background(), sale.SaleID, sales.Item{
		ProductID: productID, Quantity: 1, UnitPrice: 100000,
	}); err == nil {
		t.Fatal("expected edit rejection for posted sale")
	}
}

// SALE-RET-006: duplicate item IDs in one return request must be aggregated
// against the same original quantity and rejected atomically when excessive.
func TestSaleReturnDuplicateItemIDCannotExceedOriginalQuantity(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-SRET-DUP", "کالای برگشتی", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-SRET-DUP")
	svc := sales.New(db)
	sale, err := svc.Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 10, UnitPrice: 100000}},
		PaidTotal:     1000000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot load sale item: %v", err)
	}
	_, err = svc.Return(context.Background(), sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{
			{SaleItemID: itemID, Quantity: 6, QualityStatus: "sellable"},
			{SaleItemID: itemID, Quantity: 6, QualityStatus: "sellable"},
		},
	})
	if err == nil {
		t.Fatal("expected duplicate item quantity to be rejected")
	}
	if !domainerrors.Is(err, domainerrors.CodeReturnExceedsOrig) {
		t.Fatalf("expected return_exceeds_original, got %v", err)
	}
	var returned int64
	if err := db.QueryRow(`SELECT returned_quantity FROM sale_items WHERE id = ?`, itemID).Scan(&returned); err != nil {
		t.Fatalf("cannot read returned quantity: %v", err)
	}
	if returned != 0 {
		t.Fatalf("failed return must rollback all lines; expected 0, got %d", returned)
	}
	if got := stockOf(t, db, productID); got != 0 {
		t.Fatalf("failed return must not restore stock; expected 0, got %d", got)
	}
	var returns int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales_returns WHERE original_sale_id = ?`, sale.SaleID).Scan(&returns); err != nil {
		t.Fatalf("cannot count returns: %v", err)
	}
	if returns != 0 {
		t.Fatalf("failed return must not persist a return document, got %d", returns)
	}
}

// SALE-CASH-001: a posted cash sale must rollback if its cash subledger account
// is inactive or missing; a GL-only cash posting is not acceptable.
func TestCashSaleRollsBackWhenCashSubledgerAccountIsInactive(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-CASH-INACTIVE", "کالای نقدی", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 80000, "P-CASH-INACTIVE")
	if err := cash.New(db).DeactivateAccount(context.Background(), "cash-main"); err != nil {
		t.Fatalf("cannot deactivate cash account: %v", err)
	}

	_, err := sales.New(db).Post(context.Background(), sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		PaidTotal:     100000,
	})
	if err == nil {
		t.Fatal("expected cash sale to fail without an active cash subledger account")
	}
	var salesCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales WHERE document_status = 'posted'`).Scan(&salesCount); err != nil {
		t.Fatalf("cannot count posted sales: %v", err)
	}
	if salesCount != 0 {
		t.Fatalf("cash sale must rollback completely; found %d posted sales", salesCount)
	}
	if got := stockOf(t, db, productID); got != 10 {
		t.Fatalf("cash sale rollback must preserve stock 10, got %d", got)
	}
}
