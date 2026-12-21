package api_test

import (
	"net/http"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// JOURNAL-API-001: manual corrective journal entry endpoint requires an
// idempotency key, posts a balanced entry, and replays on the same key.
func TestJournalEntryEndpoint(t *testing.T) {
	f := newFixture(t)
	payload := map[string]any{
		"financialDate": testsupport.FinancialDate,
		"description":   "اصلاح دستی آزمون",
		"lines": []map[string]any{
			{"accountCode": "5101", "debit": 25000},
			{"accountCode": "3001", "credit": 25000},
		},
	}
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/journal-entries", payload)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing idempotency key: expected 400, got %d (%v)", resp.StatusCode, body)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/journal-entries", "jv-api-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create journal entry: %d (%v)", resp.StatusCode, body)
	}
	docNo, _ := body["documentNo"].(string)
	if docNo == "" || body["totalDebit"] != float64(25000) {
		t.Fatalf("unexpected response: %v", body)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/journal-entries", "jv-api-1", payload)
	if resp.StatusCode != http.StatusCreated || body["documentNo"] != docNo {
		t.Fatalf("replay mismatch: %d (%v)", resp.StatusCode, body)
	}

	unbalanced := map[string]any{
		"financialDate": testsupport.FinancialDate,
		"description":   "نامتوازن",
		"lines": []map[string]any{
			{"accountCode": "5101", "debit": 25000},
			{"accountCode": "3001", "credit": 24000},
		},
	}
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/journal-entries", "jv-api-2", unbalanced)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unbalanced entry: expected 422, got %d (%v)", resp.StatusCode, body)
	}

	restricted := map[string]any{
		"financialDate": testsupport.FinancialDate,
		"description":   "حساب زیردفتری",
		"lines": []map[string]any{
			{"accountCode": "1101", "debit": 25000},
			{"accountCode": "3001", "credit": 25000},
		},
	}
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/journal-entries", "jv-api-3", restricted)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("restricted account: expected 400, got %d (%v)", resp.StatusCode, body)
	}
}
