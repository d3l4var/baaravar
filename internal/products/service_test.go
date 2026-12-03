package products_test

import (
	"context"
	"testing"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// PROD-001: اعتبارسنجی فرمت بارکدهای پشتیبانی‌شده
func TestValidateBarcodeFormats(t *testing.T) {
	valid := []struct{ code, typ string }{
		{"6260102345674", "ean13"},
		{"62601023", "ean8"},
		{"036000291452", "upc"},
		{"ABC-123", "code128"},
		{"SKU-INTERNAL-1", "internal"},
	}
	for _, v := range valid {
		if err := products.Validate(v.code, v.typ); err != nil {
			t.Fatalf("expected %s (%s) to be valid: %v", v.code, v.typ, err)
		}
	}

	invalid := []struct{ code, typ string }{
		{"6260102345675", "ean13"}, // رقم کنترل اشتباه
		{"626010234567", "ean13"},  // طول اشتباه
		{"62601023456X", "ean13"},  // رقم غیرعددی
		{"62601024", "ean8"},       // رقم کنترل اشتباه
		{"", "internal"},           // خالی
		{"123", "unknown"},         // نوع ناشناخته
	}
	for _, v := range invalid {
		if err := products.Validate(v.code, v.typ); err == nil {
			t.Fatalf("expected %q (%s) to be rejected", v.code, v.typ)
		}
	}
}

// PROD-002: ایجاد کالا با بارکد و قیمت، سپس جست‌وجو با بارکد
func TestCreateProductAndLookupByBarcode(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := products.New(db)
	ctx := context.Background()

	p, err := svc.Create(ctx, products.CreateRequest{
		SKU:       "SKU-100",
		Name:      "شکر بسته ۹۰۰ گرمی",
		MinStock:  5,
		Barcodes:  []products.BarcodeInput{{Barcode: "6260102345674", Type: "ean13"}},
		SalePrice: 100000,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}

	m, err := svc.LookupByBarcode(ctx, "6260102345674")
	if err != nil {
		t.Fatalf("cannot lookup barcode: %v", err)
	}
	if m.ProductID != p.ID || m.SKU != "SKU-100" {
		t.Fatalf("unexpected match: %+v", m)
	}
	if m.UnitName != "عدد" || m.FactorNumerator != 1 || m.FactorDenominator != 1 {
		t.Fatalf("unexpected base unit: %+v", m)
	}
	if !m.HasPrice || m.SalePrice != 100000 {
		t.Fatalf("expected current sale price 100000, got %+v", m)
	}
}

// PROD-003: بارکد و SKU تکراری باید رد شوند
func TestDuplicateBarcodeAndSKURejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := products.New(db)
	ctx := context.Background()

	if _, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-200", Name: "کالای اول",
		Barcodes: []products.BarcodeInput{{Barcode: "6260102345674", Type: "ean13"}},
	}); err != nil {
		t.Fatalf("cannot create first product: %v", err)
	}

	_, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-201", Name: "کالای دوم",
		Barcodes: []products.BarcodeInput{{Barcode: "6260102345674", Type: "ean13"}},
	})
	if err == nil {
		t.Fatal("expected duplicate barcode error")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code, got %v", err)
	}

	_, err = svc.Create(ctx, products.CreateRequest{SKU: "SKU-200", Name: "کالای سوم"})
	if err == nil {
		t.Fatal("expected duplicate SKU error")
	}
	if !domainerrors.Is(err, domainerrors.CodeConflict) {
		t.Fatalf("expected conflict code for SKU, got %v", err)
	}
}

// PROD-004: تغییر قیمت تاریخچه را حفظ می‌کند و قیمت جاری را به‌روز می‌کند
func TestSetPriceKeepsHistory(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := products.New(db)
	ctx := context.Background()

	p, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-300", Name: "چای", SalePrice: 100000,
		Barcodes: []products.BarcodeInput{{Barcode: "62601023", Type: "ean8"}},
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	// قیمت جدید از همین لحظه معتبر می‌شود؛ قیمت قبلی بسته می‌ماند.
	if err := svc.SetPrice(ctx, p.ID, p.UnitRowID, "sale", 120000, time.Now().UTC()); err != nil {
		t.Fatalf("cannot set price: %v", err)
	}

	var rows, open int
	if err := db.QueryRow(`SELECT COUNT(*) FROM product_prices WHERE product_id = ?`, p.ID).Scan(&rows); err != nil {
		t.Fatalf("cannot count prices: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM product_prices WHERE product_id = ? AND valid_until IS NULL`, p.ID).Scan(&open); err != nil {
		t.Fatalf("cannot count open prices: %v", err)
	}
	if rows != 2 || open != 1 {
		t.Fatalf("expected 2 price rows with 1 open, got %d/%d", rows, open)
	}

	// زمان اعتبار معکوس باید رد شود
	if err := svc.SetPrice(ctx, p.ID, p.UnitRowID, "sale", 130000, time.Now().UTC().Add(-time.Hour)); err == nil {
		t.Fatal("expected error for price effective before current price")
	}

	m, err := svc.LookupByBarcode(ctx, "62601023")
	if err != nil {
		t.Fatalf("cannot lookup: %v", err)
	}
	if m.SalePrice != 120000 {
		t.Fatalf("expected current price 120000, got %d", m.SalePrice)
	}
}

// PROD-005: ضریب تبدیل واحد باید کسر مثبت باشد
func TestAddUnitConversionValidation(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := products.New(db)
	ctx := context.Background()

	p, err := svc.Create(ctx, products.CreateRequest{SKU: "SKU-400", Name: "کنسرو"})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	if _, err := svc.AddUnit(ctx, p.ID, "unit-kg", 0, 1, nil, nil); err == nil {
		t.Fatal("expected invalid conversion factor error")
	}
	if _, err := svc.AddUnit(ctx, p.ID, "unit-kg", 1, 0, nil, nil); err == nil {
		t.Fatal("expected invalid denominator error")
	}
	// کارتن ۲۴ عددی
	if _, err := svc.AddUnit(ctx, p.ID, "unit-kg", 24, 1, nil, nil); err != nil {
		t.Fatalf("cannot add unit: %v", err)
	}
	if _, err := svc.AddUnit(ctx, p.ID, "unit-kg", 24, 1, nil, nil); err == nil {
		t.Fatal("expected duplicate unit error")
	}
}

// PROD-006: کالای غیرفعال از جست‌وجوی بارکد حذف می‌شود
func TestDeactivatedProductNotResolvableByBarcode(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := products.New(db)
	ctx := context.Background()

	p, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-500", Name: "روغن",
		Barcodes: []products.BarcodeInput{{Barcode: "SKU-INTERNAL-9", Type: "internal"}},
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	if err := svc.Deactivate(ctx, p.ID); err != nil {
		t.Fatalf("cannot deactivate: %v", err)
	}
	if _, err := svc.LookupByBarcode(ctx, "SKU-INTERNAL-9"); err == nil {
		t.Fatal("expected not-found for deactivated product")
	}
}
