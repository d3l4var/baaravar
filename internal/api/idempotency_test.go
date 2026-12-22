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
		{"/api/cash/transfers", map[string]any{"fromAccountId": "cash-main", "toAccountId": "bank-main", "amount": 1000, "financialDate": testsupport.FinancialDate}},
		{"/api/cash/pos-settlements", map[string]any{"posAccountId": "pos-main", "bankAccountId": "bank-main", "amount": 1000, "fee": 0, "financialDate": testsupport.FinancialDate}},
		{"/api/cash/accounts/cash-main/balance", map[string]any{"actualBalance": 1000, "reason": "test", "financialDate": testsupport.FinancialDate}},
		{"/api/cheques", map[string]any{"direction": "received", "contactId": f.customerID, "amount": 1000, "dueDate": testsupport.FinancialDate, "financialDate": testsupport.FinancialDate}},
		{"/api/stock-adjustments", map[string]any{"kind": "in", "productId": f.productID, "quantity": 1, "unitCost": 80000, "financialDate": testsupport.FinancialDate}},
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

// IDMP-API-006: transfer replay must not move money twice or duplicate the journal entry.
func TestTransferIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-idmp-transfer-fund-1", map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 100000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("fund receipt: %d (%v)", resp.StatusCode, body)
	}
	before := snapshotCounts(t, f)
	payload := map[string]any{
		"fromAccountId": "cash-main", "toAccountId": "bank-main", "amount": 40000,
		"financialDate": testsupport.FinancialDate, "description": "انتقال تکراری",
	}

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/transfers", "api-idmp-transfer-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first transfer: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.cashTransactions != before.cashTransactions+2 ||
		afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first transfer must create one journal entry and two cash rows: before=%+v after=%+v", before, afterFirst)
	}

	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/transfers", "api-idmp-transfer-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed transfer: %d (%v)", resp.StatusCode, replay)
	}
	if replay["transactionId"] != first["transactionId"] || replay["eventId"] != first["eventId"] {
		t.Fatalf("transfer replay must return original identifiers: first=%v replay=%v", first, replay)
	}
	afterReplay := snapshotCounts(t, f)
	if afterReplay != afterFirst {
		t.Fatalf("transfer replay must not change state: before=%+v after=%+v", afterFirst, afterReplay)
	}
	if afterReplay.cashBalance != before.cashBalance-40000 {
		t.Fatalf("cash must decrease once: before=%d after=%d", before.cashBalance, afterReplay.cashBalance)
	}
	var bankBalance int64
	if err := f.db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'bank-main'`).Scan(&bankBalance); err != nil {
		t.Fatalf("cannot read bank balance: %v", err)
	}
	if bankBalance != 40000 {
		t.Fatalf("bank must increase once: expected 40000, got %d", bankBalance)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-007: POS settlement replay must not duplicate settlement or bank fee.
func TestPOSSettlementIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-idmp-pos-fund-1", map[string]any{
		"cashAccountId": "pos-main", "contactId": f.customerID, "amount": 50000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("pos receipt: %d (%v)", resp.StatusCode, body)
	}
	before := snapshotCounts(t, f)
	payload := map[string]any{
		"posAccountId": "pos-main", "bankAccountId": "bank-main", "amount": 45000, "fee": 5000,
		"financialDate": testsupport.FinancialDate, "description": "تسویه تکراری",
	}

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/pos-settlements", "api-idmp-pos-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first settlement: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.cashTransactions != before.cashTransactions+2 ||
		afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first settlement must create one journal entry and two cash rows: before=%+v after=%+v", before, afterFirst)
	}

	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/pos-settlements", "api-idmp-pos-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed settlement: %d (%v)", resp.StatusCode, replay)
	}
	if replay["transactionId"] != first["transactionId"] || replay["eventId"] != first["eventId"] {
		t.Fatalf("settlement replay must return original identifiers: first=%v replay=%v", first, replay)
	}
	afterReplay := snapshotCounts(t, f)
	if afterReplay != afterFirst {
		t.Fatalf("settlement replay must not change state: before=%+v after=%+v", afterFirst, afterReplay)
	}
	var posBalance, bankBalance int64
	if err := f.db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'pos-main'`).Scan(&posBalance); err != nil {
		t.Fatalf("cannot read pos balance: %v", err)
	}
	if err := f.db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'bank-main'`).Scan(&bankBalance); err != nil {
		t.Fatalf("cannot read bank balance: %v", err)
	}
	if posBalance != 0 || bankBalance != 45000 {
		t.Fatalf("settlement must apply once: pos=%d bank=%d", posBalance, bankBalance)
	}
	var feeTotal int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(debit),0) FROM journal_lines WHERE account_code = '5201'`).Scan(&feeTotal); err != nil {
		t.Fatalf("cannot sum bank fee: %v", err)
	}
	if feeTotal != 5000 {
		t.Fatalf("bank fee must be booked once: expected 5000, got %d", feeTotal)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-008: cheque creation replay must not create a second cheque or journal entry.
func TestChequeCreateIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	before := snapshotCounts(t, f)
	payload := map[string]any{
		"direction": "received", "contactId": f.customerID, "amount": 50000,
		"dueDate": testsupport.FinancialDate, "chequeNo": "123456", "bankName": "ملت",
		"financialDate": testsupport.FinancialDate,
	}

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques", "api-idmp-cheque-create-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first cheque: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first cheque must post one entry and one event: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques", "api-idmp-cheque-create-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed cheque: %d (%v)", resp.StatusCode, replay)
	}
	if replay["id"] != first["id"] {
		t.Fatalf("cheque replay must return the same id: first=%v replay=%v", first["id"], replay["id"])
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("cheque replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var chequeRows int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM cheques`).Scan(&chequeRows); err != nil {
		t.Fatalf("cannot count cheques: %v", err)
	}
	if chequeRows != 1 {
		t.Fatalf("expected one cheque row, got %d", chequeRows)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-009: cheque collect replay must return the original result and post once.
func TestChequeCollectIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, created := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques", "api-idmp-cheque-fund-1", map[string]any{
		"direction": "received", "contactId": f.customerID, "amount": 50000,
		"dueDate": testsupport.FinancialDate, "financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create cheque: %d (%v)", resp.StatusCode, created)
	}
	chequeID, _ := created["id"].(string)
	before := snapshotCounts(t, f)

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques/"+chequeID+"/collect", "api-idmp-cheque-collect-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first collect: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first collect must post one entry: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques/"+chequeID+"/collect", "api-idmp-cheque-collect-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replayed collect: %d (%v)", resp.StatusCode, replay)
	}
	if replay["status"] != "collected" {
		t.Fatalf("collect replay must return collected status, got %v", replay["status"])
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("collect replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var cashNet int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		WHERE jl.account_code = '1101' AND je.status = 'posted'`).Scan(&cashNet); err != nil {
		t.Fatalf("cannot read cash ledger: %v", err)
	}
	if cashNet != 50000 {
		t.Fatalf("cash ledger must increase once on collection: expected 50000, got %d", cashNet)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-010: stock adjustment replay must not duplicate stock movement or entry.
func TestStockAdjustmentIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	before := snapshotCounts(t, f)
	payload := map[string]any{
		"kind": "in", "productId": f.productID, "quantity": 2, "unitCost": 90000,
		"financialDate": testsupport.FinancialDate, "reason": "اضافه‌شمارش",
	}
	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stock-adjustments", "api-idmp-adj-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first adjustment: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first adjustment must post one entry: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stock-adjustments", "api-idmp-adj-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed adjustment: %d (%v)", resp.StatusCode, replay)
	}
	if replay["stockDocumentId"] != first["stockDocumentId"] {
		t.Fatalf("adjustment replay must return the same document: first=%v replay=%v", first["stockDocumentId"], replay["stockDocumentId"])
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("adjustment replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var qty int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 12 {
		t.Fatalf("stock must be 10 + 2 once, got %d", qty)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-011: stocktake post replay must not duplicate compound adjustments.
func TestStocktakePostIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, created := doJSON(t, http.MethodPost, f.srv.URL+"/api/stocktakes", map[string]any{
		"financialDate": testsupport.FinancialDate, "notes": "شمارش تست",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create stocktake: %d (%v)", resp.StatusCode, created)
	}
	header, _ := created["header"].(map[string]any)
	takeID, _ := header["id"].(string)
	if takeID == "" {
		t.Fatalf("stocktake response missing header id: %v", created)
	}
	resp, body := doJSON(t, http.MethodPut, f.srv.URL+"/api/stocktakes/"+takeID+"/items", map[string]any{
		"productId": f.productID, "counted": 7,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set count: %d (%v)", resp.StatusCode, body)
	}
	before := snapshotCounts(t, f)

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stocktakes/"+takeID+"/post", "api-idmp-stocktake-post-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first post: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first post must create one adjustment: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stocktakes/"+takeID+"/post", "api-idmp-stocktake-post-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replayed post: %d (%v)", resp.StatusCode, replay)
	}
	replayHeader, _ := replay["header"].(map[string]any)
	if replayHeader["status"] != "posted" {
		t.Fatalf("post replay must return posted document, got %v", replayHeader["status"])
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("post replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var qty int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 7 {
		t.Fatalf("stock must reflect one count: expected 7, got %d", qty)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-012: sale draft posting replay must not duplicate sale, stock or journal effects.
func TestSalePostIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, draft := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     200000,
		"items":         []map[string]any{{"productId": f.productID, "quantity": 2, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sale draft: %d (%v)", resp.StatusCode, draft)
	}
	saleID, _ := draft["saleId"].(string)
	before := snapshotCounts(t, f)

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-idmp-sale-post-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first sale post: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+2 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first sale post must create two entries (revenue+cost) and one event: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-idmp-sale-post-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replayed sale post: %d (%v)", resp.StatusCode, replay)
	}
	if replay["saleId"] != first["saleId"] || replay["documentNo"] != first["documentNo"] {
		t.Fatalf("sale replay must return original identifiers: first=%v replay=%v", first, replay)
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("sale replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var qty int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 8 {
		t.Fatalf("stock must decrease once: expected 8, got %d", qty)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-013: purchase draft posting replay must not duplicate purchase, stock or journal effects.
func TestPurchasePostIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, draft := doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":    f.supplierID,
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     240000,
		"items":         []map[string]any{{"productId": f.productID, "quantity": 3, "unitPrice": 80000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create purchase draft: %d (%v)", resp.StatusCode, draft)
	}
	purchaseID, _ := draft["purchaseId"].(string)
	before := snapshotCounts(t, f)

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/post", "api-idmp-purchase-post-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first purchase post: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+2 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first purchase post must create two entries and one event: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/post", "api-idmp-purchase-post-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replayed purchase post: %d (%v)", resp.StatusCode, replay)
	}
	if replay["purchaseId"] != first["purchaseId"] || replay["documentNo"] != first["documentNo"] {
		t.Fatalf("purchase replay must return original identifiers: first=%v replay=%v", first, replay)
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("purchase replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var qty int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 13 {
		t.Fatalf("stock must increase once: expected 13, got %d", qty)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-014: sale return replay must not duplicate return, stock or journal effects.
func TestSaleReturnIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, draft := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     200000,
		"items":         []map[string]any{{"productId": f.productID, "quantity": 2, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sale draft: %d (%v)", resp.StatusCode, draft)
	}
	saleID, _ := draft["saleId"].(string)
	resp, posted := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-idmp-sale-return-fund-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post sale: %d (%v)", resp.StatusCode, posted)
	}
	var itemID string
	if err := f.db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, saleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	before := snapshotCounts(t, f)
	payload := map[string]any{
		"financialDate": testsupport.FinancialDate,
		"items":         []map[string]any{{"saleItemId": itemID, "quantity": 1, "qualityStatus": "sellable"}},
	}

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/returns", "api-idmp-sale-return-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first sale return: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+2 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first sale return must create two entries and one event: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/returns", "api-idmp-sale-return-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed sale return: %d (%v)", resp.StatusCode, replay)
	}
	if replay["returnId"] != first["returnId"] || replay["documentNo"] != first["documentNo"] {
		t.Fatalf("return replay must return original identifiers: first=%v replay=%v", first, replay)
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("sale return replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var returnRows int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM sales_returns`).Scan(&returnRows); err != nil {
		t.Fatalf("cannot count returns: %v", err)
	}
	if returnRows != 1 {
		t.Fatalf("expected one sales return row, got %d", returnRows)
	}
	var qty int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 9 {
		t.Fatalf("stock must be 10-2+1 once, got %d", qty)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-API-015: purchase return replay must not duplicate return, stock or journal effects.
func TestPurchaseReturnIdempotencyReplayHasNoDuplicateEffect(t *testing.T) {
	f := newFixture(t)
	resp, draft := doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":    f.supplierID,
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     240000,
		"items":         []map[string]any{{"productId": f.productID, "quantity": 3, "unitPrice": 80000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create purchase draft: %d (%v)", resp.StatusCode, draft)
	}
	purchaseID, _ := draft["purchaseId"].(string)
	resp, posted := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/post", "api-idmp-purchase-return-fund-1", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post purchase: %d (%v)", resp.StatusCode, posted)
	}
	var itemID string
	if err := f.db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchaseID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read purchase item: %v", err)
	}
	before := snapshotCounts(t, f)
	payload := map[string]any{
		"financialDate": testsupport.FinancialDate,
		"items":         []map[string]any{{"purchaseItemId": itemID, "quantity": 1}},
	}

	resp, first := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/returns", "api-idmp-purchase-return-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first purchase return: %d (%v)", resp.StatusCode, first)
	}
	afterFirst := snapshotCounts(t, f)
	if afterFirst.journalEntries != before.journalEntries+1 ||
		afterFirst.businessEvents != before.businessEvents+1 {
		t.Fatalf("first purchase return must create one entry and one event: before=%+v after=%+v", before, afterFirst)
	}
	resp, replay := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/returns", "api-idmp-purchase-return-1", payload)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("replayed purchase return: %d (%v)", resp.StatusCode, replay)
	}
	if replay["returnId"] != first["returnId"] || replay["documentNo"] != first["documentNo"] {
		t.Fatalf("return replay must return original identifiers: first=%v replay=%v", first, replay)
	}
	if got := snapshotCounts(t, f); got != afterFirst {
		t.Fatalf("purchase return replay must not change state: before=%+v after=%+v", afterFirst, got)
	}
	var returnRows int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM purchase_returns`).Scan(&returnRows); err != nil {
		t.Fatalf("cannot count returns: %v", err)
	}
	if returnRows != 1 {
		t.Fatalf("expected one purchase return row, got %d", returnRows)
	}
	var qty int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 12 {
		t.Fatalf("stock must be 10+3-1 once, got %d", qty)
	}
	assertLedgerBalanced(t, f)
}

// IDMP-016: sale/purchase post and return routes must reject requests without a key.
func TestSaleAndPurchaseRoutesRequireIdempotencyKey(t *testing.T) {
	f := newFixture(t)
	resp, saleDraft := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     100000,
		"items":         []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sale draft: %d (%v)", resp.StatusCode, saleDraft)
	}
	saleID, _ := saleDraft["saleId"].(string)
	resp, purchaseDraft := doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":    f.supplierID,
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     80000,
		"items":         []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 80000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create purchase draft: %d (%v)", resp.StatusCode, purchaseDraft)
	}
	purchaseID, _ := purchaseDraft["purchaseId"].(string)
	before := snapshotCounts(t, f)

	cases := []struct {
		path    string
		payload map[string]any
	}{
		{"/api/sales/" + saleID + "/post", map[string]any{}},
		{"/api/purchases/" + purchaseID + "/post", map[string]any{}},
		{"/api/sales/" + saleID + "/returns", map[string]any{"financialDate": testsupport.FinancialDate, "items": []map[string]any{{"saleItemId": "x", "quantity": 1, "qualityStatus": "sellable"}}}},
		{"/api/purchases/" + purchaseID + "/returns", map[string]any{"financialDate": testsupport.FinancialDate, "items": []map[string]any{{"purchaseItemId": "x", "quantity": 1}}}},
	}
	for _, tc := range cases {
		resp, body := doJSON(t, http.MethodPost, f.srv.URL+tc.path, tc.payload)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s without key: expected 400, got %d (%v)", tc.path, resp.StatusCode, body)
		}
		if body["code"] != "idempotency_key_required" {
			t.Fatalf("%s without key: unexpected code %v", tc.path, body["code"])
		}
	}
	if got := snapshotCounts(t, f); got != before {
		t.Fatalf("rejected requests must not mutate state: before=%+v after=%+v", before, got)
	}
}
