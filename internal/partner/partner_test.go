package partner_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/identity"
	"github.com/d3l4var/baaravar/internal/partner"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type harness struct {
	t     *testing.T
	db    *sql.DB
	svc   *partner.Service
	srv   *httptest.Server
	clk   *clock
	cred  partner.Credential
	token string
	idID  string
}

var baseTime = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := testsupport.OpenDB(t)
	clk := &clock{t: baseTime}
	svc := partner.New(db).WithClock(clk.Now)

	res, err := identity.New(db).Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("bootstrap identity: %v", err)
	}
	cred, token, err := svc.IssueCredential(context.Background(), "khabavar", []string{"catalog:read", "price:read"})
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, db: db, svc: svc, srv: srv, clk: clk, cred: cred, token: token, idID: res.ID}
}

// ---------- seed helpers ----------

func addProduct(t *testing.T, db *sql.DB, id, sku, name string, active bool) {
	t.Helper()
	now := baseTime.Add(-2 * time.Hour).UnixMilli()
	act := 0
	if active {
		act = 1
	}
	if _, err := db.Exec(
		`INSERT INTO products (id, sku, name, base_unit_id, cost_method, min_stock, is_active, is_service, created_at, updated_at)
		 VALUES (?, ?, ?, 'unit-piece', 'moving_average', 0, ?, 0, ?, ?)`,
		id, sku, name, act, now, now); err != nil {
		t.Fatalf("seed product %s: %v", id, err)
	}
}

func addUnitRow(t *testing.T, db *sql.DB, puID, productID, unitID string, isBase bool, num, den int64, sellPrice *int64, active bool) {
	t.Helper()
	base := 0
	if isBase {
		base = 1
	}
	act := 0
	if active {
		act = 1
	}
	now := baseTime.Add(-2 * time.Hour).UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator, factor_denominator, sell_price, is_active, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		puID, productID, unitID, base, num, den, sellPrice, act, now); err != nil {
		t.Fatalf("seed product unit %s: %v", puID, err)
	}
}

func addSalePrice(t *testing.T, db *sql.DB, productID, puID string, amount int64, from time.Time, until *time.Time) {
	t.Helper()
	var untilMS any
	if until != nil {
		untilMS = until.UnixMilli()
	}
	if _, err := db.Exec(
		`INSERT INTO product_prices (id, product_id, product_unit_id, price_type, amount, valid_from, valid_until, created_at)
		 VALUES (?, ?, ?, 'sale', ?, ?, ?, ?)`,
		"pp-"+productID+"-"+puID+"-"+from.Format("150405.000000000"), productID, puID, amount, from.UnixMilli(), untilMS, baseTime.UnixMilli()); err != nil {
		t.Fatalf("seed price: %v", err)
	}
}

// seedCatalog چهار قلم می‌سازد: prd-a با دو واحد (یکی قیمت product_prices و
// دیگری sell_price قدیمی)، prd-b بدون قیمت (unpriced) و prd-c غیرفعال با sku خالی.
func seedCatalog(t *testing.T, db *sql.DB) {
	t.Helper()
	addProduct(t, db, "prd-a", "SKU-A", "کالای الف", true)
	addUnitRow(t, db, "pu-a1", "prd-a", "unit-piece", true, 1, 1, nil, true)
	addUnitRow(t, db, "pu-a2", "prd-a", "unit-kg", false, 12, 1, int64Ptr(99000), true)
	addSalePrice(t, db, "prd-a", "pu-a1", 125000, baseTime.Add(-time.Hour), nil)

	addProduct(t, db, "prd-b", "SKU-B", "کالای بدون قیمت", true)
	addUnitRow(t, db, "pu-b1", "prd-b", "unit-piece", true, 1, 1, nil, true)

	addProduct(t, db, "prd-c", "", "کالای غیرفعال", false)
	addUnitRow(t, db, "pu-c1", "prd-c", "unit-piece", true, 1, 1, nil, true)
	addSalePrice(t, db, "prd-c", "pu-c1", 500, baseTime.Add(-time.Hour), nil)
}

func int64Ptr(v int64) *int64 { return &v }

// fixtureToken توکن آزمون را در زمان اجرا می‌سازد (بدون مقدار ثابت شبیه راز در سورس).
func fixtureToken(label string) string {
	sum := sha256.Sum256([]byte("baaravar-partner-test-" + label))
	return "pcred_" + hex.EncodeToString(sum[:16])
}

// ---------- HTTP helpers ----------

func (h *harness) request(method, path, token string, body string, headers map[string]string) (*http.Response, []byte) {
	h.t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, rdr)
	if err != nil {
		h.t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("read body: %v", err)
	}
	return resp, data
}

func (h *harness) createSnapshot(pageSize int, idemKey string) (*http.Response, []byte) {
	h.t.Helper()
	body := `{"include_inactive":true`
	if pageSize > 0 {
		body += `,"page_size":` + itoa(pageSize)
	}
	body += `}`
	return h.request(http.MethodPost, "/partner/v1/catalog/snapshots", h.token, body,
		map[string]string{"Idempotency-Key": idemKey})
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func decodePage(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("cannot decode page: %v (%s)", err, string(data))
	}
	return m
}

func decodeProblem(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("cannot decode problem: %v (%s)", err, string(data))
	}
	return m
}

func assertProblemCode(t *testing.T, resp *http.Response, data []byte, wantStatus int, wantCode string) map[string]any {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("expected status %d, got %d: %s", wantStatus, resp.StatusCode, string(data))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("expected application/problem+json, got %q", ct)
	}
	p := decodeProblem(t, data)
	if p["code"] != wantCode {
		t.Fatalf("expected code %q, got %v", wantCode, p["code"])
	}
	for _, f := range []string{"type", "title", "status", "code", "trace_id", "retryable"} {
		if _, ok := p[f]; !ok {
			t.Fatalf("problem missing field %q: %v", f, p)
		}
	}
	return p
}

// ---------- tests ----------

func TestUnauthenticatedAndScope(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)

	resp, data := h.request(http.MethodPost, "/partner/v1/catalog/snapshots", "", `{"include_inactive":true}`,
		map[string]string{"Idempotency-Key": "k1"})
	assertProblemCode(t, resp, data, 401, partner.CodeUnauthenticated)
	if resp.Header.Get("WWW-Authenticate") == "" {
		t.Fatal("401 must carry WWW-Authenticate")
	}

	resp, data = h.request(http.MethodPost, "/partner/v1/catalog/snapshots", fixtureToken("wrong"), `{"include_inactive":true}`,
		map[string]string{"Idempotency-Key": "k1"})
	assertProblemCode(t, resp, data, 401, partner.CodeUnauthenticated)

	// اعتبارنامهٔ بدون scope قیمت → 403
	_, limited, err := h.svc.IssueCredential(context.Background(), "khabavar", []string{"catalog:read"})
	if err != nil {
		t.Fatalf("issue limited credential: %v", err)
	}
	resp, data = h.request(http.MethodPost, "/partner/v1/catalog/snapshots", limited, `{"include_inactive":true}`,
		map[string]string{"Idempotency-Key": "k2"})
	assertProblemCode(t, resp, data, 403, partner.CodeInsufficientScope)

	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/snap-00000000000000000000000000000000/pages", limited, "",
		nil)
	if resp.StatusCode != 403 {
		t.Fatalf("GET with limited scope: expected 403, got %d (%s)", resp.StatusCode, string(data))
	}
}

func TestSnapshotCreateHappyPathAndPagination(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)

	resp, data := h.createSnapshot(2, "idem-1")
	if resp.StatusCode != 201 {
		t.Fatalf("create snapshot: expected 201, got %d: %s", resp.StatusCode, string(data))
	}
	if got := resp.Header.Get("Idempotency-Replayed"); got != "false" {
		t.Fatalf("expected Idempotency-Replayed=false, got %q", got)
	}
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "/partner/v1/catalog/snapshots/") {
		t.Fatalf("missing Location header: %q", loc)
	}
	page1 := decodePage(t, data)
	if page1["contract_version"] != "1.0" || page1["source_system"] != "baaravar" {
		t.Fatalf("unexpected constants: %v", page1)
	}
	if page1["source_instance_id"] != h.idID {
		t.Fatalf("source_instance_id must equal canonical identity %q, got %v", h.idID, page1["source_instance_id"])
	}
	if page1["include_inactive"] != true || page1["page_size"] != float64(2) || page1["has_more"] != true {
		t.Fatalf("unexpected page metadata: %v", page1)
	}
	if g, _ := page1["generated_at"].(string); !strings.HasSuffix(g, "Z") {
		t.Fatalf("generated_at must end with Z: %q", g)
	}
	items1 := page1["items"].([]any)
	if len(items1) != 2 {
		t.Fatalf("expected 2 items in first page, got %d", len(items1))
	}
	first := items1[0].(map[string]any)
	if first["source_product_id"] != "prd-a" || first["source_product_unit_id"] != "pu-a1" {
		t.Fatalf("first item ordering wrong: %v", first)
	}
	if first["item_state"] != "active" || first["sku"] != "SKU-A" {
		t.Fatalf("unexpected first item state/sku: %v", first)
	}
	if first["factor_numerator"] != "1" || first["factor_denominator"] != "1" {
		t.Fatalf("base unit factor must be 1/1 strings: %v", first)
	}
	pr1 := first["price"].(map[string]any)
	if pr1["status"] != "priced" || pr1["amount_rial"] != "125000" || pr1["currency"] != "IRR" {
		t.Fatalf("unexpected price: %v", pr1)
	}
	if pr1["valid_from"] == nil || pr1["valid_until"] != nil {
		t.Fatalf("price validity bounds wrong: %v", pr1)
	}
	if first["deactivated_at"] != nil {
		t.Fatalf("active item deactivated_at must be null: %v", first["deactivated_at"])
	}

	second := items1[1].(map[string]any)
	if second["source_product_unit_id"] != "pu-a2" {
		t.Fatalf("second item must be pu-a2, got %v", second["source_product_unit_id"])
	}
	if second["factor_numerator"] != "12" || second["factor_denominator"] != "1" {
		t.Fatalf("factor strings wrong: %v", second)
	}
	pr2 := second["price"].(map[string]any)
	if pr2["status"] != "priced" || pr2["amount_rial"] != "99000" || pr2["valid_from"] != nil || pr2["valid_until"] != nil {
		t.Fatalf("legacy sell_price price object wrong: %v", pr2)
	}

	// Allow-list: دقیقاً همین کلیدها و هیچ فیلد ممنوعی (هزینه/حاشیه/تأمین‌کننده/موجودی)
	allowedItem := map[string]bool{
		"source_product_id": true, "source_product_unit_id": true, "source_unit_id": true,
		"sku": true, "product_name": true, "unit_name": true, "item_state": true,
		"factor_numerator": true, "factor_denominator": true, "price": true,
		"source_updated_at": true, "deactivated_at": true,
	}
	for k := range first {
		if !allowedItem[k] {
			t.Fatalf("unexpected item field %q", k)
		}
	}
	lower := strings.ToLower(string(data))
	for _, forbidden := range []string{"purchase_price", "cost", "margin", "supplier", "customer", "stock", "account"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("payload leaked forbidden field %q", forbidden)
		}
	}

	cursor1, _ := page1["next_cursor"].(string)
	if cursor1 == "" || len(cursor1) > 4096 {
		t.Fatalf("next_cursor missing or too long")
	}

	// صفحهٔ دوم
	resp2, data2 := h.request(http.MethodGet,
		"/partner/v1/catalog/snapshots/"+page1["snapshot_id"].(string)+"/pages?cursor="+cursor1, h.token, "", nil)
	if resp2.StatusCode != 200 {
		t.Fatalf("page 2: expected 200, got %d: %s", resp2.StatusCode, string(data2))
	}
	page2 := decodePage(t, data2)
	if page2["has_more"] != false || page2["next_cursor"] != nil {
		t.Fatalf("terminal page must have has_more=false and next_cursor=null: %v", page2)
	}
	items2 := page2["items"].([]any)
	if len(items2) != 2 {
		t.Fatalf("expected 2 items in second page, got %d", len(items2))
	}
	third := items2[0].(map[string]any)
	if third["source_product_id"] != "prd-b" || third["item_state"] != "active" {
		t.Fatalf("unexpected third item: %v", third)
	}
	tp := third["price"].(map[string]any)
	if tp["status"] != "unpriced" || tp["amount_rial"] != nil || tp["currency"] != "IRR" {
		t.Fatalf("unpriced item object wrong: %v", tp)
	}
	fourth := items2[1].(map[string]any)
	if fourth["source_product_id"] != "prd-c" || fourth["item_state"] != "inactive" {
		t.Fatalf("unexpected fourth item: %v", fourth)
	}
	if fourth["sku"] != nil {
		t.Fatalf("empty source sku must be JSON null, got %v", fourth["sku"])
	}
	if fourth["deactivated_at"] == nil {
		t.Fatal("inactive tombstone must set deactivated_at")
	}

	// تکرار همان cursor همان صفحه را برمی‌گرداند
	_, data2b := h.request(http.MethodGet,
		"/partner/v1/catalog/snapshots/"+page1["snapshot_id"].(string)+"/pages?cursor="+cursor1, h.token, "", nil)
	if !bytes.Equal(data2, data2b) {
		t.Fatal("replaying the same cursor must return the same page representation")
	}

	// idempotency: همان کلید و همان بدنه → 200 با replay
	resp3, data3 := h.createSnapshot(2, "idem-1")
	if resp3.StatusCode != 200 {
		t.Fatalf("idempotent replay: expected 200, got %d: %s", resp3.StatusCode, string(data3))
	}
	if got := resp3.Header.Get("Idempotency-Replayed"); got != "true" {
		t.Fatalf("expected Idempotency-Replayed=true, got %q", got)
	}
	replay := decodePage(t, data3)
	if replay["snapshot_id"] != page1["snapshot_id"] {
		t.Fatalf("replay returned a different snapshot: %v vs %v", replay["snapshot_id"], page1["snapshot_id"])
	}
	if !bytes.Equal(bytes.ReplaceAll(data3, []byte(`"`), nil), bytes.ReplaceAll(data, []byte(`"`), nil)) {
		// ترتیب کلیدهای JSON تضمین‌شده نیست؛ مقایسهٔ معنایی صفحهٔ اول
		r1 := decodePage(t, data)
		if len(replay["items"].([]any)) != len(r1["items"].([]any)) {
			t.Fatalf("replay page items differ")
		}
		if replay["next_cursor"] != r1["next_cursor"] {
			t.Fatalf("replay next_cursor differs")
		}
	}

	// همان کلید با بدنهٔ متفاوت → 409
	resp4, data4 := h.createSnapshot(3, "idem-1")
	assertProblemCode(t, resp4, data4, 409, partner.CodeIdempotencyConflict)
}

func TestSnapshotImmutableAndConsistentRead(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)

	resp, data := h.createSnapshot(1, "imm-1")
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, string(data))
	}
	page1 := decodePage(t, data)
	snapID := page1["snapshot_id"].(string)
	cursor := page1["next_cursor"].(string)

	// تغییرات مبدأ پس از ماده‌ای‌سازی: نام، قیمت، غیرفعال‌سازی و کالای جدید
	if _, err := h.db.Exec(`UPDATE products SET name = 'نام تغییر یافته' WHERE id = 'prd-a'`); err != nil {
		t.Fatalf("update product: %v", err)
	}
	if _, err := h.db.Exec(`UPDATE product_units SET is_active = 0 WHERE id = 'pu-b1'`); err != nil {
		t.Fatalf("deactivate unit: %v", err)
	}
	addProduct(t, h.db, "prd-z", "SKU-Z", "کالای جدید", true)
	addUnitRow(t, h.db, "pu-z1", "prd-z", "unit-piece", true, 1, 1, nil, true)

	// صفحهٔ بعدی همان snapshot نباید تغییر کند (صفحهٔ ۲ = prd-a/pu-a2)
	resp2, data2 := h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapID+"/pages?cursor="+cursor, h.token, "", nil)
	if resp2.StatusCode != 200 {
		t.Fatalf("page2: %d %s", resp2.StatusCode, string(data2))
	}
	page2 := decodePage(t, data2)
	second := page2["items"].([]any)[0].(map[string]any)
	if second["source_product_unit_id"] != "pu-a2" {
		t.Fatalf("snapshot page changed after source mutation: %v", second)
	}
	if second["product_name"] != "کالای الف" {
		t.Fatalf("product name changed after materialization: %v", second["product_name"])
	}

	// snapshot جدید تغییرات را می‌بیند (از جمله کالای جدید و واحد غیرفعال)
	respNew, dataNew := h.createSnapshot(500, "imm-2")
	if respNew.StatusCode != 201 {
		t.Fatalf("new snapshot: %d %s", respNew.StatusCode, string(dataNew))
	}
	newPage := decodePage(t, dataNew)
	foundZ, foundBInactive := false, false
	for _, raw := range newPage["items"].([]any) {
		it := raw.(map[string]any)
		if it["source_product_id"] == "prd-z" {
			foundZ = true
		}
		if it["source_product_unit_id"] == "pu-b1" {
			foundBInactive = it["item_state"] == "inactive" && it["deactivated_at"] != nil
		}
	}
	if !foundZ || !foundBInactive {
		t.Fatalf("new snapshot must reflect new product and tombstone (z=%v, b=%v)", foundZ, foundBInactive)
	}

	// تغییرناپذیری در سطح پایگاه‌داده
	if _, err := h.db.Exec(`UPDATE partner_snapshots SET page_size = 1 WHERE id = ?`, snapID); err == nil {
		t.Fatal("UPDATE partner_snapshots must be blocked by trigger")
	}
	if _, err := h.db.Exec(`DELETE FROM partner_snapshot_items WHERE snapshot_id = ?`, snapID); err == nil {
		t.Fatal("DELETE partner_snapshot_items must be blocked by trigger")
	}
}

func TestCursorBindingAndTampering(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)

	_, dataA := h.createSnapshot(1, "cur-a")
	pageA := decodePage(t, dataA)
	snapA := pageA["snapshot_id"].(string)
	cursorA := pageA["next_cursor"].(string)

	// تغییر کاتالوگ تا snapshot دوم واقعاً جدید باشد؛ با کاتالوگ بدون تغییر،
	// سرویس همان snapshot را بازاستفاده می‌کند (content_hash یکسان) و آزمون
	// bind بودن cursor به snapshot را نمی‌سنجد.
	if _, err := h.db.Exec(`UPDATE products SET name = 'کالای الف (ویرایش)' WHERE id = 'prd-a'`); err != nil {
		t.Fatalf("mutate catalog: %v", err)
	}
	_, dataB := h.createSnapshot(1, "cur-b")
	pageB := decodePage(t, dataB)
	snapB := pageB["snapshot_id"].(string)
	if snapB == snapA {
		t.Fatal("mutated catalog must produce a distinct snapshot")
	}

	// cursor از snapshot A روی snapshot B → 400
	resp, data := h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapB+"/pages?cursor="+cursorA, h.token, "", nil)
	assertProblemCode(t, resp, data, 400, partner.CodeInvalidRequest)

	// دست‌کاری cursor → 400
	tampered := cursorA[:len(cursorA)-1]
	if cursorA[len(cursorA)-1] == 'A' {
		tampered += "B"
	} else {
		tampered += "A"
	}
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapA+"/pages?cursor="+tampered, h.token, "", nil)
	assertProblemCode(t, resp, data, 400, partner.CodeInvalidRequest)

	// snapshot ناشناخته → 404
	resp, data = h.request(http.MethodGet,
		"/partner/v1/catalog/snapshots/snap-00000000000000000000000000000000/pages?cursor="+cursorA, h.token, "", nil)
	assertProblemCode(t, resp, data, 404, partner.CodeResourceNotFound)

	// cursor غایب → 400
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapA+"/pages", h.token, "", nil)
	assertProblemCode(t, resp, data, 400, partner.CodeInvalidRequest)

	// اعتبارنامهٔ نصب دیگر: احراز هویت fail-closed می‌شود (401) و هیچ اطلاعاتی از snapshot افشا نمی‌شود
	otherToken := fixtureToken("other-installation")
	otherInstallation := "99999999-9999-4999-8999-999999999999"
	sum := sha256.Sum256([]byte(otherToken))
	if _, err := h.db.Exec(
		`INSERT INTO partner_credentials (id, installation_id, integration_id, scopes, token_hash, created_at)
		 VALUES ('pc-other', ?, 'khabavar', 'catalog:read,price:read', ?, ?)`,
		otherInstallation, hex.EncodeToString(sum[:]), baseTime.UnixMilli()); err != nil {
		t.Fatalf("seed other credential: %v", err)
	}
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapA+"/pages?cursor="+cursorA, otherToken, "", nil)
	assertProblemCode(t, resp, data, 401, partner.CodeUnauthenticated)

	// اعتبارنامهٔ همان نصب ولی یکپارچگی دیگر: snapshot نامرئی است → 404 (بدون افشای وجود)
	crossToken := fixtureToken("cross-integration")
	sum2 := sha256.Sum256([]byte(crossToken))
	if _, err := h.db.Exec(
		`INSERT INTO partner_credentials (id, installation_id, integration_id, scopes, token_hash, created_at)
		 VALUES ('pc-cross', ?, 'other-integration', 'catalog:read,price:read', ?, ?)`,
		h.idID, hex.EncodeToString(sum2[:]), baseTime.UnixMilli()); err != nil {
		t.Fatalf("seed cross credential: %v", err)
	}
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapA+"/pages?cursor="+cursorA, crossToken, "", nil)
	assertProblemCode(t, resp, data, 404, partner.CodeResourceNotFound)
}

func TestSnapshotAndCursorExpiry(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)

	_, data := h.createSnapshot(1, "exp-1")
	page := decodePage(t, data)
	snapID := page["snapshot_id"].(string)
	cursor := page["next_cursor"].(string)

	// حداقل عمر ۲۴ ساعته (FR-A-15)
	gen, _ := time.Parse("2006-01-02T15:04:05.000Z", page["generated_at"].(string))
	exp, _ := time.Parse("2006-01-02T15:04:05.000Z", page["expires_at"].(string))
	if exp.Sub(gen) < 24*time.Hour {
		t.Fatalf("snapshot lifetime must be at least 24h, got %v", exp.Sub(gen))
	}

	// پیش از انقضا سالم است (مرز: ۲۴ ساعت منهای یک دقیقه)
	h.clk.Advance(24*time.Hour - time.Minute)
	resp, data := h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapID+"/pages?cursor="+cursor, h.token, "", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("before expiry: expected 200, got %d: %s", resp.StatusCode, string(data))
	}

	// پس از انقضا: GET → 410
	h.clk.Advance(2 * time.Minute)
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapID+"/pages?cursor="+cursor, h.token, "", nil)
	assertProblemCode(t, resp, data, 410, partner.CodeSnapshotExpired)

	// تکرار همان کلید idempotency پس از انقضا → 410 (بدون ساخت snapshot جایگزین)
	resp, data = h.createSnapshot(1, "exp-1")
	assertProblemCode(t, resp, data, 410, partner.CodeSnapshotExpired)

	var snapCount int
	if err := h.db.QueryRow(`SELECT COUNT(*) FROM partner_snapshots`).Scan(&snapCount); err != nil {
		t.Fatalf("count snapshots: %v", err)
	}
	if snapCount != 1 {
		t.Fatalf("expired replay must not create a replacement snapshot, got %d", snapCount)
	}
	var expiredAudits int
	if err := h.db.QueryRow(
		`SELECT COUNT(*) FROM partner_audit_events WHERE event = 'catalog_snapshot_expired' AND snapshot_id = ?`,
		snapID).Scan(&expiredAudits); err != nil {
		t.Fatalf("count expired audit: %v", err)
	}
	if expiredAudits == 0 {
		t.Fatal("expected catalog_snapshot_expired audit events")
	}
}

func TestRequestValidation(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)
	path := "/partner/v1/catalog/snapshots"

	// کلید idempotency غایب
	resp, data := h.request(http.MethodPost, path, h.token, `{"include_inactive":true}`, nil)
	p := assertProblemCode(t, resp, data, 400, partner.CodeInvalidRequest)
	if p["invalid_params"] == nil {
		t.Fatal("invalid_request must include invalid_params")
	}
	// کلید با فاصله
	resp, data = h.request(http.MethodPost, path, h.token, `{"include_inactive":true}`,
		map[string]string{"Idempotency-Key": "bad key"})
	assertProblemCode(t, resp, data, 400, partner.CodeInvalidRequest)
	// کلید بیش از ۱۲۸ نویسه
	resp, data = h.request(http.MethodPost, path, h.token, `{"include_inactive":true}`,
		map[string]string{"Idempotency-Key": strings.Repeat("a", 129)})
	assertProblemCode(t, resp, data, 400, partner.CodeInvalidRequest)

	cases := []struct {
		name string
		body string
	}{
		{"include_inactive false", `{"include_inactive":false}`},
		{"include_inactive missing", `{}`},
		{"unknown field", `{"include_inactive":true,"extra":1}`},
		{"page_size zero", `{"include_inactive":true,"page_size":0}`},
		{"page_size 501", `{"include_inactive":true,"page_size":501}`},
		{"malformed json", `{"include_inactive":true`},
		{"trailing data", `{"include_inactive":true}{"a":1}`},
		{"wrong type", `{"include_inactive":"yes"}`},
	}
	for i, tc := range cases {
		resp, data := h.request(http.MethodPost, path, h.token, tc.body,
			map[string]string{"Idempotency-Key": "val-" + itoa(i)})
		assertProblemCode(t, resp, data, 400, partner.CodeInvalidRequest)
		if strings.Contains(strings.ToLower(string(data)), "panic") {
			t.Fatalf("%s: problem leaked internals", tc.name)
		}
	}

	// page_size = 500 مجاز است
	resp, data = h.createSnapshot(500, "val-500")
	if resp.StatusCode != 201 {
		t.Fatalf("page_size 500 must be accepted: %d %s", resp.StatusCode, string(data))
	}

	// بدنهٔ بزرگ‌تر از سقف → 413
	big := `{"include_inactive":true,"pad":"` + strings.Repeat("x", 20<<10) + `"}`
	resp, data = h.request(http.MethodPost, path, h.token, big, map[string]string{"Idempotency-Key": "big-1"})
	assertProblemCode(t, resp, data, 413, partner.CodeRequestTooLarge)

	// مسیر یا متد ناشناخته زیر /partner/v1 → Problem 404
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/nope", h.token, "", nil)
	assertProblemCode(t, resp, data, 404, partner.CodeResourceNotFound)
}

func TestSnapshotLimitExceeded(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)
	svc := partner.New(h.db).WithClock(h.clk.Now).WithMaxItems(2)
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	// اعتبارنامهٔ همان نصب روی سرویس محدودشده هم قابل استفاده است (هش مشترک DB)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/partner/v1/catalog/snapshots",
		strings.NewReader(`{"include_inactive":true}`))
	req.Header.Set("Authorization", "Bearer "+h.token)
	req.Header.Set("Idempotency-Key", "limit-1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	assertProblemCode(t, resp, data, 422, partner.CodeSnapshotLimitExceeded)

	var snaps int
	if err := h.db.QueryRow(`SELECT COUNT(*) FROM partner_snapshots`).Scan(&snaps); err != nil {
		t.Fatalf("count snapshots: %v", err)
	}
	if snaps != 0 {
		t.Fatalf("limit rejection must not leave partial snapshot, found %d", snaps)
	}
	var rejected int
	if err := h.db.QueryRow(`SELECT COUNT(*) FROM partner_audit_events WHERE event = 'catalog_snapshot_rejected'`).Scan(&rejected); err != nil {
		t.Fatalf("count rejected audit: %v", err)
	}
	if rejected == 0 {
		t.Fatal("limit rejection must be audited")
	}
}

func TestRateLimit(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)
	svc := partner.New(h.db).WithClock(h.clk.Now).WithRateLimit(2)
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	do := func(key string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/partner/v1/catalog/snapshots",
			strings.NewReader(`{"include_inactive":true}`))
		req.Header.Set("Authorization", "Bearer "+h.token)
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp
	}
	if r := do("rl-1"); r.StatusCode != 201 {
		t.Fatalf("rl-1: %d", r.StatusCode)
	}
	// کاتالوگ تغییر نکرده؛ درخواست دوم با کلید idempotency تازه همان snapshot را
	// بازاستفاده می‌کند (200) ولی در سهمیهٔ پنجره شمرده می‌شود.
	if r := do("rl-2"); r.StatusCode != 200 {
		t.Fatalf("rl-2: expected reused snapshot (200), got %d", r.StatusCode)
	}
	r3 := do("rl-3")
	if r3.StatusCode != 429 {
		t.Fatalf("rl-3: expected 429, got %d", r3.StatusCode)
	}
	if r3.Header.Get("Retry-After") == "" {
		t.Fatal("429 must carry Retry-After")
	}
	h.clk.Advance(61 * time.Second)
	if r := do("rl-4"); r.StatusCode != 200 {
		t.Fatalf("after window: expected reused snapshot (200), got %d", r.StatusCode)
	}
}

func TestIdentityFailClosed(t *testing.T) {
	ctx := context.Background()
	token := fixtureToken("missing-identity")
	sum := sha256.Sum256([]byte(token))
	tokenHash := hex.EncodeToString(sum[:])

	// 1) نبود شناسهٔ نصب → 503 برای سطح شریک
	db := testsupport.OpenDB(t)
	if _, err := db.Exec(
		`INSERT INTO partner_credentials (id, installation_id, integration_id, scopes, token_hash, created_at)
		 VALUES ('pc-1', '11111111-1111-4111-8111-111111111111', 'khabavar', 'catalog:read,price:read', ?, ?)`,
		tokenHash, baseTime.UnixMilli()); err != nil {
		t.Fatalf("seed credential: %v", err)
	}
	svc := partner.New(db).WithClock(func() time.Time { return baseTime })
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	resp, data := rawPost(srv.URL+"/partner/v1/catalog/snapshots", token, "idem-1")
	assertProblemCode(t, resp, data, 503, partner.CodeTemporarilyUnavailable)

	// 2) مقدار نامتعارف شناسه → 503 (fail-closed، بدون بازتولید)
	db2 := testsupport.OpenDB(t)
	if _, err := db2.Exec(
		`INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
		 VALUES ('set-installation-id', 'general', 'installation_id', 'not-a-uuid', 'text', 'x', 1, 1, 1)`); err != nil {
		t.Fatalf("seed malformed identity: %v", err)
	}
	if _, err := db2.Exec(
		`INSERT INTO partner_credentials (id, installation_id, integration_id, scopes, token_hash, created_at)
		 VALUES ('pc-2', 'not-a-uuid', 'khabavar', 'catalog:read,price:read', ?, ?)`,
		tokenHash, baseTime.UnixMilli()); err != nil {
		t.Fatalf("seed credential 2: %v", err)
	}
	svc2 := partner.New(db2).WithClock(func() time.Time { return baseTime })
	srv2 := httptest.NewServer(svc2.Handler())
	defer srv2.Close()
	resp, data = rawPost(srv2.URL+"/partner/v1/catalog/snapshots", token, "idem-2")
	assertProblemCode(t, resp, data, 503, partner.CodeTemporarilyUnavailable)

	// مقدار خراب دست‌نخورده مانده است
	var stored string
	if err := db2.QueryRow(`SELECT value FROM settings WHERE category = 'general' AND key = 'installation_id'`).Scan(&stored); err != nil {
		t.Fatalf("read identity: %v", err)
	}
	if stored != "not-a-uuid" {
		t.Fatalf("malformed identity must not be regenerated, got %q", stored)
	}
	_ = ctx
}

func rawPost(url, token, idemKey string) (*http.Response, []byte) {
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"include_inactive":true}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", idemKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return &http.Response{StatusCode: 0, Header: http.Header{}}, []byte(err.Error())
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestCredentialLifecycle(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	// توکن فقط هش شده ذخیره می‌شود
	var hashStored string
	if err := h.db.QueryRow(`SELECT token_hash FROM partner_credentials WHERE id = ?`, h.cred.ID).Scan(&hashStored); err != nil {
		t.Fatalf("read credential: %v", err)
	}
	sum := sha256.Sum256([]byte(h.token))
	if hashStored != hex.EncodeToString(sum[:]) {
		t.Fatal("credential must store sha256 hash of the token")
	}
	if strings.Contains(hashStored, h.token) {
		t.Fatal("plaintext token must not be stored")
	}
	if h.cred.InstallationID != h.idID {
		t.Fatalf("credential must bind to canonical identity, got %q", h.cred.InstallationID)
	}

	// چرخش: توکن قدیمی رد، توکن جدید پذیرفته
	newToken, err := h.svc.RotateCredential(ctx, h.cred.ID)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if newToken == h.token {
		t.Fatal("rotation must issue a different token")
	}
	resp, data := h.request(http.MethodGet, "/partner/v1/catalog/snapshots/snap-00000000000000000000000000000000/pages?cursor=x", h.token, "", nil)
	assertProblemCode(t, resp, data, 401, partner.CodeUnauthenticated)

	// با توکن جدید: خطای 404 (یعنی احراز هویت شد و snapshot نیست)
	methodToken := newToken
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/snap-00000000000000000000000000000000/pages?cursor=x", methodToken, "", nil)
	if resp.StatusCode != 404 {
		t.Fatalf("rotated token should authenticate (404 for unknown snapshot), got %d: %s", resp.StatusCode, string(data))
	}

	// ابطال: توکن جاری دیگر کار نمی‌کند
	if err := h.svc.RevokeCredential(ctx, h.cred.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	resp, data = h.request(http.MethodGet, "/partner/v1/catalog/snapshots/snap-00000000000000000000000000000000/pages?cursor=x", methodToken, "", nil)
	assertProblemCode(t, resp, data, 401, partner.CodeUnauthenticated)

	// اعتبارنامهٔ ابطال‌شده قابل چرخش نیست
	if _, err := h.svc.RotateCredential(ctx, h.cred.ID); err == nil {
		t.Fatal("rotating a revoked credential must fail")
	}

	// scope ناشناخته و یکپارچگی نامعتبر رد می‌شوند
	if _, _, err := h.svc.IssueCredential(ctx, "khabavar", []string{"catalog:read", "admin:all"}); err == nil {
		t.Fatal("unknown scope must be rejected")
	}
	if _, _, err := h.svc.IssueCredential(ctx, "bad integration!", []string{"catalog:read"}); err == nil {
		t.Fatal("invalid integration id must be rejected")
	}
}

func TestAuditEventsCompleteAndClean(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)

	resp, data := h.createSnapshot(1, "aud-1")
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, string(data))
	}
	trace := resp.Header.Get("X-Trace-Id")
	if trace == "" {
		t.Fatal("response must carry X-Trace-Id")
	}
	page := decodePage(t, data)
	snapID := page["snapshot_id"].(string)
	cursor := page["next_cursor"].(string)
	h.request(http.MethodGet, "/partner/v1/catalog/snapshots/"+snapID+"/pages?cursor="+cursor, h.token, "", nil)

	rows, err := h.db.Query(
		`SELECT event, actor_id, integration_id, installation_id, snapshot_id, contract_version, outcome, trace_id
		   FROM partner_audit_events ORDER BY timestamp, id`)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer rows.Close()
	var events []string
	var actor, integ, inst, snap, ver, outcome, tr string
	for rows.Next() {
		var a, i, in, s, v, o, trNull sql.NullString
		var e string
		if err := rows.Scan(&e, &a, &i, &in, &s, &v, &o, &trNull); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		events = append(events, e)
		actor, integ, inst, snap, ver, outcome, tr = a.String, i.String, in.String, s.String, v.String, o.String, trNull.String
	}
	joined := strings.Join(events, ",")
	if !strings.Contains(joined, "catalog_snapshot_created") || !strings.Contains(joined, "catalog_snapshot_page_served") {
		t.Fatalf("expected created + page_served audits, got %v", events)
	}
	if actor != h.cred.ID || integ != "khabavar" || inst != h.idID || snap != snapID || ver != "1.0" || outcome != "success" || tr == "" {
		t.Fatalf("audit record fields incomplete: actor=%q integ=%q inst=%q snap=%q ver=%q outcome=%q trace=%q",
			actor, integ, inst, snap, ver, outcome, tr)
	}

	// هیچ راز یا cursor در رویدادهای ممیزی نیست
	var full string
	if err := h.db.QueryRow(
		`SELECT COALESCE(GROUP_CONCAT(id || '|' || event || '|' || COALESCE(actor_id,'') || '|' ||
		   COALESCE(integration_id,'') || '|' || COALESCE(installation_id,'') || '|' || COALESCE(snapshot_id,'') || '|' ||
		   COALESCE(outcome,'') || '|' || COALESCE(trace_id,'')), '') FROM partner_audit_events`).Scan(&full); err != nil {
		t.Fatalf("read audit text: %v", err)
	}
	if strings.Contains(full, h.token) || strings.Contains(full, cursor) {
		t.Fatal("audit records must never contain token or cursor values")
	}
}

func TestUnchangedCatalogReusesSnapshotAndExpiredSnapshotsArePurged(t *testing.T) {
	h := newHarness(t)
	seedCatalog(t, h.db)

	create := func(key string) (*partner.Page, int, *partner.APIError) {
		status, _, page, apiErr := h.svc.CreateSnapshot(context.Background(), &h.cred, partner.CreateRequest{
			IdempotencyKey: key, IncludeInactive: true, PageSize: 100,
		}, "trace-"+key)
		return page, status, apiErr
	}

	first, status, apiErr := create("snapshot-key-one")
	if apiErr != nil || status != 201 || first == nil {
		t.Fatalf("first snapshot: status=%d err=%v", status, apiErr)
	}
	second, status, apiErr := create("snapshot-key-two")
	if apiErr != nil || status != 200 || second == nil {
		t.Fatalf("reused snapshot: status=%d err=%v", status, apiErr)
	}
	if first.SnapshotID != second.SnapshotID {
		t.Fatalf("unchanged catalog must reuse snapshot: first=%s second=%s", first.SnapshotID, second.SnapshotID)
	}
	var snapshotCount int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM partner_snapshots").Scan(&snapshotCount); err != nil {
		t.Fatalf("count snapshots: %v", err)
	}
	if snapshotCount != 1 {
		t.Fatalf("expected one materialized snapshot after repeated fetches, got %d", snapshotCount)
	}

	h.clk.Advance(partner.SnapshotTTL + partner.SnapshotRetention + time.Hour)
	third, status, apiErr := create("snapshot-key-three")
	if apiErr != nil || status != 201 || third == nil {
		t.Fatalf("snapshot after retention: status=%d err=%v", status, apiErr)
	}
	if third.SnapshotID == first.SnapshotID {
		t.Fatalf("expired snapshot must not be reused after retention")
	}
	if err := h.db.QueryRow("SELECT COUNT(*) FROM partner_snapshots").Scan(&snapshotCount); err != nil {
		t.Fatalf("count snapshots after retention cleanup: %v", err)
	}
	if snapshotCount != 1 {
		t.Fatalf("expired snapshot should be purged before creating the new one, got %d rows", snapshotCount)
	}
	var oldSnapshotCount int
	if err := h.db.QueryRow("SELECT COUNT(*) FROM partner_snapshots WHERE id = ?", first.SnapshotID).Scan(&oldSnapshotCount); err != nil {
		t.Fatalf("check old snapshot: %v", err)
	}
	if oldSnapshotCount != 0 {
		t.Fatalf("old expired snapshot %s was not purged", first.SnapshotID)
	}
}
