// Package review — آزمون‌های بازبینی یکپارچگی مالی (دور دوم)
package review_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-005: خرید با تخفیف سطر — مانده حساب موجودی باید دقیقاً با ارزش انبار
// برابر باشد (گردکردن بهای واحد نباید ارزش را کم کند).
func TestPurchaseLineDiscountKeepsValueConsistent(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV5", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	// ۳ عدد × ۱۰۰٬۰۰۰ با تخفیف سطر ۱۰٬۰۰۰ → مبلغ فاکتور ۲۹۰٬۰۰۰
	res, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000, LineDiscount: 10000}},
	})
	if err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if res.Total != 290000 {
		t.Fatalf("expected invoice total 290000, got %d", res.Total)
	}

	_, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if value != 290000 {
		t.Fatalf("expected stock value 290000, got %d", value)
	}
	if got := balanceOf(t, db, "1301"); got != value {
		t.Fatalf("inventory account (%d) must equal stock value (%d)", got, value)
	}
	assertLedgerIntact(t, db)
}

// REVIEW-005b: همان کنترل برای FIFO — ارزش لایه باید برابر مبلغ فاکتور باشد.
func TestPurchaseLineDiscountFIFO(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV5F", "کالا", costing.MethodFIFO)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000, LineDiscount: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	_, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if value != 290000 {
		t.Fatalf("expected FIFO layer value 290000, got %d", value)
	}
	if got := balanceOf(t, db, "1301"); got != value {
		t.Fatalf("inventory account (%d) must equal stock value (%d)", got, value)
	}
}

// REVIEW-006: پیش‌نویس در دوره‌ای که بعداً بسته می‌شود نباید قطعی شود،
// و نباید اثر جزئی باقی بگذارد.
func TestDraftPostingAfterPeriodCloseFailsCleanly(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV6", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	pur := purchasing.New(db)
	if _, err := pur.Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot seed stock: %v", err)
	}

	saleID, _, err := sales.New(db).CreateDraft(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
		PaidTotal:     200000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}

	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed' WHERE id = ?`, testsupport.PeriodID); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}

	_, err = sales.New(db).PostDraft(ctx, saleID)
	if err == nil {
		t.Fatal("expected period_closed error")
	}
	if !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		t.Fatalf("expected period_closed, got %v", err)
	}

	// پیش‌نویس باید دست‌نخورده و بدون اثر باقی بماند
	var status string
	if err := db.QueryRow(`SELECT document_status FROM sales WHERE id = ?`, saleID).Scan(&status); err != nil {
		t.Fatalf("cannot read draft: %v", err)
	}
	if status != "draft" {
		t.Fatalf("draft must stay draft, got %s", status)
	}
	var movements int
	if err := db.QueryRow(`SELECT COUNT(*) FROM stock_movements`).Scan(&movements); err != nil {
		t.Fatalf("cannot count movements: %v", err)
	}
	if movements != 1 { // فقط ورود خرید اولیه
		t.Fatalf("expected only the seed movement, got %d", movements)
	}
}

// REVIEW-007: ثبت تکراری خرید با کلید ایدمپوتنسی یکسان نباید سند یتیم بسازد.
func TestDuplicatePurchaseLeavesNoOrphanDraft(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV7", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)

	req := purchasing.PurchaseRequest{
		SupplierID:     supplierID,
		FinancialDate:  testsupport.FinancialDate,
		Items:          []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 50000}},
		IdempotencyKey: "purchase.posted:external-9",
	}
	first, err := svc.Post(ctx, req)
	if err != nil {
		t.Fatalf("first post failed: %v", err)
	}
	// یافتهٔ ۰۴/۲۳: تکرار همان کلید idempotency سند قبلی را برمی‌گرداند و سند
	// تازه یا پیش‌نویس یتیمی نمی‌سازد.
	replay, err := svc.Post(ctx, req)
	if err != nil {
		t.Fatalf("duplicate purchase must replay the prior result, got %v", err)
	}
	if replay.PurchaseID != first.PurchaseID {
		t.Fatalf("replay returned purchase %s, want %s", replay.PurchaseID, first.PurchaseID)
	}

	var purchases, drafts int
	if err := db.QueryRow(`SELECT COUNT(*) FROM purchases`).Scan(&purchases); err != nil {
		t.Fatalf("cannot count purchases: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM purchases WHERE invoice_status = 'draft'`).Scan(&drafts); err != nil {
		t.Fatalf("cannot count drafts: %v", err)
	}
	if purchases != 1 || drafts != 0 {
		t.Fatalf("expected exactly 1 posted purchase and no drafts, got %d/%d", purchases, drafts)
	}
	assertLedgerIntact(t, db)
}

// REVIEW-008: پیش‌نویس با مشتری ناموجود باید در زمان ایجاد رد شود (FK).
func TestDraftWithUnknownCustomerRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-RV8", "کالا", costing.MethodMovingAverage)

	_, _, err := sales.New(db).CreateDraft(context.Background(), sales.SaleRequest{
		CustomerID:    "contact-does-not-exist",
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 1000}},
	})
	if err == nil {
		t.Fatal("expected foreign-key error for unknown customer")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales`).Scan(&count); err != nil {
		t.Fatalf("cannot count sales: %v", err)
	}
	if count != 0 {
		t.Fatalf("no draft must remain after failed insert, got %d", count)
	}
}

// اطمینان از اینکه تراز کل پس از عملیات ترکیبی همچنان برابر است.
func TestTrialBalanceAfterMixedOperations(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV9", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 60000, LineDiscount: 5000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 90000, LineDiscount: 3000}},
		PaidTotal:     177000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	assertLedgerIntact(t, db)

	debit, credit, err := accounting.New(db).TrialBalance(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance must be equal: %d != %d", debit, credit)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM journal_entries WHERE total_debit <> total_credit`).Scan(&rows); err != nil {
		t.Fatalf("cannot check entries: %v", err)
	}
	if rows != 0 {
		t.Fatalf("expected no entry with mismatched totals, got %d", rows)
	}
	_ = sql.ErrNoRows
}
