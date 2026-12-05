package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/categories"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-097: جست‌وجوی کالا با نام/کد/بارکد کار می‌کند و فقط کالاهای فعال را
// برمی‌گرداند؛ جزئیات کالا موجودی و ردیف واحد پایه را دارد.
func TestProductSearchAndDetail(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)

	id := testsupport.CreateProduct(t, db, "SKU-SRCH-1", "شیر پرچرب یک لیتری", "moving_average")
	other := testsupport.CreateProduct(t, db, "SKU-SRCH-2", "ماست کم‌چرب", "moving_average")
	_ = other
	if _, err := db.Exec(
		`INSERT INTO product_barcodes (id, product_id, product_unit_id, barcode, barcode_type, is_primary, created_at)
		 SELECT 'bc-srch-1', ?, pu.id, '6260102345674', 'ean13', 1, 0
		   FROM product_units pu WHERE pu.product_id = ? AND pu.is_base = 1`, id, id); err != nil {
		t.Fatalf("cannot seed barcode: %v", err)
	}

	cases := []struct {
		q    string
		want int
	}{
		{"شیر", 1},
		{"SKU-SRCH", 2},
		{"6260102", 1},
		{"ماست", 1},
		{"چیزی که نیست", 0},
		{"ش", 0}, // کمتر از دو نویسه جست‌وجو نمی‌شود
	}
	for _, c := range cases {
		got, err := svc.Search(ctx, c.q, 10)
		if err != nil {
			t.Fatalf("search %q failed: %v", c.q, err)
		}
		if len(got) != c.want {
			t.Fatalf("search %q: want %d results, got %d", c.q, c.want, len(got))
		}
	}

	d, err := svc.Detail(ctx, id)
	if err != nil {
		t.Fatalf("cannot load detail: %v", err)
	}
	if d.Name != "شیر پرچرب یک لیتری" || d.Barcode != "6260102345674" {
		t.Fatalf("unexpected detail: %+v", d)
	}
	if d.BaseUnitRowID == "" {
		t.Fatal("detail must expose base unit row id for price updates")
	}

	// کالای غیرفعال در جست‌وجو نمی‌آید
	if err := svc.Deactivate(ctx, id); err != nil {
		t.Fatalf("cannot deactivate: %v", err)
	}
	got, err := svc.Search(ctx, "شیر", 10)
	if err != nil {
		t.Fatalf("search after deactivate: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("deactivated product must not appear in search, got %d", len(got))
	}
}

// REVIEW-098: ویرایش کالا (نام/دسته/حداقل موجودی/انقضا) و حذف دسته‌بندی با
// محدودیت کالای فعال.
func TestProductUpdateAndCategoryDelete(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)
	catSvc := categories.New(db)

	id := testsupport.CreateProduct(t, db, "SKU-UPD-1", "کالای ویرایشی", "moving_average")
	cat, err := catSvc.Create(ctx, "CAT-UPD", "دسته ویرایشی", "")
	if err != nil {
		t.Fatalf("cannot create category: %v", err)
	}

	name := "نام تازه"
	catID := cat.ID
	minStock := int64(7)
	expiry := "2027-01-20"
	if err := svc.Update(ctx, id, products.UpdateRequest{
		Name: &name, CategoryID: &catID, MinStock: &minStock, ExpiryDate: &expiry,
	}); err != nil {
		t.Fatalf("cannot update product: %v", err)
	}
	d, err := svc.Detail(ctx, id)
	if err != nil {
		t.Fatalf("cannot load detail: %v", err)
	}
	if d.Name != name || d.CategoryID != cat.ID || d.MinStock != 7 || d.ExpiryDate != expiry {
		t.Fatalf("update not applied: %+v", d)
	}

	// دسته‌بندی دارای کالای فعال حذف نمی‌شود
	if err := catSvc.Delete(ctx, cat.ID); err == nil {
		t.Fatal("deleting a category with active products must fail")
	}

	// پس از حذف کالا، دسته‌بندی قابل حذف است
	if err := svc.Deactivate(ctx, id); err != nil {
		t.Fatalf("cannot deactivate: %v", err)
	}
	if err := catSvc.Delete(ctx, cat.ID); err != nil {
		t.Fatalf("deleting empty category must succeed: %v", err)
	}
	list, err := catSvc.List(ctx)
	if err != nil {
		t.Fatalf("cannot list categories: %v", err)
	}
	for _, c := range list {
		if c.ID == cat.ID {
			t.Fatal("deleted category must not appear in list")
		}
	}

	// تاریخ انقضای نامعتبر رد می‌شود
	bad := "1405/01/01"
	if err := svc.Update(ctx, id, products.UpdateRequest{ExpiryDate: &bad}); err == nil {
		t.Fatal("invalid expiry date must be rejected")
	}
}
