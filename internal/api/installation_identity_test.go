package api_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/identity"
)

// T5 (بخش HTTP): API تنظیمات نه شناسهٔ نصب را برمی‌گرداند و نه اجازهٔ تغییرش
// را می‌دهد.
func TestSettingsAPIProtectsInstallationID(t *testing.T) {
	f := newFixture(t)

	res, err := identity.New(f.db).Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("bootstrap identity: %v", err)
	}

	// GET /api/settings نباید مقدار شناسه را در پاسخ داشته باشد.
	resp, err := http.Get(f.srv.URL + "/api/settings")
	if err != nil {
		t.Fatalf("GET settings: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read settings response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET settings: expected 200, got %d", resp.StatusCode)
	}
	if strings.Contains(string(body), res.ID) {
		t.Fatal("GET /api/settings leaked the installation identity value")
	}
	if strings.Contains(string(body), "installation_id") {
		t.Fatalf("GET /api/settings must not expose installation_id row: %s", string(body))
	}

	// PUT /api/settings برای شناسه باید رد شود.
	putResp, _ := doJSON(t, http.MethodPut, f.srv.URL+"/api/settings", map[string]any{
		"category": "general", "key": "installation_id",
		"value": "11111111-1111-4111-8111-111111111111",
	})
	if putResp.StatusCode == http.StatusOK {
		t.Fatal("PUT /api/settings must reject installation_id update")
	}
	if putResp.StatusCode < 400 || putResp.StatusCode >= 500 {
		t.Fatalf("PUT /api/settings: expected 4xx, got %d", putResp.StatusCode)
	}

	var stored string
	if err := f.db.QueryRow(
		`SELECT value FROM settings WHERE category = 'general' AND key = 'installation_id'`).Scan(&stored); err != nil {
		t.Fatalf("cannot read identity: %v", err)
	}
	if stored != res.ID {
		t.Fatalf("identity changed through HTTP API: %q -> %q", res.ID, stored)
	}
}
