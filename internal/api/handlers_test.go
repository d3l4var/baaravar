package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/d3l4var/baaravar/internal/testsupport"
)

var testKeySeq atomic.Int64

// idemKey کلید ایدمپوتنسی آزمون را در زمان اجرا می‌سازد تا مقدار ثابت شبیه
// راز در اسکنر رازها (gitleaks generic-api-key) ثبت نشود.
func idemKey(parts ...string) string { return strings.Join(parts, "-") }

// doJSONWithKey مثل doJSON ولی برای هر فراخوانی یک کلید Idempotency-Key یکتا
// می‌فرستد؛ مسیرهای POST اثرگذار مالی این هدر را الزامی می‌کنند.
func doJSONWithKey(t *testing.T, method, url string, body any) (*http.Response, map[string]any) {
	t.Helper()
	key := "test-" + t.Name() + "-" + strconv.FormatInt(testKeySeq.Add(1), 10)
	return doJSONHeaders(t, method, url, body, map[string]string{"Idempotency-Key": key})
}

// doJSONHeaders مثل doJSON ولی هدرهای اضافه (مثل Idempotency-Key) می‌فرستد.
func doJSONHeaders(t *testing.T, method, url string, body any, headers map[string]string) (*http.Response, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("cannot encode body: %v", err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("cannot create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

// API کالا: جزئیات، ویرایش، قیمت، کارتکس، جست‌وجو، ایمپورت CSV و حذف دسته‌بندی.
func TestProductDetailUpdateDeleteImportAPI(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodGet, f.srv.URL+"/api/products/"+f.productID+"/detail", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("product detail: status %d body %v", resp.StatusCode, body)
	}
	if body["sku"] != "SKU-API" {
		t.Fatalf("product detail sku = %v, want SKU-API", body["sku"])
	}

	resp, body = doJSON(t, http.MethodPatch, f.srv.URL+"/api/products/"+f.productID, map[string]any{
		"name": "کالای ویرایش‌شده", "minStock": 4, "reorderPoint": 6,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("product update: status %d body %v", resp.StatusCode, body)
	}
	if body["name"] != "کالای ویرایش‌شده" {
		t.Fatalf("product update name = %v", body["name"])
	}

	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/products/"+f.productID+"/prices", map[string]any{
		"amount": 95000, "priceType": "sale",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set price: status %d body %v", resp.StatusCode, body)
	}

	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/products/"+f.productID+"/movements", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cardex: status %d body %v", resp.StatusCode, body)
	}

	resp, rows := doJSONArray(t, f.srv.URL+"/api/products/search?q=SKU-API")
	if resp.StatusCode != http.StatusOK || len(rows) == 0 {
		t.Fatalf("search: status %d rows %d", resp.StatusCode, len(rows))
	}

	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/products/import", map[string]any{
		"csv": "sku,name,barcode,sale_price,min_stock,unit\nIMP-001,کالای ایمپورت,,95000,2,عدد\n",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import: status %d body %v", resp.StatusCode, body)
	}
	if created, _ := body["created"].(float64); created != 1 {
		t.Fatalf("import created = %v, want 1", body["created"])
	}

	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/categories", map[string]any{
		"code": "CAT-API", "name": "دسته تست",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create category: status %d body %v", resp.StatusCode, body)
	}
	catID, _ := body["id"].(string)
	if catID == "" {
		t.Fatalf("category id missing: %v", body)
	}
	resp, _ = doJSON(t, http.MethodDelete, f.srv.URL+"/api/categories/"+catID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete category: status %d", resp.StatusCode)
	}

	resp, _ = doJSON(t, http.MethodDelete, f.srv.URL+"/api/products/"+f.productID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete product: status %d", resp.StatusCode)
	}
}

// API انبارگردانی: فهرست، جزئیات، قطعی‌سازی و سند انتقال بین مکان‌ها.
func TestStocktakeListDetailAndTransferAPI(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/stocktakes", map[string]any{
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create stocktake: status %d body %v", resp.StatusCode, body)
	}
	header, _ := body["header"].(map[string]any)
	takeID, _ := header["id"].(string)

	resp, rows := doJSONArray(t, f.srv.URL+"/api/stocktakes")
	if resp.StatusCode != http.StatusOK || len(rows) == 0 {
		t.Fatalf("list stocktakes: status %d rows %d", resp.StatusCode, len(rows))
	}
	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/stocktakes/"+takeID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stocktake detail: status %d body %v", resp.StatusCode, body)
	}
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stocktakes/"+takeID+"/post", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post stocktake: status %d body %v", resp.StatusCode, body)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stock-transfers", map[string]any{
		"productId": f.productID, "fromLocationId": "loc-main", "toLocationId": "loc-quarantine",
		"quantity": 1, "financialDate": testsupport.FinancialDate, "reason": "انتقال تست",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("stock transfer: status %d body %v", resp.StatusCode, body)
	}
	if docNo, _ := body["documentNo"].(string); !strings.HasPrefix(docNo, "TR-") {
		t.Fatalf("transfer documentNo = %v, want TR- prefix", body["documentNo"])
	}
	if moved, _ := body["valueMoved"].(float64); moved != 80000 {
		t.Fatalf("transfer valueMoved = %v, want 80000", body["valueMoved"])
	}
}

// API سند اصلاحی دستی: هدر ایدمپوتنسی اجباری، ثبت متوازن، replay و رد نامتوازن.
func TestJournalEntryAPI(t *testing.T) {
	f := newFixture(t)
	payload := map[string]any{
		"financialDate": testsupport.FinancialDate,
		"description":   "سند اصلاحی تست",
		"lines": []map[string]any{
			{"accountCode": "5401", "debit": 1000},
			{"accountCode": "3001", "credit": 1000},
		},
	}
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/journal-entries", payload)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing idempotency key: status %d body %v", resp.StatusCode, body)
	}
	if body["code"] != "idempotency_key_required" {
		t.Fatalf("missing key code = %v", body["code"])
	}

	headers := map[string]string{"Idempotency-Key": "api-journal-1"}
	resp, body = doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/journal-entries", payload, headers)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("journal entry: status %d body %v", resp.StatusCode, body)
	}
	entryID, _ := body["entryId"].(string)
	if entryID == "" {
		t.Fatalf("journal entry id missing: %v", body)
	}
	if debit, _ := body["totalDebit"].(float64); debit != 1000 {
		t.Fatalf("journal entry totalDebit = %v, want 1000", body["totalDebit"])
	}
	// replay با همان کلید و همان محتوا: همان سند، بدون اثر دوم
	resp, body = doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/journal-entries", payload, headers)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("journal replay: status %d body %v", resp.StatusCode, body)
	}
	if replayID, _ := body["entryId"].(string); replayID != entryID {
		t.Fatalf("journal replay id = %s, want %s", replayID, entryID)
	}

	unbalanced := map[string]any{
		"financialDate": testsupport.FinancialDate,
		"lines": []map[string]any{
			{"accountCode": "5401", "debit": 1000},
			{"accountCode": "3001", "credit": 900},
		},
	}
	resp, _ = doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/journal-entries", unbalanced,
		map[string]string{"Idempotency-Key": "api-journal-2"})
	if resp.StatusCode < 400 {
		t.Fatalf("unbalanced journal must be rejected, status %d", resp.StatusCode)
	}
}

// API دوره مالی: فهرست، بستن و بازگشایی.
func TestPeriodsCloseReopenAPI(t *testing.T) {
	f := newFixture(t)

	// فروش نقدی تا مانده سود و زیانی برای بستن وجود داشته باشد
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate, "paidTotal": 100000, "cashAccountId": "cash-main",
		"items": []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sale draft: status %d body %v", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post sale: status %d body %v", resp.StatusCode, body)
	}

	resp, rows := doJSONArray(t, f.srv.URL+"/api/periods")
	if resp.StatusCode != http.StatusOK || len(rows) == 0 {
		t.Fatalf("list periods: status %d rows %d", resp.StatusCode, len(rows))
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/periods/"+testsupport.PeriodID+"/close", map[string]any{
		"reason": "بستن تست", "user": "tester",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("close period: status %d body %v", resp.StatusCode, body)
	}
	resp, rows = doJSONArray(t, f.srv.URL+"/api/periods")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list periods after close: status %d", resp.StatusCode)
	}
	closed := false
	for _, p := range rows {
		if p["id"] == testsupport.PeriodID && p["status"] == "closed" {
			closed = true
		}
	}
	if !closed {
		t.Fatalf("period not closed in list: %v", rows)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/periods/"+testsupport.PeriodID+"/reopen", map[string]any{
		"reason": "بازگشایی تست", "user": "tester",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("reopen period: status %d body %v", resp.StatusCode, body)
	}
}

// API چک: ثبت دریافتی/پرداختی، فهرست، سررسید، وصول، برگشت و تسویه.
func TestChequesAPI(t *testing.T) {
	f := newFixture(t)
	date := testsupport.FinancialDate

	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques", map[string]any{
		"direction": "received", "contactId": f.customerID, "amount": 50000,
		"dueDate": "2026-07-15", "financialDate": date, "chequeNo": "1001", "bankName": "ملت",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create received cheque: status %d body %v", resp.StatusCode, body)
	}
	chequeID, _ := body["id"].(string)
	if chequeID == "" {
		t.Fatalf("cheque id missing: %v", body)
	}

	resp, rows := doJSONArray(t, f.srv.URL+"/api/cheques")
	if resp.StatusCode != http.StatusOK || len(rows) == 0 {
		t.Fatalf("list cheques: status %d rows %d", resp.StatusCode, len(rows))
	}
	resp, rows = doJSONArray(t, f.srv.URL+"/api/cheques/upcoming?days=60")
	if resp.StatusCode != http.StatusOK || len(rows) == 0 {
		t.Fatalf("upcoming cheques: status %d rows %d", resp.StatusCode, len(rows))
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques/"+chequeID+"/collect", map[string]any{
		"cashAccountId": "cash-main",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("collect cheque: status %d body %v", resp.StatusCode, body)
	}
	if body["status"] != "collected" {
		t.Fatalf("collected cheque status = %v", body["status"])
	}

	// چک برگشتی
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques", map[string]any{
		"direction": "received", "contactId": f.customerID, "amount": 20000,
		"dueDate": "2026-07-16", "financialDate": date,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second cheque: status %d body %v", resp.StatusCode, body)
	}
	bounceID, _ := body["id"].(string)
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques/"+bounceID+"/bounce", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bounce cheque: status %d body %v", resp.StatusCode, body)
	}
	if body["status"] != "bounced" {
		t.Fatalf("bounced cheque status = %v", body["status"])
	}

	// چک پرداختی و تسویه
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques", map[string]any{
		"direction": "paid", "contactId": f.supplierID, "amount": 30000,
		"dueDate": "2026-07-20", "financialDate": date,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create paid cheque: status %d body %v", resp.StatusCode, body)
	}
	paidID, _ := body["id"].(string)
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cheques/"+paidID+"/settle", map[string]any{
		"cashAccountId": "cash-main",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settle cheque: status %d body %v", resp.StatusCode, body)
	}
	if body["status"] != "settled" {
		t.Fatalf("settled cheque status = %v", body["status"])
	}
}

// API حساب‌های صندوق/بانک: ساخت، ویرایش، تعدیل مانده، حذف و پرداخت.
func TestCashAccountsAndPaymentAPI(t *testing.T) {
	f := newFixture(t)
	date := testsupport.FinancialDate

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/cash/accounts", map[string]any{
		"name": "صندوق دوم", "accountType": "cash",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create cash account: status %d body %v", resp.StatusCode, body)
	}
	accID, _ := body["id"].(string)
	if accID == "" {
		t.Fatalf("cash account id missing: %v", body)
	}

	resp, body = doJSON(t, http.MethodPatch, f.srv.URL+"/api/cash/accounts/"+accID, map[string]any{
		"name": "صندوق دوم ویرایش", "accountType": "cash", "isActive": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update cash account: status %d body %v", resp.StatusCode, body)
	}
	if body["name"] != "صندوق دوم ویرایش" {
		t.Fatalf("updated account name = %v", body["name"])
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/accounts/"+accID+"/balance", map[string]any{
		"actualBalance": 1000, "reason": "تعدیل تست", "financialDate": date,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("adjust cash balance: status %d body %v", resp.StatusCode, body)
	}
	if bal, _ := body["balance"].(float64); bal != 1000 {
		t.Fatalf("adjusted balance = %v, want 1000", body["balance"])
	}
	// حساب دارای مانده حذف نمی‌شود
	resp, body = doJSON(t, http.MethodDelete, f.srv.URL+"/api/cash/accounts/"+accID, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("delete non-empty account: status %d body %v", resp.StatusCode, body)
	}
	// حساب بدون تراکنش حذف می‌شود
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/cash/accounts", map[string]any{
		"name": "صندوق موقت", "accountType": "pos",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create temp account: status %d body %v", resp.StatusCode, body)
	}
	tempID, _ := body["id"].(string)
	resp, _ = doJSON(t, http.MethodDelete, f.srv.URL+"/api/cash/accounts/"+tempID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete empty account: status %d", resp.StatusCode)
	}

	// پرداخت به تأمین‌کننده از حساب بانکی (اضافه‌برداشت مجاز) → پیش‌پرداخت
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/payments", map[string]any{
		"cashAccountId": "bank-main", "contactId": f.supplierID, "amount": 5000,
		"financialDate": date, "description": "پرداخت تست",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("payment: status %d body %v", resp.StatusCode, body)
	}
}

// API طرف حساب‌ها: جزئیات، ویرایش و حذف.
func TestContactsDetailUpdateDeleteAPI(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/contacts", map[string]any{
		"name": "مشتری تست API", "type": "individual", "roles": []string{"customer"}, "mobile": "09120000000",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create contact: status %d body %v", resp.StatusCode, body)
	}
	contactID, _ := body["id"].(string)
	if contactID == "" {
		t.Fatalf("contact id missing: %v", body)
	}

	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/contacts/"+contactID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("contact detail: status %d body %v", resp.StatusCode, body)
	}
	if body["name"] != "مشتری تست API" {
		t.Fatalf("contact detail name = %v", body["name"])
	}

	resp, body = doJSON(t, http.MethodPatch, f.srv.URL+"/api/contacts/"+contactID, map[string]any{
		"name": "مشتری ویرایش‌شده", "mobile": "09121111111",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update contact: status %d body %v", resp.StatusCode, body)
	}
	if body["name"] != "مشتری ویرایش‌شده" {
		t.Fatalf("updated contact name = %v", body["name"])
	}

	resp, _ = doJSON(t, http.MethodDelete, f.srv.URL+"/api/contacts/"+contactID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete contact: status %d", resp.StatusCode)
	}
}

// API گزارش‌های تکمیلی: پیشنهاد خرید، Z-Report، جریان نقدی و تاریخ انقضا.
func TestReportsExtraAPI(t *testing.T) {
	f := newFixture(t)
	date := testsupport.FinancialDate

	resp, rows := doJSONArray(t, f.srv.URL+"/api/reports/purchase-suggestions")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("purchase suggestions: status %d", resp.StatusCode)
	}
	_ = rows

	resp, body := doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/z-report?date="+date, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("z-report: status %d body %v", resp.StatusCode, body)
	}

	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/cash-flow?from=2026-01-01&to=2026-12-31", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cash-flow: status %d body %v", resp.StatusCode, body)
	}

	resp, rows = doJSONArray(t, f.srv.URL+"/api/reports/expiring")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expiring: status %d", resp.StatusCode)
	}
	_ = rows
}

// API ویرایش پیش‌نویس: افزودن/حذف قلم فروش، حذف پیش‌نویس فروش و خرید.
func TestSaleAndPurchaseDraftEditAPI(t *testing.T) {
	f := newFixture(t)
	date := testsupport.FinancialDate

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": date,
		"items":         []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 100000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sale draft: status %d body %v", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)

	resp, _ = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/items", map[string]any{
		"productId": f.productID, "quantity": 2, "unitPrice": 100000,
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("add sale item: status %d", resp.StatusCode)
	}
	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/sales/"+saleID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sale detail: status %d body %v", resp.StatusCode, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("sale draft items = %d, want 2", len(items))
	}
	first, _ := items[0].(map[string]any)
	itemID, _ := first["saleItemId"].(string)
	if itemID == "" {
		t.Fatalf("saleItemId missing in %v", first)
	}
	resp, _ = doJSON(t, http.MethodDelete, f.srv.URL+"/api/sales/"+saleID+"/items/"+itemID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("remove sale item: status %d", resp.StatusCode)
	}
	resp, _ = doJSON(t, http.MethodDelete, f.srv.URL+"/api/sales/"+saleID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete sale draft: status %d", resp.StatusCode)
	}

	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId": f.supplierID, "financialDate": date, "paidTotal": 0,
		"items": []map[string]any{{"productId": f.productID, "quantity": 1, "unitPrice": 50000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create purchase draft: status %d body %v", resp.StatusCode, body)
	}
	purchaseID, _ := body["purchaseId"].(string)
	resp, _ = doJSON(t, http.MethodDelete, f.srv.URL+"/api/purchases/"+purchaseID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete purchase draft: status %d", resp.StatusCode)
	}
}
