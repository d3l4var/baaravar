package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// panic در هندلر باید پاسخ 500 جیسون بدهد، نه اتصال قطع‌شده.
func TestRecoverMiddlewareReturnsJSON500(t *testing.T) {
	panicking := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	handler := withRecover(panicking)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/boom", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct == "" {
		t.Fatal("panic response must have a content type")
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("panic response must be JSON: %v (%s)", err, rec.Body.String())
	}
	if payload["code"] != "internal_error" {
		t.Fatalf("unexpected error code: %v", payload["code"])
	}
}

// درخواست سالم نباید دستکاری شود.
func TestRecoverMiddlewarePassesThrough(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("ok"))
	})
	rec := httptest.NewRecorder()
	withRecover(ok).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusTeapot || rec.Body.String() != "ok" {
		t.Fatalf("middleware altered a healthy response: %d %q", rec.Code, rec.Body.String())
	}
}
