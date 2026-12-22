package api_test

import (
	"net/http"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// RECONCILE-API-001: bank statement reconciliation endpoint matches a receipt
// and reports the closing-balance difference.
func TestReconcileAccountEndpoint(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/cash/accounts", map[string]any{
		"name": "بانک مغایرت API", "accountType": "bank",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create bank account: %d (%v)", resp.StatusCode, body)
	}
	accountID, _ := body["id"].(string)
	if accountID == "" {
		t.Fatalf("missing account id: %v", body)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "rec-api-1", map[string]any{
		"cashAccountId": accountID,
		"contactId":     f.customerID,
		"amount":        100000,
		"financialDate": testsupport.FinancialDate,
		"description":   "واریز مشتری",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d (%v)", resp.StatusCode, body)
	}

	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/cash/accounts/"+accountID+"/reconcile", map[string]any{
		"statementDate":  testsupport.FinancialDate,
		"closingBalance": 100000,
		"lines": []map[string]any{
			{"date": testsupport.FinancialDate, "amount": 100000, "description": "واریز مشتری"},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reconcile: %d (%v)", resp.StatusCode, body)
	}
	if body["bookBalance"] != float64(100000) || body["difference"] != float64(0) {
		t.Fatalf("unexpected balances: %v", body)
	}
	matched, _ := body["matched"].([]any)
	if len(matched) != 1 {
		t.Fatalf("matched = %d, want 1 (%v)", len(matched), body)
	}

	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/cash/accounts/"+accountID+"/reconcile", map[string]any{
		"statementDate": testsupport.FinancialDate,
		"lines":         []map[string]any{{"date": testsupport.FinancialDate, "amount": 0}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("zero amount line: expected 400, got %d (%v)", resp.StatusCode, body)
	}
}
