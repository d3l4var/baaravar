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
