package products_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestNormalizeConvertsPersianAndArabicDigits(t *testing.T) {
	cases := map[string]string{
		"6260102345674":       "6260102345674",
		" 6260102345674 ":     "6260102345674",
		"۶۲۶۰۱۰۲۳۴۵۶۷۴":       "6260102345674",
		"٦٢٦٠١٠٢٣٤٥٦٧٤":       "6260102345674",
		"626\u200c0102345674": "6260102345674",
	}
	for in, want := range cases {
		if got := products.Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// بارکدخوان USB با کیبورد فارسی ارقام را فارسی می‌فرستد؛ جست‌وجوی بارکد باید
// همچنان کالا را پیدا کند.
func TestLookupAndSearchAcceptPersianDigitBarcodes(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)

	created, err := svc.Create(ctx, products.CreateRequest{
		SKU:        "SKU-FA-BC",
		Name:       "کالای بارکد فارسی",
		BaseUnitID: "unit-piece",
		CostMethod: "moving_average",
		Barcodes:   []products.BarcodeInput{{Barcode: "6260102345674", Type: "ean13"}},
		SalePrice:  50000,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}

	m, err := svc.LookupByBarcode(ctx, "۶۲۶۰۱۰۲۳۴۵۶۷۴")
	if err != nil {
		t.Fatalf("lookup with Persian digits failed: %v", err)
	}
	if m.ProductID != created.ID {
		t.Fatalf("lookup returned product %s, want %s", m.ProductID, created.ID)
	}

	list, err := svc.Search(ctx, "۶۲۶۰۱۰۲۳۴۵۶۷۴", 5)
	if err != nil {
		t.Fatalf("search with Persian digits failed: %v", err)
	}
	if len(list) == 0 || list[0].ProductID != created.ID {
		t.Fatalf("search with Persian digits must find the product, got %+v", list)
	}

	// جست‌وجوی نام فارسی با رقم فارسی نباید با تبدیل ارقام خراب شود.
	if _, err := svc.Create(ctx, products.CreateRequest{
		SKU:        "SKU-FA-NAME",
		Name:       "دفتر ۵۰ برگ",
		BaseUnitID: "unit-piece",
		CostMethod: "moving_average",
		SalePrice:  10000,
	}); err != nil {
		t.Fatalf("cannot create second product: %v", err)
	}
	found, err := svc.Search(ctx, "دفتر ۵۰", 5)
	if err != nil {
		t.Fatalf("name search failed: %v", err)
	}
	if len(found) == 0 {
		t.Fatal("name search with Persian digits must still match Persian product names")
	}
}
