package products_test

import (
	"context"
	"testing"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestProductCreateListDetailUpdate(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)
	catID := testsupport.CreateCategory(t, db, "P-CAT", "دسته محصول")

	// اعتبارسنجی
	if _, err := svc.Create(ctx, products.CreateRequest{Name: "x"}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("missing sku: %v", err)
	}
	if _, err := svc.Create(ctx, products.CreateRequest{SKU: "S1", Name: "x", CostMethod: "lifo"}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("bad cost method: %v", err)
	}
	if _, err := svc.Create(ctx, products.CreateRequest{SKU: "S1", Name: "x", MinStock: -1}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("negative min stock: %v", err)
	}
	if _, err := svc.Create(ctx, products.CreateRequest{SKU: "S1", Name: "x", ReorderPoint: -1}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("negative reorder point: %v", err)
	}

	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده پیش‌فرض")
	p, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-PRD-1", Name: "کالای تست", CategoryID: catID,
		CostMethod: "fifo", MinStock: 3, ReorderPoint: 5,
		Barcodes:  []products.BarcodeInput{{Barcode: "6260102345674", Type: "ean13"}},
		SalePrice: 123000, DefaultSupplierID: supplierID, ExpiryDate: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if p.ID == "" || p.CostMethod != "fifo" || p.UnitRowID == "" {
		t.Fatalf("created = %+v", p)
	}

	// فهرست با و بدون فیلتر دسته
	all, err := svc.List(ctx, false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var item *products.ListItem
	for i := range all {
		if all[i].ID == p.ID {
			item = &all[i]
		}
	}
	if item == nil {
		t.Fatal("created product missing from list")
	}
	if item.CategoryID != catID || item.SalePrice != 123000 || item.MinStock != 3 || item.ReorderPoint != 5 || item.ExpiryDate != "2027-01-01" {
		t.Fatalf("list item = %+v", item)
	}
	filtered, err := svc.ListFiltered(ctx, false, catID)
	if err != nil || len(filtered) != 1 || filtered[0].ID != p.ID {
		t.Fatalf("filtered list = %+v (err %v)", filtered, err)
	}
	other, err := svc.ListFiltered(ctx, false, "cat-missing")
	if err != nil || len(other) != 0 {
		t.Fatalf("other category list = %d (err %v)", len(other), err)
	}

	// جزئیات
	detail, err := svc.Detail(ctx, p.ID)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if detail.SKU != "SKU-PRD-1" || detail.CategoryID != catID || detail.MinStock != 3 ||
		detail.ReorderPoint != 5 || detail.SalePrice != 123000 || detail.Barcode != "6260102345674" {
		t.Fatalf("detail = %+v", detail)
	}
	if _, err := svc.Detail(ctx, "prd-missing"); !domainerrors.Is(err, domainerrors.CodeNotFound) && !domainerrors.Is(err, domainerrors.CodeProductNotFound) {
		t.Fatalf("detail missing: %v", err)
	}

	// ویرایش جزئی
	newName := "کالای ویرایش‌شده"
	newMin := int64(7)
	newReorder := int64(9)
	newExpiry := "2027-06-01"
	if err := svc.Update(ctx, p.ID, products.UpdateRequest{
		Name: &newName, MinStock: &newMin, ReorderPoint: &newReorder, ExpiryDate: &newExpiry,
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	detail, err = svc.Detail(ctx, p.ID)
	if err != nil {
		t.Fatalf("detail after update: %v", err)
	}
	if detail.Name != newName || detail.MinStock != 7 || detail.ReorderPoint != 9 || detail.ExpiryDate != "2027-06-01" {
		t.Fatalf("detail after update = %+v", detail)
	}
	// نام خالی رد می‌شود
	empty := "  "
	if err := svc.Update(ctx, p.ID, products.UpdateRequest{Name: &empty}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("empty name update: %v", err)
	}
	// حداقل منفی رد می‌شود
	neg := int64(-1)
	if err := svc.Update(ctx, p.ID, products.UpdateRequest{MinStock: &neg}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("negative min update: %v", err)
	}
	if err := svc.Update(ctx, "prd-missing", products.UpdateRequest{Name: &newName}); !domainerrors.Is(err, domainerrors.CodeNotFound) && !domainerrors.Is(err, domainerrors.CodeProductNotFound) {
		t.Fatalf("update missing: %v", err)
	}

	// واحدها
	units, err := svc.Units(ctx, p.ID)
	if err != nil || len(units) != 1 || units[0].ID != p.UnitRowID || !units[0].IsBase {
		t.Fatalf("units = %+v (err %v)", units, err)
	}

	// غیرفعال‌سازی
	if err := svc.Deactivate(ctx, p.ID); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	active, err := svc.List(ctx, false)
	if err != nil {
		t.Fatalf("list after deactivate: %v", err)
	}
	for _, l := range active {
		if l.ID == p.ID {
			t.Fatal("deactivated product must not appear in active list")
		}
	}
	inactive, err := svc.List(ctx, true)
	if err != nil {
		t.Fatalf("list include inactive: %v", err)
	}
	found := false
	for _, l := range inactive {
		if l.ID == p.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("deactivated product missing from includeInactive list")
	}
}

func TestProductBarcodesAndSearch(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)
	p, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-SRCH-1", Name: "روغن زیتون فرابکر",
		Barcodes:  []products.BarcodeInput{{Barcode: "6260102345674", Type: "ean13"}},
		SalePrice: 500000,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	p2, err := svc.Create(ctx, products.CreateRequest{SKU: "SKU-SRCH-2", Name: "زیتون پرورده"})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	// بارکد نامعتبر و تکراری
	if _, err := svc.AddBarcode(ctx, p.ID, products.BarcodeInput{Barcode: "123", Type: "ean13"}); !domainerrors.Is(err, domainerrors.CodeValidationFailed) {
		t.Fatalf("invalid barcode: %v", err)
	}
	if _, err := svc.AddBarcode(ctx, p.ID, products.BarcodeInput{Barcode: "6260102345674", Type: "ean13"}); err == nil {
		t.Fatal("duplicate barcode must fail")
	}
	if _, err := svc.AddBarcode(ctx, "prd-missing", products.BarcodeInput{Barcode: "6260102345674", Type: "ean13"}); !domainerrors.Is(err, domainerrors.CodeProductNotFound) {
		t.Fatalf("barcode on missing product: %v", err)
	}

	// جست‌وجو: کوتاه، نام، کد، بارکد
	if rows, err := svc.Search(ctx, "ز", 10); err != nil || len(rows) != 0 {
		t.Fatalf("short query = %d (err %v)", len(rows), err)
	}
	byName, err := svc.Search(ctx, "زیتون", 10)
	if err != nil || len(byName) != 2 {
		t.Fatalf("search by name = %d (err %v)", len(byName), err)
	}
	bySKU, err := svc.Search(ctx, "SKU-SRCH-2", 10)
	if err != nil || len(bySKU) != 1 || bySKU[0].ProductID != p2.ID {
		t.Fatalf("search by sku = %+v (err %v)", bySKU, err)
	}
	byBarcode, err := svc.Search(ctx, "6260102345674", 10)
	if err != nil || len(byBarcode) != 1 || byBarcode[0].ProductID != p.ID || !byBarcode[0].HasPrice || byBarcode[0].SalePrice != 500000 {
		t.Fatalf("search by barcode = %+v (err %v)", byBarcode, err)
	}
	limited, err := svc.Search(ctx, "زیتون", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("limited search = %d (err %v)", len(limited), err)
	}
}

func TestProductImportCSV(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)

	csvText := "\ufeffsku,name,barcode,sale_price,min_stock,unit\n" +
		"IMP-1,کالای یک,6260102345674,\"۱۲۰٬۰۰۰\",2,عدد\n" +
		"IMP-2,کالای دو,,95000,0,\n" +
		"IMP-1,کالای تکراری,,1000,0,\n" +
		"IMP-3,,,1000,0,\n" +
		"IMP-4,کالای چهار,123,1000,0,\n" +
		"IMP-5,کالای پنج,,abc,0,\n"
	res, err := svc.ImportCSV(ctx, csvText)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	// بارکد ایمپورت از نوع internal است و هر مقدار غیرخالی را می‌پذیرد؛
	// ردیف‌های خراب (نام خالی، قیمت نامعتبر) در Errors گزارش می‌شوند.
	if res.Created != 3 {
		t.Fatalf("created = %d, want 3 (errors: %+v)", res.Created, res.Errors)
	}
	if res.Skipped != 1 {
		t.Fatalf("skipped = %d, want 1 (duplicate SKU)", res.Skipped)
	}
	if len(res.Errors) != 2 {
		t.Fatalf("row errors = %d, want 2 (empty name, bad price): %+v", len(res.Errors), res.Errors)
	}
	var price int64
	if err := db.QueryRow(`SELECT pr.amount FROM product_prices pr JOIN product_units pu ON pu.id = pr.product_unit_id
		JOIN products p ON p.id = pu.product_id WHERE p.sku = 'IMP-1' AND pr.price_type = 'sale'`).Scan(&price); err != nil {
		t.Fatalf("read imported price: %v", err)
	}
	if price != 120000 {
		t.Fatalf("imported price = %d, want 120000 (Persian digits and separators)", price)
	}
	var barcode string
	if err := db.QueryRow(`SELECT barcode FROM product_barcodes b JOIN products p ON p.id = b.product_id WHERE p.sku = 'IMP-1'`).Scan(&barcode); err != nil {
		t.Fatalf("read imported barcode: %v", err)
	}
	if barcode != "6260102345674" {
		t.Fatalf("imported barcode = %s", barcode)
	}

	// جداکنندهٔ نقطه‌ویرگول و متن خالی
	semi := "sku;name;sale_price\nIMP-5;کالای پنج;50000\n"
	res2, err := svc.ImportCSV(ctx, semi)
	if err != nil || res2.Created != 1 {
		t.Fatalf("semicolon import = %+v (err %v)", res2, err)
	}
	res3, err := svc.ImportCSV(ctx, "   ")
	if err != nil || res3.Created != 0 || len(res3.Errors) != 0 {
		t.Fatalf("empty import = %+v (err %v)", res3, err)
	}
}

func TestCostMethodProvider(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)
	fifo, err := svc.Create(ctx, products.CreateRequest{SKU: "SKU-CM-F", Name: "FIFO", CostMethod: "fifo"})
	if err != nil {
		t.Fatalf("create fifo: %v", err)
	}
	ma, err := svc.Create(ctx, products.CreateRequest{SKU: "SKU-CM-M", Name: "MA"})
	if err != nil {
		t.Fatalf("create ma: %v", err)
	}
	provider := products.NewCostMethodProvider(db)
	if m, err := provider.CostMethod(ctx, fifo.ID); err != nil || m != "fifo" {
		t.Fatalf("fifo provider = %q (err %v)", m, err)
	}
	if m, err := provider.CostMethod(ctx, ma.ID); err != nil || m != "moving_average" {
		t.Fatalf("ma provider = %q (err %v)", m, err)
	}
	if _, err := provider.CostMethod(ctx, "prd-missing"); !domainerrors.Is(err, domainerrors.CodeProductNotFound) {
		t.Fatalf("missing provider: %v", err)
	}
	// مسیر تراکنشی: همان روش در تراکنش جاری خوانده می‌شود
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback()
	if m, err := provider.CostMethodTx(ctx, tx, fifo.ID); err != nil || m != "fifo" {
		t.Fatalf("fifo provider tx = %q (err %v)", m, err)
	}
	if _, err := provider.CostMethodTx(ctx, tx, "prd-missing"); !domainerrors.Is(err, domainerrors.CodeProductNotFound) {
		t.Fatalf("missing provider tx: %v", err)
	}
}
