package api_test

import (
	"net/http"
	"testing"
)

// REORDER-API-001: product create/detail/patch expose reorderPoint independently
// from minStock and reject negative values.
func TestProductReorderPointAPI(t *testing.T) {
	f := newFixture(t)

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/products", map[string]any{
		"sku": "SKU-ROP-API", "name": "کالای نقطه سفارش API",
		"baseUnitId": "unit-piece", "costMethod": "moving_average",
		"minStock": 3, "reorderPoint": 12, "salePrice": 1000,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create product: %d (%v)", resp.StatusCode, body)
	}
	id, _ := body["id"].(string)
	if id == "" {
		t.Fatalf("missing product id: %v", body)
	}

	resp, body = doJSON(t, http.MethodGet, f.srv.URL+"/api/products/"+id+"/detail", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detail: %d (%v)", resp.StatusCode, body)
	}
	if body["minStock"] != float64(3) || body["reorderPoint"] != float64(12) {
		t.Fatalf("detail min/reorder = %v/%v, want 3/12", body["minStock"], body["reorderPoint"])
	}

	resp, body = doJSON(t, http.MethodPatch, f.srv.URL+"/api/products/"+id, map[string]any{
		"reorderPoint": 20,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch: %d (%v)", resp.StatusCode, body)
	}
	if body["reorderPoint"] != float64(20) {
		t.Fatalf("patched reorderPoint = %v, want 20", body["reorderPoint"])
	}

	resp, body = doJSON(t, http.MethodPatch, f.srv.URL+"/api/products/"+id, map[string]any{
		"reorderPoint": -1,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("negative reorderPoint: expected 400, got %d (%v)", resp.StatusCode, body)
	}
}
