package closing_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/closing"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func balanceOf(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	bal, err := accounting.New(db).Balance(context.Background(), code, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read account %s: %v", code, err)
	}
	return bal
}

// runProfitableFlow چرخه خرید-فروش-خرید با سود ۲۲۰٬۰۰۰ ریال می‌سازد.
func runProfitableFlow(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-FISC", "کالای دوره", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	pur := purchasing.New(db)

	if _, err := pur.Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
		PaidTotal:     1200000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	if _, err := pur.Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 20, UnitPrice: 90000}},
	}); err != nil {
		t.Fatalf("cannot purchase again: %v", err)
	}
}

// FISC-001: بستن دوره با کسری معلق مجاز نیست
func TestCloseBlockedByPendingValuation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-F1", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	// فروش بیش از موجودی → کسری معلق
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 8, UnitPrice: 100000}},
		PaidTotal:     800000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	_, err := closing.New(db).Close(ctx, testsupport.PeriodID, "پایان سال", "مدیر")
	if err == nil {
		t.Fatal("expected close to be blocked by pending valuation")
	}
	if !domainerrors.Is(err, domainerrors.CodeValuationPending) {
		t.Fatalf("expected valuation_pending, got %v", err)
	}
}

// FISC-002: سند اختتامیه حساب‌های سود و زیان را صفر و نتیجه را منتقل می‌کند
func TestClosePostsClosingEntry(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	runProfitableFlow(t, db)

	res, err := closing.New(db).Close(ctx, testsupport.PeriodID, "پایان سال ۱۴۰۵", "مدیر")
	if err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	if res.NetProfit != 220000 {
		t.Fatalf("expected net profit 220000, got %d", res.NetProfit)
	}
	if res.EntryID == "" {
		t.Fatal("closing entry must be created")
	}

	if got := balanceOf(t, db, "4001"); got != 0 {
		t.Fatalf("revenue account must be zero after close, got %d", got)
	}
	if got := balanceOf(t, db, "5001"); got != 0 {
		t.Fatalf("COGS account must be zero after close, got %d", got)
	}
	if got := balanceOf(t, db, "3002"); got != -220000 {
		t.Fatalf("expected retained earnings credit 220000, got %d", got)
	}
	// دارایی‌ها دست‌نخورده می‌مانند
	if got := balanceOf(t, db, "1301"); got != 1620000 {
		t.Fatalf("inventory account must remain 1620000, got %d", got)
	}

	var status string
	if err := db.QueryRow(`SELECT status FROM fiscal_periods WHERE id = ?`, testsupport.PeriodID).Scan(&status); err != nil {
		t.Fatalf("cannot read period: %v", err)
	}
	if status != "closed" {
		t.Fatalf("expected closed period, got %s", status)
	}

	debit, credit, err := accounting.New(db).TrialBalance(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance must stay equal after closing: %d != %d", debit, credit)
	}
}

// FISC-003: بازگشایی دوره با دلیل، ثبت مجدد را ممکن می‌کند
func TestReopenPeriodAllowsPostingAgain(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	runProfitableFlow(t, db)

	svc := closing.New(db)
	if _, err := svc.Close(ctx, testsupport.PeriodID, "پایان سال", "مدیر"); err != nil {
		t.Fatalf("cannot close: %v", err)
	}

	// ثبت در دوره بسته باید رد شود
	productID := testsupport.CreateProduct(t, db, "SKU-F3", "کالای جدید", costing.MethodMovingAverage)
	_, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 1000}},
		PaidTotal:     1000,
	})
	if err == nil || !domainerrors.Is(err, domainerrors.CodePeriodClosed) {
		t.Fatalf("expected period_closed while closed, got %v", err)
	}

	if err := svc.Reopen(ctx, testsupport.PeriodID, "اصلاح سند فروش", "مدیر"); err != nil {
		t.Fatalf("cannot reopen: %v", err)
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM fiscal_periods WHERE id = ?`, testsupport.PeriodID).Scan(&status); err != nil {
		t.Fatalf("cannot read period: %v", err)
	}
	if status != "reopened" {
		t.Fatalf("expected reopened, got %s", status)
	}

	var audits int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action = 'reopen' AND entity_id = ?`, testsupport.PeriodID).
		Scan(&audits); err != nil {
		t.Fatalf("cannot count audit logs: %v", err)
	}
	if audits != 1 {
		t.Fatalf("expected 1 reopen audit log, got %d", audits)
	}
}

// FISC-004: بستن دوباره دوره بسته‌شده باید رد شود
func TestCloseTwiceRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	runProfitableFlow(t, db)

	svc := closing.New(db)
	if _, err := svc.Close(ctx, testsupport.PeriodID, "پایان سال", "مدیر"); err != nil {
		t.Fatalf("cannot close: %v", err)
	}
	_, err := svc.Close(ctx, testsupport.PeriodID, "دوباره", "مدیر")
	if err == nil {
		t.Fatal("expected conflict on second close")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
}
