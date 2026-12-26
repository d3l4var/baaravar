package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/api"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/identity"
	"github.com/d3l4var/baaravar/internal/partner"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// TestPartnerLogsNeverContainTokenOrCursor: KEY-SEC-001 §7.2 log-capture evidence on the
// producer side — the HTTP request logger must log the path only and never the partner
// bearer token, the Authorization header value or a paging cursor from the query string.
func TestPartnerLogsNeverContainTokenOrCursor(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := identity.New(f.db).Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap identity: %v", err)
	}
	_, token, err := partner.New(f.db).IssueCredential(ctx, "khabavar", []string{"catalog:read", "price:read"})
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}
	// second product so page_size=1 produces a next_cursor
	_ = testsupport.CreateProduct(t, f.db, "SKU-LOG-2", "کالای دوم", costing.MethodMovingAverage)

	h := api.New(f.db).Handler()

	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	do := func(method, target, body string, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	rec, page := do(http.MethodPost, "/partner/v1/catalog/snapshots", `{"include_inactive":true,"page_size":1}`, map[string]string{
		"Authorization": "Bearer " + token, "Idempotency-Key": "log-1", "Content-Type": "application/json",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create snapshot: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	snapID, _ := page["snapshot_id"].(string)
	cursor, _ := page["next_cursor"].(string)
	if snapID == "" || cursor == "" {
		t.Fatalf("expected snapshot_id and next_cursor with page_size=1, got %v", page)
	}

	rec2, _ := do(http.MethodGet, "/partner/v1/catalog/snapshots/"+url.PathEscape(snapID)+"/pages?cursor="+url.QueryEscape(cursor), "", map[string]string{
		"Authorization": "Bearer " + token,
	})
	if rec2.Code != http.StatusOK {
		t.Fatalf("get page: expected 200, got %d", rec2.Code)
	}

	out := buf.String()
	if !strings.Contains(out, "POST /partner/v1/catalog/snapshots") || !strings.Contains(out, "GET /partner/v1/catalog/snapshots") {
		t.Fatalf("request logger did not record the partner calls: %q", out)
	}
	for _, secret := range []string{token, cursor, "Bearer", "Authorization", "pcred_"} {
		if strings.Contains(out, secret) {
			t.Fatalf("log output must not contain %q", secret)
		}
	}
	// the logged page request must not carry the query string at all
	if strings.Contains(out, "cursor=") {
		t.Fatalf("logged URL must not include the cursor query parameter: %q", out)
	}
}
