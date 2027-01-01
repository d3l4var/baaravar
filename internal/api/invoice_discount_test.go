package api_test

import (
	"net/http"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// INVOICE-DISCOUNT-API-001: تخفیف کل فاکتور فروش — توزیع به اقلام، کاهش
// درآمد خالص (۴۱۰۲)، و رد تخفیف منفی یا بیشتر از خالص اقلام.
func TestSaleInvoiceDiscountAPI(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate":        testsupport.FinancialDate,
		"paidTotal":            150000,
		"cashAccountId":        "cash-main",
		"invoiceDiscountTotal": 50000,
		"items": []map[string]any{
			{"productId": f.productID, "quantity": 2, "unitPrice": 100000},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sale draft with invoice discount: %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)

	var allocated, lineTotal, total, discountTotal int64
	if err := f.db.QueryRow(`SELECT invoice_discount_allocated, line_total FROM sale_items WHERE sale_id = ?`, saleID).
		Scan(&allocated, &lineTotal); err != nil {
		t.Fatalf("read sale item: %v", err)
	}
	if allocated != 50000 || lineTotal != 150000 {
		t.Fatalf("item allocation/total = %d/%d, want 50000/150000", allocated, lineTotal)
	}
	if err := f.db.QueryRow(`SELECT total, discount_total FROM sales WHERE id = ?`, saleID).
		Scan(&total, &discountTotal); err != nil {
		t.Fatalf("read sale: %v", err)
	}
	if total != 150000 || discountTotal != 50000 {
		t.Fatalf("sale total/discount = %d/%d, want 150000/50000", total, discountTotal)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post sale: %d (%v)", resp.StatusCode, body)
	}
	if body["total"] != float64(150000) {
		t.Fatalf("posted total = %v, want 150000", body["total"])
	}
	var revenue, discount, cash int64
	if err := f.db.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN account_code='4001' THEN credit-debit END),0),
		COALESCE(SUM(CASE WHEN account_code='4102' THEN debit-credit END),0),
		COALESCE(SUM(CASE WHEN account_code='1101' THEN debit-credit END),0)
		FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		WHERE je.status='posted'`).Scan(&revenue, &discount, &cash); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if revenue != 200000 || discount != 50000 || cash != 150000 {
		t.Fatalf("ledger revenue/discount/cash = %d/%d/%d, want 200000/50000/150000", revenue, discount, cash)
	}

	// تخفیف منفی
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate":        testsupport.FinancialDate,
		"invoiceDiscountTotal": -1,
		"items":                []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("negative invoice discount: expected 4xx, got %d (%v)", resp.StatusCode, body)
	}
	// تخفیف بیشتر از خالص اقلام
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate":        testsupport.FinancialDate,
		"invoiceDiscountTotal": 100001,
		"items":                []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("excess invoice discount: expected 4xx, got %d (%v)", resp.StatusCode, body)
	}
}

// INVOICE-DISCOUNT-API-002: تخفیف کل فاکتور خرید پیش از هزینهٔ جانبی و مالیات.
func TestPurchaseInvoiceDiscountAPI(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":           f.supplierID,
		"financialDate":        testsupport.FinancialDate,
		"invoiceDiscountTotal": 10000,
		"landedCost":           30000,
		"paidTotal":            0,
		"items": []map[string]any{
			{"productId": f.productID, "quantity": 3, "unitPrice": 100000},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create purchase draft with invoice discount: %d (%v)", resp.StatusCode, body)
	}
	purchaseID, _ := body["purchaseId"].(string)

	var total, discountTotal, allocated, lineTotal int64
	if err := f.db.QueryRow(`SELECT total, discount_total FROM purchases WHERE id = ?`, purchaseID).
		Scan(&total, &discountTotal); err != nil {
		t.Fatalf("read purchase: %v", err)
	}
	// 300000 − 10000 + 30000 = 320000
	if total != 320000 || discountTotal != 10000 {
		t.Fatalf("purchase total/discount = %d/%d, want 320000/10000", total, discountTotal)
	}
	if err := f.db.QueryRow(`SELECT invoice_discount_allocated, line_total FROM purchase_items WHERE purchase_id = ?`, purchaseID).
		Scan(&allocated, &lineTotal); err != nil {
		t.Fatalf("read purchase item: %v", err)
	}
	if allocated != 10000 || lineTotal != 290000 {
		t.Fatalf("purchase item allocation/total = %d/%d, want 10000/290000", allocated, lineTotal)
	}
}
