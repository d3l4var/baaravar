package api_test

import (
	"net/http"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// API-090: همهٔ مسیرهای POST اثرگذار مالی بدون هدر Idempotency-Key خطای
// 400 idempotency_key_required می‌دهند (قرارداد یکسان با سند اصلاحی دستی).
func TestAPI090BalanceRoutesRequireIdempotencyKey(t *testing.T) {
	f := newFixture(t)
	routes := []struct {
		name string
		path string
		body map[string]any
	}{
		{"receipt", "/api/cash/receipts", map[string]any{
			"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 1000,
			"financialDate": testsupport.FinancialDate,
		}},
		{"payment", "/api/cash/payments", map[string]any{
			"cashAccountId": "cash-main", "contactId": f.supplierID, "amount": 1000,
			"financialDate": testsupport.FinancialDate,
		}},
		{"transfer", "/api/cash/transfers", map[string]any{
			"fromAccountId": "cash-main", "toAccountId": "bank-main", "amount": 1000,
			"financialDate": testsupport.FinancialDate,
		}},
		{"pos-settlement", "/api/cash/pos-settlements", map[string]any{
			"posAccountId": "pos-main", "bankAccountId": "bank-main", "amount": 1000,
			"fee": 10, "financialDate": testsupport.FinancialDate,
		}},
		{"adjust-balance", "/api/cash/accounts/cash-main/balance", map[string]any{
			"actualBalance": 5000, "reason": "شمارش", "financialDate": testsupport.FinancialDate,
		}},
		{"expense", "/api/expenses", map[string]any{
			"expenseAccountCode": "5101", "cashAccountId": "cash-main", "amount": 1000,
			"financialDate": testsupport.FinancialDate,
		}},
		{"stock-adjustment", "/api/stock-adjustments", map[string]any{
			"kind": "in", "productId": f.productID, "quantity": 1, "unitCost": 1000,
			"financialDate": testsupport.FinancialDate, "reason": "اضافه‌شمارش",
		}},
		{"stock-transfer", "/api/stock-transfers", map[string]any{
			"productId": f.productID, "fromLocationId": "loc-main", "toLocationId": "loc-quarantine",
			"quantity": 1, "financialDate": testsupport.FinancialDate,
		}},
		{"cheque", "/api/cheques", map[string]any{
			"direction": "received", "contactId": f.customerID, "amount": 1000,
			"dueDate": testsupport.FinancialDate, "financialDate": testsupport.FinancialDate,
		}},
		{"sale-return", "/api/sales/sale-missing/returns", map[string]any{
			"financialDate": testsupport.FinancialDate,
			"items":         []map[string]any{{"saleItemId": "si-missing", "quantity": 1, "qualityStatus": "sellable"}},
		}},
		{"purchase-return", "/api/purchases/purchase-missing/returns", map[string]any{
			"financialDate": testsupport.FinancialDate,
			"items":         []map[string]any{{"purchaseItemId": "pi-missing", "quantity": 1}},
		}},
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

// API-091: تکرار POST با همان هدر و همان بدنه فقط یک اثر می‌سازد و همان پاسخ
// را برمی‌گرداند؛ همان کلید با بدنهٔ متفاوت 409 می‌دهد.
func TestAPI091ReceiptReplayAndConflictViaHeader(t *testing.T) {
	f := newFixture(t)
	payload := map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 45000,
		"financialDate": testsupport.FinancialDate, "description": "دریافت API",
	}
	headers := map[string]string{"Idempotency-Key": idemKey("api", "receipt", "1")}
	resp, first := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", payload, headers)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: status %d (%v)", resp.StatusCode, first)
	}
	resp, second := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", payload, headers)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt replay: status %d (%v)", resp.StatusCode, second)
	}
	if first["transactionId"] != second["transactionId"] {
		t.Fatalf("replay transactionId = %v, want %v", second["transactionId"], first["transactionId"])
	}
	var rows int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type = 'receipt'`).Scan(&rows); err != nil {
		t.Fatalf("count receipts: %v", err)
	}
	if rows != 1 {
		t.Fatalf("receipt rows = %d, want 1", rows)
	}

	conflict := map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 46000,
		"financialDate": testsupport.FinancialDate, "description": "دریافت API",
	}
	resp, body := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", conflict, headers)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("conflicting replay: status %d (%v), want 409", resp.StatusCode, body)
	}
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM cash_transactions WHERE transaction_type = 'receipt'`).Scan(&rows); err != nil {
		t.Fatalf("count receipts: %v", err)
	}
	if rows != 1 {
		t.Fatalf("conflicting replay created another receipt: %d rows", rows)
	}
}
