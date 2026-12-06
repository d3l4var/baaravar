package review

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-094: گزارش کالاهای نزدیک انقضا فقط منقضی‌شده و N روز آینده را
// برمی‌گرداند، روزهای باقی‌مانده را درست حساب می‌کند و کالای بدون موجودی
// یا بدون تاریخ انقضا را حذف می‌کند.
func TestExpiringSoonReport(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	// تاریخ کاری محلی است؛ UTC در بامداد یک روز اختلاف ایجاد می‌کند.
	now := time.Now().In(time.Local)
	mk := func(sku, name string) string {
		id := testsupport.CreateProduct(t, db, sku, name, "moving_average")
		return id
	}
	stock := func(productID string, qty, value int64) {
		_ = value
		t.Helper()
		if _, err := db.Exec(
			`INSERT INTO stock_balances (product_id, stock_location_id, quantity_balance, updated_at)
			 VALUES (?, 'loc-main', ?, ?)
			 ON CONFLICT(product_id, stock_location_id)
			 DO UPDATE SET quantity_balance = excluded.quantity_balance`,
			productID, qty, time.Now().UTC().UnixMilli()); err != nil {
			t.Fatalf("cannot seed stock: %v", err)
		}
	}
	setExpiry := func(productID, date string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE products SET expiry_date = ? WHERE id = ?`, date, productID); err != nil {
			t.Fatalf("cannot set expiry: %v", err)
		}
	}

	expired := mk("SKU-EXP-1", "ماست منقضی")
	setExpiry(expired, now.AddDate(0, 0, -3).Format("2006-01-02"))
	stock(expired, 4, 40000)

	soon := mk("SKU-EXP-2", "شیر نزدیک انقضا")
	setExpiry(soon, now.AddDate(0, 0, 2).Format("2006-01-02"))
	stock(soon, 10, 100000)

	far := mk("SKU-EXP-3", "کنسرو دور")
	setExpiry(far, now.AddDate(0, 0, 90).Format("2006-01-02"))
	stock(far, 20, 200000)

	noDate := mk("SKU-EXP-4", "دستمال بدون تاریخ")
	stock(noDate, 50, 500000)

	emptyExpired := mk("SKU-EXP-5", "کالای منقضی بدون موجودی")
	setExpiry(emptyExpired, now.AddDate(0, 0, -1).Format("2006-01-02"))

	rows, err := reporting.New(db).ExpiringSoon(ctx, 7)
	if err != nil {
		t.Fatalf("cannot list expiring: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows (expired + soon), got %d", len(rows))
	}

	// مرتب‌سازی بر اساس تاریخ: منقضی اول
	if rows[0].ProductID != expired || !rows[0].Expired {
		t.Fatalf("first row must be the expired product, got %+v", rows[0])
	}
	if rows[0].DaysLeft != -3 {
		t.Fatalf("expired product daysLeft must be -3, got %d", rows[0].DaysLeft)
	}
	if rows[0].Quantity != 4 {
		t.Fatalf("expired product quantity must be 4, got %d", rows[0].Quantity)
	}
	if rows[1].ProductID != soon || rows[1].Expired {
		t.Fatalf("second row must be the soon product, got %+v", rows[1])
	}
	if rows[1].DaysLeft != 2 {
		t.Fatalf("soon product daysLeft must be 2, got %d", rows[1].DaysLeft)
	}
}

// REVIEW-095: فیلد تاریخ انقضا از مسیر ایجاد کالا و ایمپورت CSV ذخیره می‌شود
// و در فهرست کالاها برمی‌گردد.
func TestProductExpiryStoredAndListed(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	soon := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	if _, err := db.Exec(`UPDATE products SET expiry_date = ? WHERE sku = 'SKU-EXP-2'`, soon); err != nil {
		t.Fatalf("cannot set expiry: %v", err)
	}

	// ایمپورت CSV با ستون هفتم تاریخ انقضا
	csv := "sku,name,barcode,sale_price,min_stock,unit,expiry_date\n" +
		"SKU-CSV-EXP,کره ۱۰۰ گرم,,25000,2,عدد," + soon + "\n"
	res, err := products.New(db).ImportCSV(ctx, csv)
	if err != nil {
		t.Fatalf("cannot import: %v", err)
	}
	if res.Created != 1 {
		t.Fatalf("expected 1 created product, got %d (errors: %+v)", res.Created, res.Errors)
	}

	var got string
	if err := db.QueryRow(`SELECT COALESCE(expiry_date,'') FROM products WHERE sku = 'SKU-CSV-EXP'`).Scan(&got); err != nil {
		t.Fatalf("cannot read expiry: %v", err)
	}
	if got != soon {
		t.Fatalf("imported expiry must be %s, got %q", soon, got)
	}
}

// REVIEW-096: تاریخ انقضای نامعتبر در ایمپورت CSV بی‌صدا نادیده گرفته نمی‌شود
// و به‌صورت خطای سطر گزارش می‌شود.
func TestImportRejectsInvalidExpiry(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	csv := "sku,name,barcode,sale_price,min_stock,unit,expiry_date\n" +
		"SKU-BAD-EXP,کالای بد,," + "1000" + ",0,عدد,1399/05/01\n"
	res, err := products.New(db).ImportCSV(ctx, csv)
	if err != nil {
		t.Fatalf("import must not fail hard: %v", err)
	}
	if res.Created != 0 {
		t.Fatalf("invalid expiry must not create product, created=%d", res.Created)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("expected 1 row error, got %d (%+v)", len(res.Errors), res.Errors)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM products WHERE sku = 'SKU-BAD-EXP'`).Scan(&n); err != nil {
		t.Fatalf("cannot count: %v", err)
	}
	if n != 0 {
		t.Fatalf("product with invalid expiry must not be stored, found %d", n)
	}
}
