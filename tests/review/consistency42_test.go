package review_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-105: در حالت توکن‌دار، /api/* بدون هدر Authorization رد می‌شود و
// با توکن درست پاسخ می‌دهد؛ فایل‌های ثابت باز می‌مانند تا صفحهٔ ورود بارگذاری شود.
func TestAPITokenGate(t *testing.T) {
	db := testsupport.OpenDB(t)
	h := api.New(db).WithToken("secret-token-1234567890").Handler()

	// بدون توکن → 401
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("without token status = %d, want 401", rec.Code)
	}

	// توکن غلط → 401
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("with wrong token status = %d, want 401", rec.Code)
	}

	// توکن درست → 200
	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Header.Set("Authorization", "Bearer secret-token-1234567890")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("with valid token status = %d, want 200", rec.Code)
	}

	// فایل ثابت (مسیر غیر API) نباید توکن بخواهد
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusUnauthorized {
		t.Fatal("static path must not require a token")
	}
}

// REVIEW-105b: بدون توکن (حالت محلی) هیچ محدودیتی نیست.
func TestAPIWithoutTokenIsOpen(t *testing.T) {
	db := testsupport.OpenDB(t)
	h := api.New(db).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("local mode status = %d, want 200", rec.Code)
	}
}
