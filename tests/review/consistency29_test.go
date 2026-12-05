package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-087: ایمپورت CSV کالا با سربرگ، ارقام فارسی و جداکننده نقطه‌ویرگول؛
// SKU تکراری رد می‌شود و خطای سطر گزارش می‌شود.
func TestImportProductsCSV(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	csvData := "sku;name;barcode;sale_price;min_stock;unit\n" +
		"IMP-1;شکر ۹۰۰ گرمی;6260000000011;۱۲۰٬۰۰۰;5;عدد\n" +
		"IMP-2;چای ۵۰۰ گرمی;;85000;2;عدد\n" +
		"IMP-3;;;1000;1;عدد\n" +
		"IMP-1;تکراری;6260000000012;1000;1;عدد\n" +
		"IMP-4;واحد نامعتبر;;1000;1;xyz\n"

	res, err := products.New(db).ImportCSV(ctx, csvData)
	if err != nil {
		t.Fatalf("cannot import: %v", err)
	}
	if res.Created != 2 {
		t.Fatalf("expected 2 created, got %d (errors: %+v)", res.Created, res.Errors)
	}
	if res.Skipped != 1 {
		t.Fatalf("expected 1 skipped (duplicate sku), got %d", res.Skipped)
	}
	if len(res.Errors) != 2 {
		t.Fatalf("expected 2 row errors, got %d: %+v", len(res.Errors), res.Errors)
	}

	// قیمت فارسی با جداکننده هزارگان درست تفسیر شود
	var price int64
	if err := db.QueryRow(
		`SELECT pp.amount FROM product_prices pp
		   JOIN products p ON p.id = pp.product_id
		  WHERE p.sku = 'IMP-1' AND pp.price_type = 'sale'`).Scan(&price); err != nil {
		t.Fatalf("cannot read price: %v", err)
	}
	if price != 120000 {
		t.Fatalf("persian price must parse to 120000, got %d", price)
	}

	// بارکد ثبت شده باشد
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM product_barcodes pb
		   JOIN products p ON p.id = pb.product_id WHERE p.sku = 'IMP-1'`).Scan(&n); err != nil {
		t.Fatalf("cannot count barcodes: %v", err)
	}
	if n != 1 {
		t.Fatalf("barcode must be stored, got %d rows", n)
	}

	// اجرای دوباره همان CSV: هیچ کالای جدیدی ساخته نمی‌شود
	res2, err := products.New(db).ImportCSV(ctx, csvData)
	if err != nil {
		t.Fatalf("cannot re-import: %v", err)
	}
	if res2.Created != 0 {
		t.Fatalf("re-import must create nothing, got %d", res2.Created)
	}
}

// REVIEW-088: لیست سفارش تأمین‌کننده مقدار پیشنهادی و آخرین قیمت خرید را
// برای کالاهای زیر حداقل موجودی برمی‌گرداند.
func TestPurchaseSuggestions(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV88", "کالای کم", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۸")

	// حداقل موجودی ۱۰
	if _, err := db.Exec(`UPDATE products SET min_stock = 10, default_supplier_id = ? WHERE id = ?`,
		supplierID, productID); err != nil {
		t.Fatalf("cannot set min stock: %v", err)
	}
	// خرید ۴ عدد با قیمت ۷٬۵۰۰ → موجودی ۴ (زیر حداقل)
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 7500}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	rows, err := reporting.New(db).PurchaseSuggestions(ctx)
	if err != nil {
		t.Fatalf("cannot build suggestions: %v", err)
	}
	var found *reporting.PurchaseSuggestion
	for i := range rows {
		if rows[i].ProductID == productID {
			found = &rows[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("product must appear in suggestions, got %+v", rows)
	}
	if found.OnHand != 4 || found.MinStock != 10 {
		t.Fatalf("on hand/min must be 4/10, got %d/%d", found.OnHand, found.MinStock)
	}
	// پیشنهاد: ۲×۱۰ − ۴ = ۱۶
	if found.SuggestedQty != 16 {
		t.Fatalf("suggested qty must be 16, got %d", found.SuggestedQty)
	}
	if found.LastPrice != 7500 {
		t.Fatalf("last purchase price must be 7500, got %d", found.LastPrice)
	}
	if found.SupplierID != supplierID || found.SupplierName == "" {
		t.Fatalf("supplier must be suggested, got %+v", found)
	}
}
