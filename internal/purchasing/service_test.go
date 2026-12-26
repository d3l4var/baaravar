package purchasing_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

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

// PUR-001: خرید نقدی — ورود انبار، موجودی کالا، بدون پرداختنی.
func TestPurchasePostCash(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-P1", "شکر", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده تست")

	res, err := purchasing.New(db).Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		PaidTotal:     800000,
	})
	if err != nil {
		t.Fatalf("cannot post purchase: %v", err)
	}
	if res.Total != 800000 || res.Due != 0 {
		t.Fatalf("unexpected totals: %+v", res)
	}
	if res.DocumentNo != "P-2026-000001" {
		t.Fatalf("expected document no P-2026-000001, got %s", res.DocumentNo)
	}
	if got := stockOf(t, db, productID); got != 10 {
		t.Fatalf("expected stock 10, got %d", got)
	}
	if got := balanceOf(t, db, "1301"); got != 800000 {
		t.Fatalf("expected inventory debit 800000, got %d", got)
	}
	var payables int
	if err := db.QueryRow(`SELECT COUNT(*) FROM payables`).Scan(&payables); err != nil {
		t.Fatalf("cannot count payables: %v", err)
	}
	if payables != 0 {
		t.Fatalf("expected no payable row for cash purchase, got %d", payables)
	}
	// پرداختنی ایجاد و در همان سند تسویه می‌شود: مانده خالص باید صفر باشد
	if got := balanceOf(t, db, "2101"); got != 0 {
		t.Fatalf("expected net payable 0 after cash payment, got %d", got)
	}
	if got := balanceOf(t, db, "1101"); got != -800000 {
		t.Fatalf("expected cash -800000 (payment), got %d", got)
	}
}

// PUR-002: خرید نسیه — ایجاد بدهی به تأمین‌کننده.
func TestPurchasePostCreditCreatesPayable(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-P2", "برنج", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده تست")

	res, err := purchasing.New(db).Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 90000}},
	})
	if err != nil {
		t.Fatalf("cannot post credit purchase: %v", err)
	}

	var original, allocated, balance int64
	var status string
	if err := db.QueryRow(
		`SELECT original_amount, allocated_amount, balance, status FROM payables WHERE source_document_id = ?`,
		res.PurchaseID).Scan(&original, &allocated, &balance, &status); err != nil {
		t.Fatalf("cannot read payable: %v", err)
	}
	if original != 450000 || balance != 450000 || status != "open" {
		t.Fatalf("unexpected payable: %d/%d/%s", original, balance, status)
	}
}

// PUR-003: خرید پس از فروش با موجودی منفی — تسویه کسری و تعدیل بهای تمام‌شده.
func TestPurchaseSettlesShortfall(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-P3", "ماست", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده تست")

	// موجودی اولیه ۱۰ عدد با بهای ۸۰٬۰۰۰
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
		PaidTotal:     800000,
	}); err != nil {
		t.Fatalf("cannot seed stock: %v", err)
	}

	// فروش ۱۲ عدد → ۲ عدد کسری با ارزش موقت
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
		PaidTotal:     1200000,
	})
	if err != nil {
		t.Fatalf("cannot post sale: %v", err)
	}
	if !sale.Provisional {
		t.Fatal("expected provisional valuation on shortfall sale")
	}
	if got := stockOf(t, db, productID); got != -2 {
		t.Fatalf("expected stock -2, got %d", got)
	}

	// خرید بعدی ۲۰ عدد با بهای ۹۰٬۰۰۰ → تسویه کسری
	res, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 20, UnitPrice: 90000}},
		PaidTotal:     1800000,
	})
	if err != nil {
		t.Fatalf("cannot post second purchase: %v", err)
	}
	if res.CostAdjustment != 20000 {
		t.Fatalf("expected cost adjustment 20000, got %d", res.CostAdjustment)
	}
	if got := stockOf(t, db, productID); got != 18 {
		t.Fatalf("expected stock 18, got %d", got)
	}

	// سود: درآمد ۱٬۲۰۰٬۰۰۰ − بهای ۹۸۰٬۰۰۰ = ۲۲۰٬۰۰۰
	revenue := balanceOf(t, db, "4001")
	cogs := balanceOf(t, db, "5001")
	if profit := -revenue - cogs; profit != 220000 {
		t.Fatalf("expected profit 220000, got %d", profit)
	}
	// موجودی کالا باید با ارزش انبار برابر باشد
	_, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if got := balanceOf(t, db, "1301"); got != value {
		t.Fatalf("inventory account (%d) must equal stock value (%d)", got, value)
	}
	debit, credit, err := accounting.New(db).TrialBalance(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance must be equal: %d != %d", debit, credit)
	}
}

// خرید بدون تأمین‌کننده باید رد شود.
func TestPurchaseRequiresSupplier(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-P4", "چای", costing.MethodMovingAverage)

	_, err := purchasing.New(db).Post(context.Background(), purchasing.PurchaseRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 80000}},
	})
	if err == nil {
		t.Fatal("expected validation error without supplier")
	}
	if !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("expected validation_failed, got %v", err)
	}
}

// PURD-001: پیش‌نویس خرید هیچ اثر انبار یا حسابداری ندارد
func TestPurchaseDraftHasNoSideEffects(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PD1", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	purchaseID, docNo, err := purchasing.New(db).CreateDraft(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 50000}},
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if purchaseID == "" || docNo == "" {
		t.Fatal("draft must have id and document number")
	}

	var invoiceStatus, receiptStatus string
	var eventID sql.NullString
	var received int64
	if err := db.QueryRow(`SELECT invoice_status, receipt_status, business_event_id FROM purchases WHERE id = ?`, purchaseID).
		Scan(&invoiceStatus, &receiptStatus, &eventID); err != nil {
		t.Fatalf("cannot read draft: %v", err)
	}
	if invoiceStatus != "draft" || receiptStatus != "pending" || eventID.Valid {
		t.Fatalf("unexpected draft state: %s/%s/%v", invoiceStatus, receiptStatus, eventID)
	}
	if err := db.QueryRow(`SELECT received_quantity FROM purchase_items WHERE purchase_id = ?`, purchaseID).
		Scan(&received); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}
	if received != 0 {
		t.Fatalf("draft must not register receipt, got %d", received)
	}
	if got := stockOf(t, db, productID); got != 0 {
		t.Fatalf("draft must not move stock, got %d", got)
	}
	if got := balanceOf(t, db, "1301"); got != 0 {
		t.Fatalf("draft must not post inventory, got %d", got)
	}
}

// PURD-002: قطعی‌سازی پیش‌نویس خرید تمام اثرات را اعمال می‌کند
func TestPostPurchaseDraftAppliesEffects(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PD2", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)

	purchaseID, _, err := svc.CreateDraft(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 50000}},
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	res, err := svc.PostDraft(context.Background(), purchaseID)
	if err != nil {
		t.Fatalf("cannot post draft: %v", err)
	}
	if res.Total != 200000 {
		t.Fatalf("expected total 200000, got %d", res.Total)
	}
	if got := stockOf(t, db, productID); got != 4 {
		t.Fatalf("expected stock 4, got %d", got)
	}
	if got := balanceOf(t, db, "1301"); got != 200000 {
		t.Fatalf("expected inventory debit 200000, got %d", got)
	}
	var invoiceStatus, receiptStatus string
	if err := db.QueryRow(`SELECT invoice_status, receipt_status FROM purchases WHERE id = ?`, purchaseID).
		Scan(&invoiceStatus, &receiptStatus); err != nil {
		t.Fatalf("cannot read purchase: %v", err)
	}
	if invoiceStatus != "posted" || receiptStatus != "received" {
		t.Fatalf("expected posted/received, got %s/%s", invoiceStatus, receiptStatus)
	}
}

// PURD-003: قطعی‌سازی دوباره پیش‌نویس خرید باید رد شود
// PURD-003 (به‌روزشده، یافتهٔ ۰۴): قطعی‌سازی دوبارهٔ همان پیش‌نویس خرید اثر تکراری
// ندارد و همان نتیجهٔ قبلی را برمی‌گرداند (replay اتمیک).
func TestPostPurchaseDraftTwiceReplaysResult(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PD3", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)

	purchaseID, _, err := svc.CreateDraft(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 50000}},
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	first, err := svc.PostDraft(context.Background(), purchaseID)
	if err != nil {
		t.Fatalf("cannot post draft: %v", err)
	}
	second, err := svc.PostDraft(context.Background(), purchaseID)
	if err != nil {
		t.Fatalf("replay of posted purchase must return the prior result, got %v", err)
	}
	if second.EventID != first.EventID || second.DocumentNo != first.DocumentNo {
		t.Fatalf("replay returned %s/%s, want %s/%s", second.EventID, second.DocumentNo, first.EventID, first.DocumentNo)
	}
	if got := stockOf(t, db, productID); got != 2 {
		t.Fatalf("stock must change once (2), got %d", got)
	}
}

// PURD-004: حذف پیش‌نویس خرید مجاز و حذف سند قطعی ممنوع است
func TestDeletePurchaseDraftOnly(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PD4", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)

	draftID, _, err := svc.CreateDraft(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 50000}},
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if err := svc.DeleteDraft(context.Background(), draftID); err != nil {
		t.Fatalf("cannot delete draft: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM purchases WHERE id = ?`, draftID).Scan(&count); err != nil {
		t.Fatalf("cannot count: %v", err)
	}
	if count != 0 {
		t.Fatal("draft must be deleted")
	}

	posted, err := svc.Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 50000}},
	})
	if err != nil {
		t.Fatalf("cannot post purchase: %v", err)
	}
	if err := svc.DeleteDraft(context.Background(), posted.PurchaseID); err == nil {
		t.Fatal("posted purchase must not be deletable")
	}
}

// PURD-005: ویرایش پیش‌نویس خرید مبالغ را بازمحاسبه می‌کند و اثر انبار ندارد
func TestPurchaseDraftEdit(t *testing.T) {
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-PD5", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	svc := purchasing.New(db)

	purchaseID, _, err := svc.CreateDraft(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 50000}},
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if err := svc.AddItem(context.Background(), purchaseID, purchasing.Item{
		ProductID: productID, Quantity: 2, UnitPrice: 60000,
	}); err != nil {
		t.Fatalf("cannot add item: %v", err)
	}
	var total int64
	if err := db.QueryRow(`SELECT total FROM purchases WHERE id = ?`, purchaseID).Scan(&total); err != nil {
		t.Fatalf("cannot read draft: %v", err)
	}
	if total != 220000 {
		t.Fatalf("expected total 220000, got %d", total)
	}
	if got := stockOf(t, db, productID); got != 0 {
		t.Fatalf("draft editing must not move stock, got %d", got)
	}

	var itemID string
	if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ? ORDER BY line_order LIMIT 1`, purchaseID).
		Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}
	if err := svc.RemoveItem(context.Background(), purchaseID, itemID); err != nil {
		t.Fatalf("cannot remove item: %v", err)
	}
	if err := db.QueryRow(`SELECT total FROM purchases WHERE id = ?`, purchaseID).Scan(&total); err != nil {
		t.Fatalf("cannot read draft: %v", err)
	}
	if total != 120000 {
		t.Fatalf("expected total 120000, got %d", total)
	}
}
