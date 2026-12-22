package api_test

import (
	"net/http"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// PERIOD-API-001: custom fiscal periods can be created and edited via the API.
func TestFiscalPeriodEndpoints(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/periods", map[string]any{
		"name": "سال مالی ۱۴۰۶", "startDate": "2027-03-21", "endDate": "2028-03-20",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create period: %d (%v)", resp.StatusCode, body)
	}
	periodID, _ := body["id"].(string)
	if periodID == "" || body["status"] != "open" {
		t.Fatalf("unexpected period response: %v", body)
	}
	// A second period created while another period is current must report isCurrent=false.
	if body["isCurrent"] != false {
		t.Fatalf("non-current period must report isCurrent=false: %v", body)
	}

	// هم‌پوشانی با دوره موجود → ۴۰۹
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/periods", map[string]any{
		"name": "هم‌پوشان", "startDate": "2027-06-01", "endDate": "2028-06-01",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("overlapping period: expected 409, got %d (%v)", resp.StatusCode, body)
	}

	// بازه نامعتبر → ۴۰۰
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/periods", map[string]any{
		"name": "نامعتبر", "startDate": "2029-03-21", "endDate": "2029-03-01",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid range: expected 400, got %d (%v)", resp.StatusCode, body)
	}

	// ویرایش دوره بدون سند: تغییر نام و بازه مجاز است
	resp, body = doJSON(t, http.MethodPut, f.srv.URL+"/api/periods/"+periodID, map[string]any{
		"name": "سال مالی ۱۴۰۶ (اصلاح‌شده)", "startDate": "2027-03-21", "endDate": "2028-06-20",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update empty period: %d (%v)", resp.StatusCode, body)
	}
	if body["name"] != "سال مالی ۱۴۰۶ (اصلاح‌شده)" || body["endDate"] != "2028-06-20" {
		t.Fatalf("period not updated: %v", body)
	}

	// دوره دارای سند ثبت‌شده: تغییر بازه ممنوع است
	if _, err := f.db.Exec(
		`INSERT INTO business_events (id, event_type, source_document_id, source_document_type,
		   occurred_at, financial_date, fiscal_period_id, idempotency_key, content_hash, status, created_at)
		 VALUES ('evt-period-api-1', 'cash.received', 'doc-period-1', 'cash_transaction', 1, ?, ?, 'period-api-key-1', 'hash-1', 'posted', 1)`,
		testsupport.FinancialDate, testsupport.PeriodID); err != nil {
		t.Fatalf("cannot seed business event: %v", err)
	}
	resp, body = doJSON(t, http.MethodPut, f.srv.URL+"/api/periods/"+testsupport.PeriodID, map[string]any{
		"name": "دوره تست", "startDate": "2025-01-01", "endDate": "2027-12-31",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("resizing period with posted docs: expected 409, got %d (%v)", resp.StatusCode, body)
	}

	// فهرست دوره‌ها هر دو دوره را نشان می‌دهد
	resp, rows := doJSONArray(t, f.srv.URL+"/api/periods")
	if resp.StatusCode != http.StatusOK || len(rows) < 2 {
		t.Fatalf("expected at least 2 periods, got %d rows (%d)", len(rows), resp.StatusCode)
	}
}
