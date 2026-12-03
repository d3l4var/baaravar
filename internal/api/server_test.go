package api_test

import (
	"bytes"
	"context"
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

func newServer(t *testing.T) (*httptest.Server, string, string) {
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
	return srv, productID, customerID
}

func doJSON(t *testing.T, method, url string, body any) (*http.Response, map[string]any) {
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
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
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

	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/sales/"+saleID+"/post", nil)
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

	resp, body = doJSON(t, http.MethodPost, srv.URL+"/api/sales/does-not-exist/post", nil)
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
