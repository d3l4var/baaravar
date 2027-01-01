package api_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
)

// postSaleKeyed نسخهٔ امنِ گوروتینِ فراخوانی قطعی‌سازی فروش است: به‌جای
// t.Fatalf (که از گوروتین غیر آزمون مجاز نیست) خطا را در نتیجه ثبت می‌کند.
func postSaleKeyed(f fixture, saleID, key string) (int, map[string]any, error) {
	req, err := http.NewRequest(http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Idempotency-Key", key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, nil
}

// API-096: درخواست‌های هم‌زمانِ تکراری با همان کلید ایدمپوتنسی — قرارداد
// P0-02: «درخواست هم‌زمان تکراری فقط یک اثر مالی». کارگران هم‌زمان همان
// کلید را روی همان فاکتور قطعی می‌کنند؛ فقط یک رویداد sale.posted و یک سند
// posted ساخته می‌شود، هیچ پاسخ 5xx وجود ندارد و حداقل یک درخواست 200
// می‌گیرد. (بازپخشِ عینِ پاسخ برنده در سناریوی هم‌زمان تعهد نمی‌شود:
// StoreResponse با INSERT OR IGNORE «اولین ذخیره» را نگه می‌دارد که می‌تواند
// پاسخ 4xx بازندهٔ گارد وضعیت باشد؛ ناوردا، اثر مالی است نه بدنهٔ پاسخ.)
func TestAPI096ConcurrentDuplicateSalePostCreatesSingleEffect(t *testing.T) {
	f := newFixture(t)
	saleID := createSaleDraftForTest(t, f)

	const workers = 8
	key := idemKey("api", "sale-post-concurrent", "1")

	type outcome struct {
		status int
		body   map[string]any
	}
	outcomes := make([]outcome, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			status, body, err := postSaleKeyed(f, saleID, key)
			if err != nil {
				status, body = -1, map[string]any{"error": err.Error()}
			}
			outcomes[i] = outcome{status: status, body: body}
		}(i)
	}
	close(start)
	wg.Wait()

	okCount := 0
	for i, o := range outcomes {
		if o.status < 0 {
			t.Fatalf("worker %d: transport failure: %v", i, o.body["error"])
		}
		if o.status >= http.StatusInternalServerError {
			t.Fatalf("worker %d: status %d (%v) — تکرار هم‌زمان نباید 5xx بدهد",
				i, o.status, o.body)
		}
		if o.status == http.StatusOK {
			okCount++
		}
	}
	if okCount == 0 {
		t.Fatalf("هیچ درخواستی قطعی‌سازی نشد: %+v", outcomes)
	}

	// ناوردا: فقط یک اثر مالی — دقیقاً یک رویداد فروش قطعی و یک سند posted.
	var events int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM business_events WHERE event_type = 'sale.posted'`).Scan(&events); err != nil {
		t.Fatalf("count sale.posted events: %v", err)
	}
	if events != 1 {
		t.Fatalf("sale.posted events = %d, want 1 — اثر مالی تکراری روی درخواست هم‌زمان", events)
	}
	// نشانهٔ قطعی‌شدن در شِما، business_event_id است (مایگریشن 0018 برای
	// پیش‌نویس آن را خالی می‌گذارد).
	var postedSales int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM sales WHERE business_event_id IS NOT NULL`).Scan(&postedSales); err != nil {
		t.Fatalf("count posted sales: %v", err)
	}
	if postedSales != 1 {
		t.Fatalf("posted sales = %d, want 1", postedSales)
	}

	// تکرار پس از قطعی‌سازی با همان کلید: پاسخ بدون 5xx (بازپخش یا خطای
	// قطعیِ ذخیره‌شدهٔ اولین اجرا) — بدون اثر جدید.
	resp, replay := doJSONHeaders(t, http.MethodPost, f.srv.URL+"/api/sales/"+saleID+"/post", nil,
		map[string]string{"Idempotency-Key": key})
	if resp.StatusCode >= http.StatusInternalServerError {
		t.Fatalf("post-replay: status %d (%v)", resp.StatusCode, replay)
	}
	var eventsAfter int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM business_events WHERE event_type = 'sale.posted'`).Scan(&eventsAfter); err != nil {
		t.Fatalf("recount sale.posted events: %v", err)
	}
	if eventsAfter != 1 {
		t.Fatalf("replay created another event: %d events", eventsAfter)
	}
}
