package api_test

import (
	"net/http"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// API-092: مسیرهای POST اثرگذار مالیِ «گذار وضعیت» بدون هدر Idempotency-Key
// خطای 400 idempotency_key_required می‌دهند — همان قرارداد ۱۲ مسیر قبلی.
func TestAPI092TransitionRoutesRequireIdempotencyKey(t *testing.T) {
	f := newFixture(t)
	routes := []struct {
		name string
		path string
		body map[string]any
	}{
		{"sale-post", "/api/sales/sale-missing/post", nil},
		{"purchase-post", "/api/purchases/purchase-missing/post", nil},
		{"cheque-collect", "/api/cheques/cheque-missing/collect", nil},
		{"cheque-bounce", "/api/cheques/cheque-missing/bounce", nil},
		{"cheque-settle", "/api/cheques/cheque-missing/settle", nil},
		{"stocktake-post", "/api/stocktakes/take-missing/post", nil},
		{"period-close", "/api/periods/" + testsupport.PeriodID + "/close",
			map[string]any{"reason": "پایان دوره", "user": "اپراتور"}},
		{"period-reopen", "/api/periods/" + testsupport.PeriodID + "/reopen",
			map[string]any{"reason": "اشتباه ثبت", "user": "اپراتور"}},
	}
	for _, rt := range routes {
		resp, body := doJSON(t, http.MethodPost, f.srv.URL+rt.path, rt.body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400 (%v)", rt.name, resp.StatusCode, body)
		}
		if body["code"] != "idempotency_key_required" {
			t.Fatalf("%s: code = %v, want idempotency_key_required", rt.name, body["code"])
		}
	}
}

// createSaleDraftForTest یک پیش‌نویس فروش نقدی می‌سازد و شناسه‌اش را برمی‌گرداند.
func createSaleDraftForTest(t *testing.T, f fixture) string {
	t.Helper()
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate, "paidTotal": 100000, "cashAccountId": "cash-main",
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 2, "unitPrice": 50000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create draft: status %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	if saleID == "" {
		t.Fatalf("create draft: missing saleId (%v)", body)
	}
	return saleID
}

// API-093: قطعی‌سازی فروش با کلید ایدمپوتنسی — تکرار همان کلید همان پاسخ را
// بازپخش می‌کند و اثر تکراری نمی‌سازد؛ همان کلید روی مسیر متفاوت 409 می‌دهد.
func TestAPI093SalePostReplayAndConflict(t *testing.T) {
	f := newFixture(t)
	saleID := createSaleDraftForTest(t, f)

	headers := map[string]string{"Idempotency-Key": idemKey("api", "sale-post", "1")}
	resp, first := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", nil, headers)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post: status %d (%v)", resp.StatusCode, first)
	}
	resp, second := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", nil, headers)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post replay: status %d (%v)", resp.StatusCode, second)
	}
	if first["documentNo"] != second["documentNo"] || first["eventId"] != second["eventId"] {
		t.Fatalf("replay mismatch: first=%v second=%v", first, second)
	}
	var events int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM business_events WHERE event_type = 'sale.posted'`).Scan(&events); err != nil {
		t.Fatalf("count sale.posted events: %v", err)
	}
	if events != 1 {
		t.Fatalf("sale.posted events = %d, want 1", events)
	}

	// همان کلید روی مسیر دیگری (فاکتور متفاوت) → 409 بدون اثر جدید
	other := createSaleDraftForTest(t, f)
	resp, body := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/sales/"+other+"/post", nil, headers)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("conflicting key reuse: status %d (%v), want 409", resp.StatusCode, body)
	}
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM business_events WHERE event_type = 'sale.posted'`).Scan(&events); err != nil {
		t.Fatalf("recount sale.posted events: %v", err)
	}
	if events != 1 {
		t.Fatalf("conflicting reuse created another event: %d events", events)
	}
}

// API-094: چرخهٔ عمر چک با کلید ایدمپوتنسی — وصول تکراری همان پاسخ را
// بازپخش می‌کند و فقط یک رویداد وصول ثبت می‌شود.
func TestAPI094ChequeCollectReplay(t *testing.T) {
	f := newFixture(t)
	headers := map[string]string{"Idempotency-Key": idemKey("api", "cheque", "1")}
	resp, body := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/cheques", map[string]any{
		"direction": "received", "contactId": f.customerID, "amount": 500000,
		"dueDate": testsupport.FinancialDate, "financialDate": testsupport.FinancialDate,
	}, headers)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("cheque create: status %d (%v)", resp.StatusCode, body)
	}
	chequeID, _ := body["id"].(string)
	if chequeID == "" {
		t.Fatalf("cheque create: missing chequeId (%v)", body)
	}

	collectHeaders := map[string]string{"Idempotency-Key": idemKey("api", "cheque-collect", "1")}
	resp, first := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/cheques/"+chequeID+"/collect", nil, collectHeaders)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cheque collect: status %d (%v)", resp.StatusCode, first)
	}
	resp, second := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/cheques/"+chequeID+"/collect", nil, collectHeaders)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cheque collect replay: status %d (%v)", resp.StatusCode, second)
	}
	if first["status"] != second["status"] || first["id"] != second["id"] {
		t.Fatalf("replay mismatch: first=%v second=%v", first, second)
	}
	if second["status"] != "collected" {
		t.Fatalf("collect status = %v, want collected", second["status"])
	}
	var events int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM business_events WHERE event_type = 'cheque.collected'`).Scan(&events); err != nil {
		t.Fatalf("count cheque.collected events: %v", err)
	}
	if events != 1 {
		t.Fatalf("cheque.collected events = %d, want 1", events)
	}
}

// API-095: بستن و بازگشایی دورهٔ مالی با کلید ایدمپوتنسی — تکرار همان پاسخ
// را بازپخش می‌کند و سند اختتامیهٔ تکراری نمی‌سازد.
func TestAPI095PeriodCloseReplay(t *testing.T) {
	f := newFixture(t)
	// فروش نقدی تا مانده سود و زیانی برای بستن دوره وجود داشته باشد
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate, "paidTotal": 100000, "cashAccountId": "cash-main",
		"items": []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sale draft: status %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post sale: status %d (%v)", resp.StatusCode, body)
	}

	payload := map[string]any{"reason": "پایان سال", "user": "اپراتور"}
	headers := map[string]string{"Idempotency-Key": idemKey("api", "period-close", "1")}
	resp, first := doJSONHeaders(t, http.MethodPost,
		f.srv.URL+"/api/periods/"+testsupport.PeriodID+"/close", payload, headers)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("period close: status %d (%v)", resp.StatusCode, first)
	}
	resp, second := doJSONHeaders(t, http.MethodPost,
		f.srv.URL+"/api/periods/"+testsupport.PeriodID+"/close", payload, headers)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("period close replay: status %d (%v)", resp.StatusCode, second)
	}
	if first["entryId"] != second["entryId"] {
		t.Fatalf("replay mismatch: first=%v second=%v", first, second)
	}
	var closingEntries int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM journal_entries WHERE source_event_type = 'fiscal_period.closed'`).Scan(&closingEntries); err != nil {
		t.Fatalf("count closing entries: %v", err)
	}
	if closingEntries != 1 {
		t.Fatalf("closing entries = %d, want 1", closingEntries)
	}
}
