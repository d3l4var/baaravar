package api_test

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestLocalBrowserBoundaryRejectsDNSRebindingHost(t *testing.T) {
	db := testsupport.OpenDB(t)
	handler := api.New(db).WithLocalBrowserBoundary("", false).Handler()

	req := httptest.NewRequest(http.MethodGet, "http://attacker.example/api/health", nil)
	req.Host = "attacker.example"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unexpected Host must be rejected, got %d", rec.Code)
	}
}

func TestLocalBrowserBoundaryRejectsCrossOriginAndNonJSONMutations(t *testing.T) {
	db := testsupport.OpenDB(t)
	handler := api.New(db).WithLocalBrowserBoundary("", false).Handler()

	t.Run("cross origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/products", strings.NewReader("{}"))
		req.Host = "127.0.0.1"
		req.Header.Set("Origin", "http://attacker.example")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("cross-origin mutation must be rejected, got %d", rec.Code)
		}
	})

	t.Run("non JSON content type", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/products", strings.NewReader("{}"))
		req.Host = "127.0.0.1"
		req.Header.Set("Origin", "http://127.0.0.1")
		req.Header.Set("Content-Type", "text/plain")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("non-JSON mutation must be rejected, got %d", rec.Code)
		}
	})
}

func TestNetworkBoundaryRequiresTLSAndAllowsConfiguredHost(t *testing.T) {
	db := testsupport.OpenDB(t)
	handler := api.New(db).WithLocalBrowserBoundary("shop.example", true).Handler()

	plain := httptest.NewRequest(http.MethodGet, "http://shop.example/api/health", nil)
	plain.Host = "shop.example"
	plainRec := httptest.NewRecorder()
	handler.ServeHTTP(plainRec, plain)
	if plainRec.Code != http.StatusUpgradeRequired {
		t.Fatalf("network HTTP must be rejected, got %d", plainRec.Code)
	}

	secure := httptest.NewRequest(http.MethodGet, "https://shop.example/api/health", nil)
	secure.Host = "shop.example"
	secure.TLS = &tls.ConnectionState{}
	secureRec := httptest.NewRecorder()
	handler.ServeHTTP(secureRec, secure)
	if secureRec.Code != http.StatusOK {
		t.Fatalf("configured HTTPS host should reach API, got %d: %s", secureRec.Code, secureRec.Body.String())
	}
}
