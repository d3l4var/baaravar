// Package review — آزمون‌های بازبینی (دور سوم): FIFO، مسیر API، سرریز عددی
package review_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-010: مصرف کامل لایه FIFO باید ارزش باقی‌مانده را دقیقاً صفر کند
// (تخصیص باید متناسب با ارزش باقی‌مانده باشد، نه ضرب بهای واحد گردشده).
func TestFIFOFullyConsumedLayerLeavesNoResidualValue(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV10", "کالا", costing.MethodFIFO)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	// ۳ عدد × ۱۰۰٬۰۰۰ با تخفیف ۱۰٬۰۰۰ → ارزش لایه ۲۹۰٬۰۰۰ (بهای واحد ۹۶٬۶۶۶)
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000, LineDiscount: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	res, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 120000}},
		PaidTotal:     360000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	if res.Cost != 290000 {
		t.Fatalf("expected COGS 290000 (full layer value), got %d", res.Cost)
	}

	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("expected empty stock with zero value, got qty=%d value=%d", qty, value)
	}
	if got := balanceOf(t, db, "1301"); got != 0 {
		t.Fatalf("inventory account must be zero after full consumption, got %d", got)
	}
}

// REVIEW-011: مسیر ناشناخته زیر /api باید 404 جیسون بدهد، نه صفحه HTML.
func TestUnknownAPIPathReturnsJSON404(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/index.html", []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatalf("cannot write index: %v", err)
	}
	srv := httptest.NewServer(api.New(db).WithWebDir(dir).Handler())
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/does-not-exist")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown API path, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected JSON content type, got %q", ct)
	}
}

// REVIEW-012: سرریز عددی در مبلغ سطر باید رد شود (ریسک R-10).
func TestSaleLineOverflowRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV12", "کالا", costing.MethodMovingAverage)

	_, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{
			ProductID: productID,
			Quantity:  4_000_000_000,
			UnitPrice: 4_000_000_000,
		}},
		PaidTotal: 0,
	})
	if err == nil {
		t.Fatal("expected overflow error for huge line amount")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales`).Scan(&count); err != nil {
		t.Fatalf("cannot count sales: %v", err)
	}
	if count != 0 {
		t.Fatalf("no sale must be stored after overflow rejection, got %d", count)
	}
}

// REVIEW-013: شماره‌گذاری اسناد یکتا و بدون تکرار است، حتی با پیش‌نویس‌های حذف‌شده.
func TestDocumentNumberingIsUnique(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV13", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := sales.New(db)
	// پیش‌نویس حذف‌شده شماره مصرف می‌کند (شکاف مجاز است) اما شماره تکراری نمی‌سازد
	draftID, _, err := svc.CreateDraft(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
		PaidTotal:     10000,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if err := svc.DeleteDraft(ctx, draftID); err != nil {
		t.Fatalf("cannot delete draft: %v", err)
	}

	for i := 0; i < 3; i++ {
		if _, err := svc.Post(ctx, sales.SaleRequest{
			FinancialDate: testsupport.FinancialDate,
			Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
			PaidTotal:     10000,
		}); err != nil {
			t.Fatalf("cannot post sale %d: %v", i, err)
		}
	}

	var total, distinct int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT document_no) FROM sales`).Scan(&total, &distinct); err != nil {
		t.Fatalf("cannot count document numbers: %v", err)
	}
	if total != distinct {
		t.Fatalf("document numbers must be unique: %d rows, %d distinct", total, distinct)
	}
	_ = sql.ErrNoRows
}

// REVIEW-014: هر کد حساب دفتر کل باید فقط یک صندوق/حساب بانکی داشته باشد
// (Migration 0010 و 0016 صندوق‌های تکراری ساخته بودند).
func TestCashAccountsAreUniquePerAccountCode(t *testing.T) {
	db := testsupport.OpenDB(t)

	rows, err := db.Query(`SELECT account_code, COUNT(*) FROM cash_accounts GROUP BY account_code HAVING COUNT(*) > 1`)
	if err != nil {
		t.Fatalf("cannot query cash accounts: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var count int
		if err := rows.Scan(&code, &count); err != nil {
			t.Fatalf("cannot scan: %v", err)
		}
		t.Fatalf("account code %s is used by %d cash accounts", code, count)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("row error: %v", err)
	}

	var dup int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM cash_accounts WHERE id IN ('ca-cash-main', 'ca-pos-main')`).Scan(&dup); err != nil {
		t.Fatalf("cannot check legacy ids: %v", err)
	}
	if dup != 0 {
		t.Fatalf("legacy duplicate cash accounts must be merged, found %d", dup)
	}

	var accounts int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cash_accounts WHERE is_active = 1`).Scan(&accounts); err != nil {
		t.Fatalf("cannot count accounts: %v", err)
	}
	if accounts != 3 {
		t.Fatalf("expected 3 canonical cash accounts (cash, pos, bank), got %d", accounts)
	}
}
