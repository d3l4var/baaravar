package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// API انبارگردانی مکان‌محور: پاسخ Detail مکان هر سطر را برمی‌گرداند، payload
// قدیمی بدون locationId روی loc-main اعمال می‌شود و locationId صریح سطر قرنطینه
// را به‌روز می‌کند (ADR-005 قلم ۶).
func TestStocktakeLocationAwareAPI(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	// فروش نسیه ۲ و برگشت معیوب ۱ → main = 8، quarantine = 1
	sale, err := sales.New(f.db).Post(ctx, sales.SaleRequest{
		CustomerID: f.customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: f.productID, Quantity: 2, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("sale: %v", err)
	}
	var saleItemID string
	if err := f.db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&saleItemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	if _, err := sales.New(f.db).Return(ctx, sales.ReturnRequest{
		SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "defective"}},
	}); err != nil {
		t.Fatalf("defective return: %v", err)
	}

	resp, body := doJSON(t, http.MethodPost, f.srv.URL+"/api/stocktakes", map[string]any{
		"financialDate": testsupport.FinancialDate,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create stocktake: status %d body %v", resp.StatusCode, body)
	}
	header, _ := body["header"].(map[string]any)
	takeID, _ := header["id"].(string)
	if takeID == "" {
		t.Fatalf("missing stocktake id in %v", body)
	}

	items, _ := body["items"].([]any)
	byLoc := map[string]map[string]any{}
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it["productId"] != f.productID {
			continue
		}
		loc, _ := it["locationId"].(string)
		byLoc[loc] = it
	}
	if byLoc["loc-main"] == nil || byLoc["loc-quarantine"] == nil {
		t.Fatalf("expected both location rows, got %v", items)
	}
	if byLoc["loc-main"]["expectedQty"].(float64) != 8 || byLoc["loc-quarantine"]["expectedQty"].(float64) != 1 {
		t.Fatalf("expected by location = main %v quarantine %v, want 8/1",
			byLoc["loc-main"]["expectedQty"], byLoc["loc-quarantine"]["expectedQty"])
	}
	if byLoc["loc-quarantine"]["locationName"] == "" {
		t.Fatalf("locationName missing: %v", byLoc["loc-quarantine"])
	}

	// payload قدیمی (بدون locationId) روی loc-main اعمال می‌شود
	resp, body = doJSON(t, http.MethodPut, f.srv.URL+"/api/stocktakes/"+takeID+"/items", map[string]any{
		"productId": f.productID, "counted": 7,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legacy count update: status %d body %v", resp.StatusCode, body)
	}
	// locationId صریح قرنطینه
	resp, body = doJSON(t, http.MethodPut, f.srv.URL+"/api/stocktakes/"+takeID+"/items", map[string]any{
		"productId": f.productID, "locationId": "loc-quarantine", "counted": 0,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("quarantine count update: status %d body %v", resp.StatusCode, body)
	}
	items, _ = body["items"].([]any)
	for _, raw := range items {
		it, _ := raw.(map[string]any)
		if it["productId"] != f.productID {
			continue
		}
		switch it["locationId"] {
		case "loc-main":
			if it["countedQty"].(float64) != 7 || it["difference"].(float64) != -1 {
				t.Fatalf("main row after count = %v", it)
			}
		case "loc-quarantine":
			if it["countedQty"].(float64) != 0 || it["difference"].(float64) != -1 {
				t.Fatalf("quarantine row after count = %v", it)
			}
		}
	}

	resp, body = doJSONWithKey(t, http.MethodPost, f.srv.URL+"/api/stocktakes/"+takeID+"/post", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post stocktake: status %d body %v", resp.StatusCode, body)
	}
	var mainQty, quarantineQty int64
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements
		WHERE product_id = ? AND stock_location_id = 'loc-main'`, f.productID).Scan(&mainQty); err != nil {
		t.Fatalf("read main qty: %v", err)
	}
	if err := f.db.QueryRow(`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements
		WHERE product_id = ? AND stock_location_id = 'loc-quarantine'`, f.productID).Scan(&quarantineQty); err != nil {
		t.Fatalf("read quarantine qty: %v", err)
	}
	if mainQty != 7 || quarantineQty != 0 {
		t.Fatalf("after post main=%d quarantine=%d, want 7/0", mainQty, quarantineQty)
	}
	testsupport.AssertInvariants(t, f.db)
}
