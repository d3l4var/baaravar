package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/identity"
	"github.com/d3l4var/baaravar/internal/partner"
)

// TestPartnerSurfaceMountedBehindApiServer: سطح /partner/v1 در Handler اصلی
// سرو می‌شود، توکن محلی /api به آن تحمیل نمی‌شود و احراز هویت شریک مستقل عمل می‌کند.
func TestPartnerSurfaceMountedBehindApiServer(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := identity.New(f.db).Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap identity: %v", err)
	}
	_, token, err := partner.New(f.db).IssueCredential(ctx, "khabavar", []string{"catalog:read", "price:read"})
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}

	localToken := "0123456789abcdef0123456789abcdef"
	srv := httptest.NewServer(api.New(f.db).WithToken(localToken).Handler())
	defer srv.Close()

	// 1) مسیر /api بدون توکن محلی همچنان 401 محلی می‌دهد
	resp, err := http.Get(srv.URL + "/api/products")
	if err != nil {
		t.Fatalf("GET /api/products: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("/api without token: expected 401, got %d", resp.StatusCode)
	}

	// 2) سطح شریک با توکن شریک حتی وقتی توکن محلی فعال است کار می‌کند
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/partner/v1/catalog/snapshots",
		strings.NewReader(`{"include_inactive":true}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", "mount-1")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("partner POST: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("partner POST: expected 201, got %d: %s", resp.StatusCode, string(body))
	}
	var page map[string]any
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if page["source_system"] != "baaravar" || page["include_inactive"] != true {
		t.Fatalf("unexpected page payload: %v", page)
	}
	if items, _ := page["items"].([]any); len(items) == 0 {
		t.Fatal("expected at least the fixture product unit in the snapshot")
	}

	// 3) بدون توکن شریک: پاسخ Problem از سطح شریک (نه پاسخ توکن محلی)
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/partner/v1/catalog/snapshots",
		strings.NewReader(`{"include_inactive":true}`))
	req.Header.Set("Idempotency-Key", "mount-2")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("partner POST without token: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("partner without token: expected 401, got %d", resp.StatusCode)
	}
	var problem map[string]any
	if err := json.Unmarshal(body, &problem); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	if problem["code"] != partner.CodeUnauthenticated || problem["trace_id"] == nil {
		t.Fatalf("expected partner problem details, got %v", problem)
	}
}
