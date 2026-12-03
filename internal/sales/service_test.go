package sales_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/events"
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
	if _, err := svc.Post(context.Background(), req); err != nil {
		t.Fatalf("first post failed: %v", err)
	}
	_, err := svc.Post(context.Background(), req)
	if err == nil {
		t.Fatal("expected conflict on duplicate post")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict, got %v", err)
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
