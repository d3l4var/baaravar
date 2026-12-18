package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

// financialCounts شمارنده‌های اثر مالی را برای اثبات عدم تکرار برمی‌گرداند.
type financialCounts struct {
	cashTransactions int
	journalEntries   int
	journalLines     int
	businessEvents   int
	idempotencyRows  int
	cashBalance      int64
	expenses         int
}

func snapshotCounts(t *testing.T, f fixture) financialCounts {
	t.Helper()
	var c financialCounts
	queries := []struct {
		sql  string
		dest *int
	}{
		{`SELECT COUNT(*) FROM cash_transactions`, &c.cashTransactions},
		{`SELECT COUNT(*) FROM journal_entries`, &c.journalEntries},
		{`SELECT COUNT(*) FROM journal_lines`, &c.journalLines},
		{`SELECT COUNT(*) FROM business_events`, &c.businessEvents},
		{`SELECT COUNT(*) FROM operation_idempotency`, &c.idempotencyRows},
		{`SELECT COUNT(*) FROM expenses`, &c.expenses},
	}
	for _, q := range queries {
		if err := f.db.QueryRow(q.sql).Scan(q.dest); err != nil {
			t.Fatalf("cannot count (%s): %v", q.sql, err)
		}
	}
	if err := f.db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&c.cashBalance); err != nil {
		t.Fatalf("cannot read cash balance: %v", err)
	}
	return c
}

func assertLedgerBalanced(t *testing.T, f fixture) {
	t.Helper()
	var debit, credit int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(debit),0), COALESCE(SUM(credit),0)
		FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		WHERE je.status = 'posted'`).Scan(&debit, &credit); err != nil {
		t.Fatalf("cannot sum ledger: %v", err)
	}
	if debit != credit {
		t.Fatalf("ledger must stay balanced: debit=%d credit=%d", debit, credit)
	}
}

// IDMP-API-001: replay of the same receipt request must not create a second financial effect.
func TestReceiptIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	payload := map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 100000,
		"financialDate": testsupport.FinancialDate, "description": "دریافت تکراری",
	}

	before := snapshotCounts(t, f)
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-idmp-receipt-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first receipt: %d (%v)", resp.StatusCode, body)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.cashTransactions != before.cashTransactions+1 ||
		afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 ||
		afterFirst.idempotencyRows != before.idempotencyRows+1 {
		t.Fatalf("first receipt must have exactly one effect: before=%+v after=%+v", before, afterFirst)
	}

	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-idmp-receipt-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed receipt: %d (%v)", resp.StatusCode, replay)
	}
	if replay["transactionId"] != body["transactionId"] || replay["eventId"] != body["eventId"] {
		t.Fatalf("replay must return original identifiers: first=%v replay=%v", body, replay)
	}

	afterReplay := snapshotCounts(t, f)
	if afterReplay != afterFirst {
		t.Fatalf("replay must not change any financial counter: afterFirst=%+v afterReplay=%+v", afterFirst, afterReplay)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-002: same key with a changed payload must conflict and leave state untouched.
func TestReceiptIdempotencyPayloadConflictLeavesStateUnchanged(t *testing.T) {
	f := newFixture(t)
	payload := map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 100000,
		"financialDate": testsupport.FinancialDate,
	}
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-idmp-conflict-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first receipt: %d (%v)", resp.StatusCode, body)
	}
	afterFirst := snapshotCounts(t, f)

	changed := map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 150000,
		"financialDate": testsupport.FinancialDate,
	}
	resp, conflict := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-idmp-conflict-1", changed)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("changed payload replay: expected 409, got %d (%v)", resp.StatusCode, conflict)
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("conflict must not mutate state: before=%+v after=%+v", afterFirst, got)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-003: financial mutation endpoints must reject requests without an Idempotency-Key.
func TestFinancialEndpointsRequireIdempotencyKey(t *testing.T) {
	f := newFixture(t)
	paths := []struct {
		path    string
		payload map[string]any
	}{
		{"/api/cash/receipts", map[string]any{"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 1000, "financialDate": testsupport.FinancialDate}},
		{"/api/cash/payments", map[string]any{"cashAccountId": "cash-main", "contactId": f.supplierID, "amount": 1000, "financialDate": testsupport.FinancialDate}},
		{"/api/expenses", map[string]any{"expenseAccountCode": "5101", "cashAccountId": "cash-main", "amount": 1000, "financialDate": testsupport.FinancialDate}},
	}
	before := snapshotCounts(t, f)
	for _, tc := range paths {
		resp, body := doJSON(t, http.MethodPost, f.srv.URL+tc.path, tc.payload)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s without key: expected 400, got %d (%v)", tc.path, resp.StatusCode, body)
		}
		if body["code"] != "idempotency_key_required" {
			t.Fatalf("%s without key: unexpected error code %v", tc.path, body["code"])
		}
	}
	if got := snapshotCounts(t, f); got != before {
		t.Fatalf("rejected requests must not mutate state: before=%+v after=%+v", before, got)
	}
}

// IDMP-API-004: expense replay must not duplicate the expense, cash movement, or journal entry.
func TestExpenseIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-idmp-expense-fund-1", map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 200000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("fund receipt: %d (%v)", resp.StatusCode, body)
	}
	before := snapshotCounts(t, f)

	payload := map[string]any{
		"expenseAccountCode": "5101",
		"cashAccountId":      "cash-main",
		"amount":             50000,
		"financialDate":      testsupport.FinancialDate,
		"description":        "هزینه تکراری",
	}
	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/expenses", "api-idmp-expense-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first expense: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.expenses != before.expenses+1 ||
		afterFirst.cashTransactions != before.cashTransactions+1 ||
		afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first expense must have exactly one effect: before=%+v after=%+v", before, afterFirst)
	}

	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/expenses", "api-idmp-expense-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed expense: %d (%v)", resp.StatusCode, replay)
	}
	if replay["expenseId"] != first["expenseId"] || replay["documentNo"] != first["documentNo"] {
		t.Fatalf("expense replay must return original identifiers: first=%v replay=%v", first, replay)
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("expense replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-005: concurrent duplicate requests with one key must produce exactly one effect.
func TestConcurrentDuplicateReceiptsProduceSingleEffect(t *testing.T) {
	f := newFixture(t)
	before := snapshotCounts(t, f)
	payload := map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 70000,
		"financialDate": testsupport.FinancialDate, "description": "هم‌زمان",
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("cannot encode payload: %v", err)
	}

	const workers = 8
	type outcome struct {
		status int
		txID   string
		body   map[string]any
	}
	results := make([]outcome, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req, err := http.NewRequest(http.MethodPost, f.srv.URL+"/api/cash/receipts", bytes.NewReader(raw))
			if err != nil {
				results[idx] = outcome{status: -1}
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "api-idmp-concurrent-1")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				results[idx] = outcome{status: -2}
				return
			}
			defer resp.Body.Close()
			var body map[string]any
			_ = json.NewDecoder(resp.Body).Decode(&body)
			txID, _ := body["transactionId"].(string)
			results[idx] = outcome{status: resp.StatusCode, txID: txID, body: body}
		}(i)
	}
	wg.Wait()

	txID := ""
	for i, r := range results {
		if r.status != http.StatusCreated {
			t.Fatalf("worker %d: expected 201, got %d (%v)", i, r.status, r.body)
		}
		if txID == "" {
			txID = r.txID
		} else if r.txID != txID {
			t.Fatalf("all replays must share one transactionId: %q vs %q", txID, r.txID)
		}
	}
	after := snapshotCounts(t, f)
	if after.cashTransactions != before.cashTransactions+1 ||
		after.journalEntries != before.journalEntries+1 ||
		after.businessEvents != before.businessEvents+1 ||
		after.cashBalance != before.cashBalance+70000 {
		t.Fatalf("concurrent duplicates must produce one effect: before=%+v after=%+v", before, after)
	}
	assertLedgerBalanced(t, f)
}
