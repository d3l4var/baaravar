package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

type fixture struct {
	srv        *httptest.Server
	db         *sql.DB
	productID  string
	customerID string
	supplierID string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := testsupport.OpenDB(t)
	productID := testsupport.CreateProduct(t, db, "SKU-API", "کالای API", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	// موجودی اولیه از مسیر سرویس خرید
	if _, err := purchasing.New(db).Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		t.Fatalf("cannot seed stock: %v", err)
	}

	srv := httptest.NewServer(api.New(db).Handler())
	t.Cleanup(srv.Close)
	return fixture{srv: srv, db: db, productID: productID, customerID: customerID, supplierID: supplierID}
}

func newServer(t *testing.T) (*httptest.Server, string, string) {
	t.Helper()
	f := newFixture(t)
	return f.srv, f.productID, f.customerID
}

func doJSON(t *testing.T, method, url string, body any) (*http.Response, map[string]any) {
	t.Helper()
	return doJSONWithHeaders(t, method, url, body, nil)
}

// doJSONWithKey درخواست مالی با هدر Idempotency-Key ارسال می‌کند.
func doJSONWithKey(t *testing.T, method, url, key string, body any) (*http.Response, map[string]any) {
	t.Helper()
	return doJSONWithHeaders(t, method, url, body, map[string]string{"Idempotency-Key": key})
}

func doJSONWithHeaders(t *testing.T, method, url string, body any, headers map[string]string) (*http.Response, map[string]any) {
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

// doJSONArray برای پاسخ‌هایی که آرایه جیسون برمی‌گردانند.
func doJSONArray(t *testing.T, url string) (*http.Response, []map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	var out []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("cannot decode array response: %v", err)
	}
	return resp, out
}

// API-001: سلامت سرویس
func TestHealthEndpoint(t *testing.T) {
	srv, _, _ := newServer(t)
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if body["status"] != "ok" {
		t.Fatalf("unexpected health payload: %v", body)
	}
}

// API-002: چرخه فروش از طریق API (پیش‌نویس → قطعی → گزارش)
func TestSaleDraftAndPostViaAPI(t *testing.T) {
	srv, productID, _ := newServer(t)

	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     200000,
		"items": []map[string]any{{
			"productId": productID, "quantity": 2, "unitPrice": 100000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	if saleID == "" {
		t.Fatalf("saleId missing: %v", body)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, srv.URL+"/api/sales/"+saleID+"/post", "api-post-1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on post, got %d (%v)", resp.StatusCode, body)
	}
	if body["total"].(float64) != 200000 {
		t.Fatalf("unexpected total: %v", body["total"])
	}

	resp, body = doJSON(t, http.MethodGet, srv.URL+"/api/reports/pnl?from=2026-01-01&to=2026-12-31", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on pnl, got %d", resp.StatusCode)
	}
	if body["revenue"].(float64) != 200000 {
		t.Fatalf("expected revenue 200000, got %v", body["revenue"])
	}
}

// API-003: خطاهای دامنه به کد وضعیت درست نگاشت می‌شوند
func TestAPIErrorMapping(t *testing.T) {
	srv, _, _ := newServer(t)

	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/products/0000000000000", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown barcode, got %d (%v)", resp.StatusCode, body)
	}

	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"items":         []map[string]any{},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty items, got %d (%v)", resp.StatusCode, body)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, srv.URL+"/api/sales/does-not-exist/post", "api-post-missing-1", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown sale, got %d (%v)", resp.StatusCode, body)
	}
}

// API-005: سرو فایل‌های رابط کاربری با بازگشت SPA
func TestStaticFrontendServing(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>baaravar</html>"), 0o644); err != nil {
		t.Fatalf("cannot write index: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatalf("cannot create assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatalf("cannot write asset: %v", err)
	}

	srv := httptest.NewServer(api.New(db).WithWebDir(dir).Handler())
	t.Cleanup(srv.Close)

	for _, tc := range []struct{ path, want string }{
		{"/", "baaravar"},
		{"/assets/app.js", "console.log"},
		{"/sales", "baaravar"}, // بازگشت SPA
	} {
		resp, err := http.Get(srv.URL + tc.path)
		if err != nil {
			t.Fatalf("request %s failed: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", tc.path, resp.StatusCode)
		}
		if !strings.Contains(string(body), tc.want) {
			t.Fatalf("%s: expected body to contain %q, got %q", tc.path, tc.want, string(body))
		}
	}

	// API همچنان در دسترس است
	resp, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatalf("health request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected API 200, got %d", resp.StatusCode)
	}
}

// API-004: تراز آزمایشی از طریق API متوازن است
func TestTrialBalanceEndpoint(t *testing.T) {
	srv, _, _ := newServer(t)
	resp, body := doJSON(t, http.MethodGet, srv.URL+"/api/reports/trial-balance", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if body["balanced"] != true {
		t.Fatalf("expected balanced trial balance, got %v", body)
	}
}

// API-006: چرخه کامل از طریق HTTP — خرید، فروش، برگشت
func TestFullCycleViaAPI(t *testing.T) {
	f := newFixture(t)

	// خرید: پیش‌نویس + قطعی
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":    f.supplierID,
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 10, "unitPrice": 80000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("purchase draft: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	purchaseID, _ := body["purchaseId"].(string)
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/post", "api-post-2", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("purchase post: expected 200, got %d (%v)", resp.StatusCode, body)
	}

	// فروش: پیش‌نویس + قطعی
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     300000,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 3, "unitPrice": 100000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("sale draft: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-3", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post: expected 200, got %d (%v)", resp.StatusCode, body)
	}

	var saleItemID string
	if err := f.db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, saleID).Scan(&saleItemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	// برگشت یک قلم
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/returns", "api-return-1", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"saleItemId": saleItemID, "quantity": 1, "qualityStatus": "sellable",
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("return: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	if body["returnTotal"].(float64) != 100000 {
		t.Fatalf("expected return total 100000, got %v", body["returnTotal"])
	}

	// موجودی: ۱۰ (موجودی اولیه fixture) + ۱۰ (خرید API) − ۳ (فروش) + ۱ (برگشت) = ۱۸
	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/stock", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stock: expected 200, got %d", resp.StatusCode)
	}
	_ = body

	var qty int64
	if err := f.db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 18 {
		t.Fatalf("expected stock 18, got %d", qty)
	}

	// سود و زیان: درآمد ۳۰۰٬۰۰۰ − برگشت ۱۰۰٬۰۰۰، بهای ۲۴۰٬۰۰۰ − ۸۰٬۰۰۰
	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/pnl", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pnl: expected 200, got %d", resp.StatusCode)
	}
	if body["revenue"].(float64) != 300000 || body["salesReturns"].(float64) != 100000 {
		t.Fatalf("unexpected pnl: %v", body)
	}
	if body["grossProfit"].(float64) != 40000 {
		t.Fatalf("expected gross profit 40000, got %v", body["grossProfit"])
	}
}

// API-007: تلاش برای خروج از پوشه رابط کاربری نباید فایل بیرونی برگرداند.
func TestStaticPathTraversalBlocked(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>safe</html>"), 0o644); err != nil {
		t.Fatalf("cannot write index: %v", err)
	}
	srv := httptest.NewServer(api.New(db).WithWebDir(dir).Handler())
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
	if err != nil {
		t.Fatalf("cannot create request: %v", err)
	}
	// مسیر خام با تلاش خروج از پوشه
	req.URL.Path = "/../../etc/passwd"
	req.URL.RawPath = "/..%2f..%2fetc%2fpasswd"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "root:") {
		t.Fatalf("path traversal leaked a system file: %q", string(body))
	}
}

// API-008: فهرست طرف حساب‌ها و مانده مالی
func TestContactsEndpoints(t *testing.T) {
	f := newFixture(t)

	resp, _ := doJSON(t, http.MethodGet, f.srv.URL+"/api/contacts?role=supplier", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("contacts: expected 200, got %d", resp.StatusCode)
	}

	// فروش نسیه → مطالبه برای مشتری
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"customerId":    f.customerID,
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 2, "unitPrice": 100000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("sale draft: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-4", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post: expected 200, got %d (%v)", resp.StatusCode, body)
	}

	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/contacts/"+f.customerID+"/balance", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("balance: expected 200, got %d (%v)", resp.StatusCode, body)
	}
	if body["receivable"].(float64) != 200000 {
		t.Fatalf("expected receivable 200000, got %v", body["receivable"])
	}
	if body["net"].(float64) != 200000 {
		t.Fatalf("expected net 200000, got %v", body["net"])
	}

	// طرف حساب ناموجود → 404
	resp, _ = doJSON(t, http.MethodGet, f.srv.URL+"/api/contacts/nope/balance", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown contact, got %d", resp.StatusCode)
	}
}

// API-009: فهرست/ایجاد کالا، واحدها و صندوق‌ها
func TestProductAndCashEndpoints(t *testing.T) {
	f := newFixture(t)

	resp, units := doJSONArray(t, f.srv.URL+"/api/units")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("units: expected 200, got %d", resp.StatusCode)
	}
	if len(units) == 0 {
		t.Fatal("expected a non-empty unit list")
	}

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-API-9", "name": "کالای آزمون", "baseUnitId": "unit-piece",
		"costMethod": "fifo", "minStock": 2, "salePrice": 150000,
		"barcode": "6260109999993", "barcodeType": "ean13",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	if body["sku"] != "SKU-API-9" {
		t.Fatalf("unexpected product payload: %v", body)
	}

	// SKU تکراری → 409
	resp, _ = doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-API-9", "name": "تکراری", "baseUnitId": "unit-piece",
		"costMethod": "fifo", "minStock": 0, "salePrice": 0,
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate SKU: expected 409, got %d", resp.StatusCode)
	}

	resp, list := doJSONArray(t, f.srv.URL+"/api/products")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("product list: expected 200, got %d", resp.StatusCode)
	}
	if len(list) < 2 {
		t.Fatalf("expected at least 2 products, got %d", len(list))
	}

	resp, accounts := doJSONArray(t, f.srv.URL+"/api/cash/accounts")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cash accounts: expected 200, got %d", resp.StatusCode)
	}
	if len(accounts) == 0 {
		t.Fatal("expected cash accounts")
	}
	if _, has := accounts[0]["balance"]; !has {
		t.Fatalf("cash account must expose balance: %v", accounts[0])
	}
}

// API-010: تنظیمات — خواندن، به‌روزرسانی و اعتبارسنجی نوع مقدار
func TestSettingsEndpoints(t *testing.T) {
	f := newFixture(t)

	resp, settings := doJSONArray(t, f.srv.URL+"/api/settings")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings: expected 200, got %d", resp.StatusCode)
	}
	if len(settings) == 0 {
		t.Fatal("expected seeded settings")
	}

	resp, body := doJSON(t, http.MethodPut, f.srv.URL+"/api/settings", map[string]any{
		"category": "ui", "key": "calendar", "value": "gregorian",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update setting: expected 200, got %d (%v)", resp.StatusCode, body)
	}

	var stored string
	if err := f.db.QueryRow(`SELECT value FROM settings WHERE category = 'ui' AND key = 'calendar'`).
		Scan(&stored); err != nil {
		t.Fatalf("cannot read setting: %v", err)
	}
	if stored != "gregorian" {
		t.Fatalf("expected stored value gregorian, got %s", stored)
	}

	// مقدار غیرعددی برای تنظیم int باید رد شود
	resp, _ = doJSON(t, http.MethodPut, f.srv.URL+"/api/settings", map[string]any{
		"category": "backup", "key": "interval_hours", "value": "بسیار زیاد",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid int setting: expected 400, got %d", resp.StatusCode)
	}

	// تنظیم ناموجود → 404
	resp, _ = doJSON(t, http.MethodPut, f.srv.URL+"/api/settings", map[string]any{
		"category": "ui", "key": "nope", "value": "x",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown setting: expected 404, got %d", resp.StatusCode)
	}
}

// API-011: تغییر قیمت کالا — قیمت جدید در فهرست دیده می‌شود و قیمت قبلی بسته می‌شود.
func TestProductPriceUpdate(t *testing.T) {
	f := newFixture(t)

	resp, list := doJSONArray(t, f.srv.URL+"/api/products")
	if resp.StatusCode != http.StatusOK || len(list) == 0 {
		t.Fatalf("product list failed: %d", resp.StatusCode)
	}
	var target map[string]any
	for _, p := range list {
		if p["id"] == f.productID {
			target = p
		}
	}
	if target == nil {
		t.Fatal("seeded product missing from list")
	}
	unitRowID, _ := target["baseUnitRowId"].(string)
	if unitRowID == "" {
		t.Fatal("product list must expose baseUnitRowId for price updates")
	}

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/products/"+f.productID+"/prices",
		map[string]any{"unitRowId": unitRowID, "priceType": "sale", "amount": 123000})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set price: expected 200, got %d (%v)", resp.StatusCode, body)
	}

	resp, list = doJSONArray(t, f.srv.URL+"/api/products")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("product list failed: %d", resp.StatusCode)
	}
	for _, p := range list {
		if p["id"] == f.productID {
			if p["salePrice"].(float64) != 123000 {
				t.Fatalf("expected new sale price 123000, got %v", p["salePrice"])
			}
		}
	}

	var openPrices int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM product_prices WHERE product_id = ? AND price_type = 'sale' AND valid_until IS NULL`,
		f.productID).Scan(&openPrices); err != nil {
		t.Fatalf("cannot count open prices: %v", err)
	}
	if openPrices != 1 {
		t.Fatalf("exactly one open sale price expected, got %d", openPrices)
	}

	// قیمت منفی رد می‌شود
	resp, _ = doJSON(t, http.MethodPost, f.srv.URL+"/api/products/"+f.productID+"/prices",
		map[string]any{"unitRowId": unitRowID, "priceType": "sale", "amount": -5})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("negative price: expected 400, got %d", resp.StatusCode)
	}
}

// API-012: فهرست اسناد فروش با جست‌وجو و فیلتر پیش‌نویس
func TestListSalesEndpoint(t *testing.T) {
	f := newFixture(t)

	// یک فروش قطعی
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     100000,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 1, "unitPrice": 100000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("sale draft: %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-5", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post: %d (%v)", resp.StatusCode, body)
	}

	// یک پیش‌نویس
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     50000,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 1, "unitPrice": 50000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("draft: %d (%v)", resp.StatusCode, body)
	}

	resp, list := doJSONArray(t, f.srv.URL+"/api/sales")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sales list: expected 200, got %d", resp.StatusCode)
	}
	if len(list) != 1 {
		t.Fatalf("expected only posted sales by default, got %d", len(list))
	}
	if list[0]["status"] != "posted" || list[0]["total"].(float64) != 100000 {
		t.Fatalf("unexpected sale row: %v", list[0])
	}
	if list[0]["financialDate"] != testsupport.FinancialDate {
		t.Fatalf("unexpected financial date: %v", list[0]["financialDate"])
	}

	resp, list = doJSONArray(t, f.srv.URL+"/api/sales?drafts=1")
	if resp.StatusCode != http.StatusOK || len(list) != 2 {
		t.Fatalf("expected 2 rows with drafts, got %d", len(list))
	}

	// جست‌وجو بر اساس شماره سند
	docNo, _ := list[0]["documentNo"].(string)
	resp, list = doJSONArray(t, f.srv.URL+"/api/sales?drafts=1&q="+docNo)
	if resp.StatusCode != http.StatusOK || len(list) != 1 {
		t.Fatalf("search by document number failed: %d rows", len(list))
	}

	// بازه بیرون از تاریخ سند
	resp, list = doJSONArray(t, f.srv.URL+"/api/sales?from=2030-01-01&to=2030-12-31")
	if resp.StatusCode != http.StatusOK || len(list) != 0 {
		t.Fatalf("expected no rows outside range, got %d", len(list))
	}
}

// API-013: جزئیات سند فروش و گزارش فروش روزانه
func TestSaleDetailAndDailySales(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     200000,
		"items": []map[string]any{
			{"productId": f.productID, "quantity": 2, "unitPrice": 100000},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("sale draft: %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-6", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post: %d (%v)", resp.StatusCode, body)
	}

	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/sales/"+saleID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sale detail: expected 200, got %d (%v)", resp.StatusCode, body)
	}
	sale, _ := body["sale"].(map[string]any)
	if sale == nil || sale["documentNo"] == "" {
		t.Fatalf("detail must include sale header: %v", body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	item := items[0].(map[string]any)
	if item["quantity"].(float64) != 2 || item["lineTotal"].(float64) != 200000 {
		t.Fatalf("unexpected item: %v", item)
	}
	if item["productName"] == "" || item["unitName"] == "" {
		t.Fatalf("item must carry snapshots: %v", item)
	}

	resp, _ = doJSON(t, http.MethodGet, f.srv.URL+"/api/sales/nope", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown sale: expected 404, got %d", resp.StatusCode)
	}

	resp, daily := doJSONArray(t, f.srv.URL+"/api/reports/daily-sales")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("daily sales: expected 200, got %d", resp.StatusCode)
	}
	if len(daily) == 0 {
		t.Fatal("expected at least one daily sales row")
	}
	if daily[0]["total"].(float64) < 200000 {
		t.Fatalf("daily total must include the sale, got %v", daily[0]["total"])
	}
}

// API-014: ورودی نامعتبر نباید ۵۰۰ یا پاسخ نامفهوم بدهد.
func TestInvalidRequestsReturnClientErrors(t *testing.T) {
	f := newFixture(t)

	// جیسون ناقص
	req, err := http.NewRequest(http.MethodPost, f.srv.URL+"/api/sales/drafts",
		bytes.NewBufferString(`{"financialDate": `))
	if err != nil {
		t.Fatalf("cannot build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed JSON: expected 400, got %d (%s)", resp.StatusCode, body)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("error response must be JSON, got %q", resp.Header.Get("Content-Type"))
	}

	// فیلد ناشناخته
	resp, payload := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     1000,
		"unknownField":  "x",
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 1, "unitPrice": 1000,
		}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field: expected 400, got %d (%v)", resp.StatusCode, payload)
	}

	// بدنه خالی برای درخواستی که داده لازم دارد
	resp, _ = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty body: expected 400, got %d", resp.StatusCode)
	}

	// متد نادرست روی مسیر موجود
	req, err = http.NewRequest(http.MethodDelete, f.srv.URL+"/api/reports/pnl", nil)
	if err != nil {
		t.Fatalf("cannot build request: %v", err)
	}
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong method: expected 405/404, got %d", resp.StatusCode)
	}

	// مبلغ صفر در فروش
	resp, payload = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     0,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 1, "unitPrice": 0,
		}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("zero price: expected 400, got %d (%v)", resp.StatusCode, payload)
	}
}

// API-015: فهرست و جزئیات اسناد خرید
func TestPurchaseListAndDetail(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":    f.supplierID,
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 4, "unitPrice": 70000,
		}},
		"paidTotal": 100000,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("purchase draft: %d (%v)", resp.StatusCode, body)
	}
	purchaseID, _ := body["purchaseId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/post", "api-post-7", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("purchase post: %d (%v)", resp.StatusCode, body)
	}

	resp, list := doJSONArray(t, f.srv.URL+"/api/purchases")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("purchase list: expected 200, got %d", resp.StatusCode)
	}
	if len(list) < 2 {
		t.Fatalf("expected seeded + new purchase, got %d", len(list))
	}
	var found map[string]any
	for _, p := range list {
		if p["purchaseId"] == purchaseID {
			found = p
		}
	}
	if found == nil {
		t.Fatal("new purchase missing from list")
	}
	if found["total"].(float64) != 280000 || found["paid"].(float64) != 100000 {
		t.Fatalf("unexpected purchase totals: %v", found)
	}
	if found["supplierName"] == "" {
		t.Fatalf("purchase list must include supplier name: %v", found)
	}

	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/purchases/"+purchaseID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("purchase detail: expected 200, got %d", resp.StatusCode)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 purchase item, got %d", len(items))
	}
	item := items[0].(map[string]any)
	if item["quantity"].(float64) != 4 || item["unitPrice"].(float64) != 70000 {
		t.Fatalf("unexpected purchase item: %v", item)
	}

	resp, _ = doJSON(t, http.MethodGet, f.srv.URL+"/api/purchases/nope", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown purchase: expected 404, got %d", resp.StatusCode)
	}
}

// API-016: ایجاد طرف حساب با نقش‌ها و اعتبارسنجی ورودی
func TestCreateContactEndpoint(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/contacts", map[string]any{
		"name": "فروشگاه همکار", "type": "organization",
		"roles": []string{"customer", "supplier"}, "phone": "02112345678",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create contact: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	id, _ := body["id"].(string)
	if id == "" {
		t.Fatalf("created contact must have id: %v", body)
	}
	roles, _ := body["roles"].([]any)
	if len(roles) != 2 {
		t.Fatalf("expected 2 roles, got %v", body["roles"])
	}

	// در فهرست مشتریان دیده می‌شود
	resp, customers := doJSONArray(t, f.srv.URL+"/api/contacts?role=customer")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("contacts: %d", resp.StatusCode)
	}
	found := false
	for _, c := range customers {
		if c["id"] == id {
			found = true
		}
	}
	if !found {
		t.Fatal("new contact missing from customer list")
	}

	// ورودی نامعتبر
	cases := []map[string]any{
		{"name": "", "roles": []string{"customer"}},
		{"name": "بی‌نقش", "roles": []string{}},
		{"name": "نقش بد", "roles": []string{"owner"}},
		{"name": "نوع بد", "type": "robot", "roles": []string{"customer"}},
	}
	for _, c := range cases {
		resp, payload := doJSON(t, http.MethodPost, f.srv.URL+"/api/contacts", c)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("invalid contact %v: expected 400, got %d (%v)", c, resp.StatusCode, payload)
		}
	}

	// نقش‌ها در پایگاه‌داده ثبت شده‌اند
	var roleCount int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM contact_roles WHERE contact_id = ?`, id).Scan(&roleCount); err != nil {
		t.Fatalf("cannot count roles: %v", err)
	}
	if roleCount != 2 {
		t.Fatalf("expected 2 persisted roles, got %d", roleCount)
	}
}

// API-017: فهرست‌های خالی باید [] برگردانند، نه null.
// null باعث می‌شد کلاینت روی .length بشکند و صفحه سفید شود (BUG-039).
func TestEmptyListsSerializeAsArrays(t *testing.T) {
	f := newFixture(t)

	endpoints := []string{
		"/api/reports/low-stock",
		"/api/contacts?role=employee",
		"/api/sales?from=2030-01-01&to=2030-12-31",
		"/api/purchases?from=2030-01-01&to=2030-12-31",
		"/api/reports/daily-sales?from=2030-01-01&to=2030-12-31",
	}
	for _, path := range endpoints {
		resp, err := http.Get(f.srv.URL + path)
		if err != nil {
			t.Fatalf("%s: request failed: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d (%s)", path, resp.StatusCode, body)
		}
		trimmed := strings.TrimSpace(string(body))
		if trimmed == "null" {
			t.Fatalf("%s: empty list must serialize as [], got null", path)
		}
		if !strings.HasPrefix(trimmed, "[") {
			t.Fatalf("%s: expected JSON array, got %s", path, trimmed)
		}
	}
}

// API-018: انتقال بین حساب‌ها و تسویه کارت‌خوان
func TestTransferAndPOSSettlement(t *testing.T) {
	f := newFixture(t)

	// دریافت ۱۰۰٬۰۰۰ در صندوق نقدی
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-transfer-receipt-1", map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 100000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d (%v)", resp.StatusCode, body)
	}

	// انتقال ۴۰٬۰۰۰ به بانک
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/transfers", "api-transfer-move-1", map[string]any{
		"fromAccountId": "cash-main", "toAccountId": "bank-main", "amount": 40000,
		"financialDate": testsupport.FinancialDate, "description": "واریز به بانک",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("transfer: %d (%v)", resp.StatusCode, body)
	}

	balances := func() map[string]float64 {
		_, accounts := doJSONArray(t, f.srv.URL+"/api/cash/accounts")
		out := map[string]float64{}
		for _, a := range accounts {
			out[a["id"].(string)] = a["balance"].(float64)
		}
		return out
	}
	bal := balances()
	if bal["cash-main"] != 60000 || bal["bank-main"] != 40000 {
		t.Fatalf("unexpected balances after transfer: %v", bal)
	}

	// دریافت ۵۰٬۰۰۰ روی کارت‌خوان و تسویه ۴۵٬۰۰۰ با کارمزد ۵٬۰۰۰
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-transfer-receipt-2", map[string]any{
		"cashAccountId": "pos-main", "contactId": f.customerID, "amount": 50000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("pos receipt: %d (%v)", resp.StatusCode, body)
	}
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/pos-settlements", "api-pos-settle-1", map[string]any{
		"posAccountId": "pos-main", "bankAccountId": "bank-main", "amount": 45000, "fee": 5000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("pos settlement: %d (%v)", resp.StatusCode, body)
	}

	bal = balances()
	if bal["pos-main"] != 0 {
		t.Fatalf("pos account must be zero after settlement, got %v", bal["pos-main"])
	}
	if bal["bank-main"] != 85000 {
		t.Fatalf("bank must be 85000 after settlement, got %v", bal["bank-main"])
	}

	// کارمزد در حساب ۵۲۰۱ ثبت شده است
	var fee int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE account_code = '5201'`).
		Scan(&fee); err != nil {
		t.Fatalf("cannot read bank fee: %v", err)
	}
	if fee != 5000 {
		t.Fatalf("expected bank fee 5000 in account 5201, got %d", fee)
	}

	// انتقال به همان حساب رد می‌شود
	resp, _ = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/transfers", "api-transfer-invalid-1", map[string]any{
		"fromAccountId": "cash-main", "toAccountId": "cash-main", "amount": 1000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("same-account transfer: expected 400, got %d", resp.StatusCode)
	}
}

// API-019: فهرست و ساخت پشتیبان از طریق API
func TestBackupEndpoints(t *testing.T) {
	db := testsupport.OpenDB(t)
	dir := t.TempDir()
	srv := httptest.NewServer(api.New(db).WithBackupDir(dir).Handler())
	t.Cleanup(srv.Close)

	resp, list := doJSONArray(t, srv.URL+"/api/backup")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("backup list: expected 200, got %d", resp.StatusCode)
	}
	if len(list) != 0 {
		t.Fatalf("expected no backups initially, got %d", len(list))
	}

	resp, body := doJSON(t, http.MethodPost, srv.URL+"/api/backup", nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create backup: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	if body["integrityOk"] != true {
		t.Fatalf("backup must be healthy: %v", body)
	}
	if body["migrations"].(float64) == 0 {
		t.Fatalf("backup must record migrations: %v", body)
	}

	resp, list = doJSONArray(t, srv.URL+"/api/backup")
	if resp.StatusCode != http.StatusOK || len(list) != 1 {
		t.Fatalf("expected 1 backup after create, got %d", len(list))
	}
}

// API-020: برگشت به تأمین‌کننده از مسیر API
func TestPurchaseReturnEndpoint(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":    f.supplierID,
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 5, "unitPrice": 60000,
		}},
		"paidTotal": 0,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("purchase draft: %d (%v)", resp.StatusCode, body)
	}
	purchaseID, _ := body["purchaseId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/post", "api-post-8", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("purchase post: %d (%v)", resp.StatusCode, body)
	}

	var itemID string
	if err := f.db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchaseID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/returns", "api-return-2", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"purchaseItemId": itemID, "quantity": 2,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("purchase return: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	if body["returnTotal"].(float64) != 120000 {
		t.Fatalf("expected return total 120000, got %v", body["returnTotal"])
	}
	if body["documentNo"] == "" {
		t.Fatalf("return must have a document number: %v", body)
	}

	// موجودی پس از برگشت: ۱۰ (اولیه) + ۵ − ۲ = ۱۳
	var qty int64
	if err := f.db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ?`, f.productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 13 {
		t.Fatalf("expected stock 13, got %d", qty)
	}

	// برگشت بیش از باقی‌مانده → 409/400
	resp, _ = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/returns", "api-return-3", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"purchaseItemId": itemID, "quantity": 9,
		}},
	})
	if resp.StatusCode == http.StatusCreated {
		t.Fatal("over-return must not be accepted")
	}
}

// API-021: واحدهای کالا و فروش بر حسب واحد غیرپایه از مسیر HTTP
func TestProductUnitsAndNonBaseSale(t *testing.T) {
	f := newFixture(t)

	// کالا با واحد پایه گرم و بسته ۹۰۰ گرمی
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-API-21", "name": "شکر فله", "baseUnitId": "unit-gram",
		"costMethod": "moving_average", "minStock": 0, "salePrice": 200,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d (%v)", resp.StatusCode, body)
	}
	bulkID, _ := body["id"].(string)
	baseRow, _ := body["unitRowId"].(string)

	// افزودن واحد بسته از طریق پایگاه‌داده (API افزودن واحد خارج از این دور است)
	var pkgRowID string
	if err := f.db.QueryRow(
		`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator,
		                            factor_denominator, is_active, created_at)
		 VALUES ('pu-test-21', ?, 'unit-piece', 0, 900, 1, 1, 0) RETURNING id`, bulkID).
		Scan(&pkgRowID); err != nil {
		t.Fatalf("cannot insert package unit: %v", err)
	}
	if _, err := f.db.Exec(
		`INSERT INTO product_prices (id, product_id, product_unit_id, price_type, amount,
		                             valid_from, created_at)
		 VALUES ('pp-test-21', ?, ?, 'sale', 150000, 0, 0)`, bulkID, pkgRowID); err != nil {
		t.Fatalf("cannot insert package price: %v", err)
	}

	resp, units := doJSONArray(t, f.srv.URL+"/api/products/"+bulkID+"/units")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("units: expected 200, got %d", resp.StatusCode)
	}
	if len(units) != 2 {
		t.Fatalf("expected 2 units, got %d", len(units))
	}
	if units[0]["isBase"] != true {
		t.Fatalf("base unit must come first: %v", units[0])
	}

	// خرید ۵٬۰۰۰ گرم
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/purchases/drafts", map[string]any{
		"supplierId":    f.supplierID,
		"financialDate": testsupport.FinancialDate,
		"items": []map[string]any{{
			"productId": bulkID, "unitRowId": baseRow, "quantity": 5000, "unitPrice": 100,
		}},
		"paidTotal": 500000,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("purchase: %d (%v)", resp.StatusCode, body)
	}
	purchaseID, _ := body["purchaseId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/purchases/"+purchaseID+"/post", "api-post-9", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("purchase post: %d (%v)", resp.StatusCode, body)
	}

	// فروش ۲ بسته ۹۰۰ گرمی
	resp, body = doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     300000,
		"items": []map[string]any{{
			"productId": bulkID, "unitRowId": pkgRowID, "quantity": 2, "unitPrice": 150000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("sale draft: %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-10", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post: %d (%v)", resp.StatusCode, body)
	}
	if body["total"].(float64) != 300000 || body["cost"].(float64) != 180000 {
		t.Fatalf("unexpected sale result: %v", body)
	}

	// موجودی پایه: ۵٬۰۰۰ − ۱٬۸۰۰ = ۳٬۲۰۰
	var qty int64
	if err := f.db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ?`, bulkID).
		Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 3200 {
		t.Fatalf("expected 3200 base units, got %d", qty)
	}
}

// API-022: گزارش فروش خالص به تفکیک کالا
func TestProductSalesReport(t *testing.T) {
	f := newFixture(t)

	// فروش ۲ عدد به ۱۰۰٬۰۰۰ (بهای هر عدد ۸۰٬۰۰۰ از موجودی اولیه)
	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     200000,
		"items": []map[string]any{{
			"productId": f.productID, "quantity": 2, "unitPrice": 100000,
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("sale draft: %d (%v)", resp.StatusCode, body)
	}
	saleID, _ := body["saleId"].(string)
	if resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-11", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("sale post: %d (%v)", resp.StatusCode, body)
	}

	resp, rows := doJSONArray(t, f.srv.URL+"/api/reports/product-sales")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("product sales: expected 200, got %d", resp.StatusCode)
	}
	if len(rows) == 0 {
		t.Fatal("expected at least one product row")
	}
	row := rows[0]
	if row["productId"] != f.productID {
		t.Fatalf("unexpected product row: %v", row)
	}
	if row["quantitySold"].(float64) != 2 {
		t.Fatalf("expected quantity 2, got %v", row["quantitySold"])
	}
	if row["revenue"].(float64) != 200000 {
		t.Fatalf("expected revenue 200000, got %v", row["revenue"])
	}
	// بهای تمام‌شده از موجودی اولیه fixture (۱۰ عدد × ۸۰٬۰۰۰)
	if row["cogs"].(float64) != 160000 {
		t.Fatalf("expected cogs 160000, got %v", row["cogs"])
	}
	if row["grossProfit"].(float64) != 40000 {
		t.Fatalf("expected gross profit 40000, got %v", row["grossProfit"])
	}
	if row["returns"].(float64) != 0 {
		t.Fatalf("expected no returns, got %v", row["returns"])
	}
}

// API-023: ثبت هزینه و اثر آن بر صندوق و سود و زیان
func TestExpenseEndpoints(t *testing.T) {
	f := newFixture(t)

	// تأمین نقدینگی صندوق با یک دریافت
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/cash/receipts", "api-expense-receipt-1", map[string]any{
		"cashAccountId": "cash-main", "contactId": f.customerID, "amount": 200000,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("receipt: %d (%v)", resp.StatusCode, body)
	}

	resp, accounts := doJSONArray(t, f.srv.URL+"/api/cash/accounts")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cash accounts: %d", resp.StatusCode)
	}
	var cashBalance float64
	for _, a := range accounts {
		if a["id"] == "cash-main" {
			cashBalance = a["balance"].(float64)
		}
	}
	if cashBalance < 100000 {
		t.Fatalf("expected funded cash box, got %v", cashBalance)
	}

	resp, list := doJSONArray(t, f.srv.URL+"/api/expense-accounts")
	if resp.StatusCode != http.StatusOK || len(list) == 0 {
		t.Fatalf("expense accounts: %d (%d rows)", resp.StatusCode, len(list))
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/expenses", "api-expense-create-1", map[string]any{
		"expenseAccountCode": "5101",
		"cashAccountId":      "cash-main",
		"amount":             50000,
		"financialDate":      testsupport.FinancialDate,
		"description":        "اجاره مغازه",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create expense: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	if body["documentNo"] == "" {
		t.Fatalf("expense must have a document number: %v", body)
	}

	// صندوق ۵۰٬۰۰۰ کم شده است
	_, accounts = doJSONArray(t, f.srv.URL+"/api/cash/accounts")
	for _, a := range accounts {
		if a["id"] == "cash-main" {
			if a["balance"].(float64) != cashBalance-50000 {
				t.Fatalf("expected cash %v, got %v", cashBalance-50000, a["balance"])
			}
		}
	}

	// در سود و زیان به‌عنوان هزینه عملیاتی دیده می‌شود
	resp, pnl := doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/pnl", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pnl: %d", resp.StatusCode)
	}
	if pnl["operatingExpenses"].(float64) < 50000 {
		t.Fatalf("expected operating expenses >= 50000, got %v", pnl["operatingExpenses"])
	}
	expectedNet := pnl["grossProfit"].(float64) - pnl["operatingExpenses"].(float64)
	if pnl["netProfit"].(float64) != expectedNet {
		t.Fatalf("net profit must equal gross - operating: %v vs %v", pnl["netProfit"], expectedNet)
	}

	// فهرست هزینه‌ها
	resp, rows := doJSONArray(t, f.srv.URL+"/api/expenses")
	if resp.StatusCode != http.StatusOK || len(rows) != 1 {
		t.Fatalf("expected 1 expense, got %d", len(rows))
	}

	// مبلغ بیش از موجودی صندوق → رد
	resp, _ = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/expenses", "api-expense-too-large-1", map[string]any{
		"expenseAccountCode": "5101",
		"cashAccountId":      "cash-main",
		"amount":             999999999,
		"financialDate":      testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expense exceeding cash: expected 400, got %d", resp.StatusCode)
	}

	// حساب غیرهزینه (مثلاً صندوق ۱۱۰۱) → رد
	resp, _ = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/expenses", "api-expense-non-expense-1", map[string]any{
		"expenseAccountCode": "1101",
		"cashAccountId":      "cash-main",
		"amount":             1000,
		"financialDate":      testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-expense account: expected 400, got %d", resp.StatusCode)
	}
}

// API-024: ترازنامه متوازن و گردش کالا
func TestBalanceSheetAndCardex(t *testing.T) {
	f := newFixture(t)

	resp, bs := doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/balance-sheet", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("balance sheet: %d (%v)", resp.StatusCode, bs)
	}
	if bs["balanced"] != true {
		t.Fatalf("balance sheet must be balanced: %v", bs)
	}
	assets := bs["totalAssets"].(float64)
	liabilities := bs["totalLiabilities"].(float64)
	equity := bs["totalEquity"].(float64)
	profit := bs["currentProfit"].(float64)
	if assets != liabilities+equity+profit {
		t.Fatalf("assets %v != liabilities %v + equity %v + profit %v",
			assets, liabilities, equity, profit)
	}
	if assets <= 0 {
		t.Fatalf("assets must be positive, got %v", assets)
	}

	// فروش ۴ عدد تا گردش کالا دو سطر داشته باشد
	resp, sale := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"customerId":    f.customerID,
		"financialDate": testsupport.FinancialDate,
		"paidTotal":     480000,
		"items": []map[string]any{
			{"productId": f.productID, "quantity": 4, "unitPrice": 120000},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed sale draft: %d (%v)", resp.StatusCode, sale)
	}
	saleID, _ := sale["saleId"].(string)
	resp, posted := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-12", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post sale: %d (%v)", resp.StatusCode, posted)
	}

	// گردش کالا: خرید ۱۰ و فروش ۴ → مانده ۶
	resp, cardex := doJSON(t, http.MethodGet,
		f.srv.URL+"/api/products/"+f.productID+"/movements", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cardex: %d (%v)", resp.StatusCode, cardex)
	}
	if cardex["closingQty"].(float64) != 6 {
		t.Fatalf("expected closing qty 6, got %v", cardex["closingQty"])
	}
	lines := cardex["lines"].([]any)
	if len(lines) != 2 {
		t.Fatalf("expected 2 movements (purchase + sale), got %d", len(lines))
	}
	first := lines[0].(map[string]any)
	second := lines[1].(map[string]any)
	if first["quantity"].(float64) != 10 || first["runningBalance"].(float64) != 10 {
		t.Fatalf("first movement must be +10 with running 10: %v", first)
	}
	if second["quantity"].(float64) != -4 || second["runningBalance"].(float64) != 6 {
		t.Fatalf("second movement must be -4 with running 6: %v", second)
	}
	if second["documentNo"] == "" {
		t.Fatalf("movement must carry the sale document number: %v", second)
	}

	// کالای ناموجود → 404
	resp, _ = doJSON(t, http.MethodGet, f.srv.URL+"/api/products/prd-missing/movements", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing product cardex: expected 404, got %d", resp.StatusCode)
	}
}

// API-025: موجودی اولیه و تعدیل انبار
func TestStockAdjustmentEndpoints(t *testing.T) {
	f := newFixture(t)

	// موجودی اولیه ۲۰ عدد با بهای ۷۰٬۰۰۰
	resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stock-adjustments", "api-adj-opening-1", map[string]any{
		"kind":          "opening",
		"productId":     f.productID,
		"quantity":      20,
		"unitCost":      70000,
		"financialDate": testsupport.FinancialDate,
		"reason":        "موجودی اولیه انبار",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("opening adjustment: %d (%v)", resp.StatusCode, body)
	}
	if body["value"].(float64) != 1400000 {
		t.Fatalf("opening value must be 1400000, got %v", body["value"])
	}

	// موجودی از ۱۰ (خرید fixture) به ۳۰ رسیده است
	_, cardex := doJSON(t, http.MethodGet, f.srv.URL+"/api/products/"+f.productID+"/movements", nil)
	if cardex["closingQty"].(float64) != 30 {
		t.Fatalf("expected closing 30, got %v", cardex["closingQty"])
	}

	// ضایعات ۲ عدد → مانده ۲۸
	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stock-adjustments", "api-adj-damage-1", map[string]any{
		"kind":          "damage",
		"productId":     f.productID,
		"quantity":      2,
		"financialDate": testsupport.FinancialDate,
		"reason":        "شکستگی",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("damage adjustment: %d (%v)", resp.StatusCode, body)
	}
	if body["value"].(float64) <= 0 {
		t.Fatalf("damage must be valued by the costing engine, got %v", body["value"])
	}
	_, cardex = doJSON(t, http.MethodGet, f.srv.URL+"/api/products/"+f.productID+"/movements", nil)
	if cardex["closingQty"].(float64) != 28 {
		t.Fatalf("expected closing 28 after damage, got %v", cardex["closingQty"])
	}

	// ترازنامه پس از تعدیل‌ها متوازن است
	_, bs := doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/balance-sheet", nil)
	if bs["balanced"] != true {
		t.Fatalf("balance sheet must stay balanced: %v", bs)
	}

	// فهرست تعدیل‌ها
	resp, rows := doJSONArray(t, f.srv.URL+"/api/stock-adjustments")
	if resp.StatusCode != http.StatusOK || len(rows) != 2 {
		t.Fatalf("expected 2 adjustments, got %d", len(rows))
	}

	// ورود بدون بهای واحد → رد
	resp, _ = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stock-adjustments", "api-adj-no-cost-1", map[string]any{
		"kind": "in", "productId": f.productID, "quantity": 1,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("inbound without unit cost: expected 400, got %d", resp.StatusCode)
	}

	// مقدار صفر → رد
	resp, _ = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stock-adjustments", "api-adj-zero-1", map[string]any{
		"kind": "damage", "productId": f.productID, "quantity": 0,
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("zero quantity: expected 400, got %d", resp.StatusCode)
	}
}

// API-026: دسته‌بندی کالا و فیلتر فهرست
func TestCategoryEndpoints(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/categories", map[string]any{
		"code": "CAT-01", "name": "لبنیات",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create category: %d (%v)", resp.StatusCode, body)
	}
	categoryID, _ := body["id"].(string)
	if categoryID == "" {
		t.Fatalf("category id missing: %v", body)
	}

	// کد تکراری → رد
	resp, _ = doJSON(t, http.MethodPost, f.srv.URL+"/api/categories", map[string]any{
		"code": "CAT-01", "name": "دیگری",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("duplicate category code: expected 400, got %d", resp.StatusCode)
	}

	// کالای جدید با دسته
	resp, product := doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-CAT-1", "name": "ماست", "baseUnitId": "unit-kg",
		"costMethod": "moving_average", "categoryId": categoryID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product with category: %d (%v)", resp.StatusCode, product)
	}

	// فیلتر فهرست کالا با دسته
	resp, filtered := doJSONArray(t, f.srv.URL+"/api/products?categoryId="+categoryID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("filtered products: %d", resp.StatusCode)
	}
	if len(filtered) != 1 {
		t.Fatalf("expected 1 product in category, got %d", len(filtered))
	}
	if filtered[0]["categoryName"] != "لبنیات" {
		t.Fatalf("category name missing: %v", filtered[0])
	}

	// فهرست دسته‌ها با شمارش کالا
	resp, cats := doJSONArray(t, f.srv.URL+"/api/categories")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list categories: %d", resp.StatusCode)
	}
	var found bool
	for _, c := range cats {
		if c["id"] == categoryID {
			found = true
			if c["productCount"].(float64) != 1 {
				t.Fatalf("expected 1 product in category count, got %v", c["productCount"])
			}
		}
	}
	if !found {
		t.Fatal("created category must appear in the list")
	}
}

// API-027: دفتر کل ریز یک حساب
func TestAccountLedgerEndpoint(t *testing.T) {
	f := newFixture(t)

	resp, accounts := doJSONArray(t, f.srv.URL+"/api/accounts")
	if resp.StatusCode != http.StatusOK || len(accounts) == 0 {
		t.Fatalf("accounts: %d (%d rows)", resp.StatusCode, len(accounts))
	}

	// حساب ۱۳۰۱ باید یک سطر خرید (بدهکار ۸۰۰٬۰۰۰) داشته باشد
	resp, ledger := doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/ledger?account=1301", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ledger: %d (%v)", resp.StatusCode, ledger)
	}
	if ledger["closingBalance"].(float64) != 800000 {
		t.Fatalf("expected closing 800000, got %v", ledger["closingBalance"])
	}
	lines := ledger["lines"].([]any)
	if len(lines) != 1 {
		t.Fatalf("expected 1 ledger line, got %d", len(lines))
	}
	line := lines[0].(map[string]any)
	if line["debit"].(float64) != 800000 || line["balance"].(float64) != 800000 {
		t.Fatalf("ledger line wrong: %v", line)
	}
	if line["documentNo"] == "" {
		t.Fatalf("ledger line must carry a document number: %v", line)
	}

	// حساب ناموجود → 404
	resp, _ = doJSON(t, http.MethodGet, f.srv.URL+"/api/reports/ledger?account=9999", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing account ledger: expected 404, got %d", resp.StatusCode)
	}
}

// API-028: پیشنهاد تأمین‌کننده هنگام کمبود موجودی (PRD §4.4)
func TestLowStockSuggestsSupplier(t *testing.T) {
	f := newFixture(t)

	// تأمین‌کننده با شماره تماس
	resp, supplier := doJSON(t, http.MethodPost, f.srv.URL+"/api/contacts", map[string]any{
		"name": "پخش البرز", "type": "organization", "roles": []string{"supplier"},
		"phone": "02133445566",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create supplier: %d (%v)", resp.StatusCode, supplier)
	}
	supplierID, _ := supplier["id"].(string)

	// کالای جدید با حداقل موجودی ۵ و تأمین‌کننده پیش‌فرض
	resp, product := doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-LOW-1", "name": "کالای کم‌موجود", "baseUnitId": "unit-kg",
		"costMethod": "moving_average", "minStock": 5, "defaultSupplierId": supplierID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d (%v)", resp.StatusCode, product)
	}

	resp, low := doJSONArray(t, f.srv.URL+"/api/reports/low-stock")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("low stock: %d", resp.StatusCode)
	}
	var found bool
	for _, row := range low {
		if row["sku"] == "SKU-LOW-1" {
			found = true
			if row["supplierName"] != "پخش البرز" {
				t.Fatalf("expected supplier name, got %v", row["supplierName"])
			}
			if row["supplierPhone"] != "02133445566" {
				t.Fatalf("expected supplier phone, got %v", row["supplierPhone"])
			}
		}
	}
	if !found {
		t.Fatalf("product below minimum must appear in low stock report: %v", low)
	}
}

// API-029: گزارش سود به تفکیک دسته و مقایسه ماهانه
func TestProfitByCategoryAndMonthlySales(t *testing.T) {
	f := newFixture(t)

	// دسته و کالا در آن دسته
	resp, cat := doJSON(t, http.MethodPost, f.srv.URL+"/api/categories", map[string]any{
		"code": "CAT-RPT", "name": "نوشیدنی",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create category: %d (%v)", resp.StatusCode, cat)
	}
	categoryID, _ := cat["id"].(string)

	resp, product := doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-RPT-1", "name": "نوشابه", "baseUnitId": "unit-kg",
		"costMethod": "moving_average", "categoryId": categoryID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d (%v)", resp.StatusCode, product)
	}
	productID, _ := product["id"].(string)

	// خرید ۱۰ @ ۵۰٬۰۰۰ و فروش ۴ @ ۸۰٬۰۰۰
	if _, err := purchasing.New(f.db).Post(context.Background(), purchasing.PurchaseRequest{
		SupplierID: f.supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 50000}},
		PaidTotal: 500000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	resp, sale := doJSON(t, http.MethodPost, f.srv.URL+"/api/sales/drafts", map[string]any{
		"customerId": f.customerID, "financialDate": testsupport.FinancialDate, "paidTotal": 320000,
		"items": []map[string]any{{"productId": productID, "quantity": 4, "unitPrice": 80000}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("sale draft: %d (%v)", resp.StatusCode, sale)
	}
	saleID, _ := sale["saleId"].(string)
	if resp, body := doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", "api-post-13", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("post sale: %d (%v)", resp.StatusCode, body)
	}

	resp, rows := doJSONArray(t, f.srv.URL+"/api/reports/profit-by-category")
	if resp.StatusCode != http.StatusOK || len(rows) == 0 {
		t.Fatalf("profit by category: %d (%d rows)", resp.StatusCode, len(rows))
	}
	var drink map[string]any
	for _, r := range rows {
		if r["categoryName"] == "نوشیدنی" {
			drink = r
		}
	}
	if drink == nil {
		t.Fatalf("category row missing: %v", rows)
	}
	if drink["revenue"].(float64) != 320000 {
		t.Fatalf("expected revenue 320000, got %v", drink["revenue"])
	}
	if drink["cogs"].(float64) != 200000 {
		t.Fatalf("expected cogs 200000, got %v", drink["cogs"])
	}
	if drink["grossProfit"].(float64) != 120000 {
		t.Fatalf("expected profit 120000, got %v", drink["grossProfit"])
	}

	resp, months := doJSONArray(t, f.srv.URL+"/api/reports/monthly-sales")
	if resp.StatusCode != http.StatusOK || len(months) == 0 {
		t.Fatalf("monthly sales: %d (%d rows)", resp.StatusCode, len(months))
	}
	if months[0]["key"] == "" || months[0]["label"] == "" {
		t.Fatalf("month key/label missing: %v", months[0])
	}
	if months[0]["revenue"].(float64) != 320000 {
		t.Fatalf("expected monthly revenue 320000, got %v", months[0]["revenue"])
	}
}

// API-030: اعلان کمبود موجودی — همگام‌سازی، فهرست و کنار گذاشتن
func TestLowStockAlertEndpoints(t *testing.T) {
	f := newFixture(t)

	// کالای زیر حداقل
	resp, product := doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-ALERT-1", "name": "کالای هشدار", "baseUnitId": "unit-kg",
		"costMethod": "moving_average", "minStock": 50,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d (%v)", resp.StatusCode, product)
	}

	resp, sync := doJSON(t, http.MethodPost, f.srv.URL+"/api/alerts/low-stock/sync", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sync: %d (%v)", resp.StatusCode, sync)
	}
	if sync["created"].(float64) < 1 {
		t.Fatalf("expected at least one created alert: %v", sync)
	}

	resp, list := doJSONArray(t, f.srv.URL+"/api/alerts/low-stock")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: %d", resp.StatusCode)
	}
	var alertID string
	for _, a := range list {
		if a["sku"] == "SKU-ALERT-1" {
			alertID, _ = a["id"].(string)
		}
	}
	if alertID == "" {
		t.Fatalf("alert for SKU-ALERT-1 missing: %v", list)
	}

	resp, _ = doJSON(t, http.MethodPost, f.srv.URL+"/api/alerts/"+alertID+"/dismiss", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dismiss: %d", resp.StatusCode)
	}
	_, list = doJSONArray(t, f.srv.URL+"/api/alerts/low-stock")
	for _, a := range list {
		if a["id"] == alertID {
			t.Fatal("dismissed alert must not appear in active list")
		}
	}
}
