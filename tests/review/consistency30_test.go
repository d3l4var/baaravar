package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/stocktake"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-089: انبارگردانی — پیش‌نویس بی‌اثر، مغایرت‌ها با قطعی‌سازی به سند
// تعدیل تبدیل می‌شوند و موجودی/ارزش انبار با ۱۳۰۱ هم‌خوان می‌ماند.
func TestStocktakeDraftAndPost(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	a := testsupport.CreateProduct(t, db, "SKU-RV89-A", "کالای الف", "moving_average")
	b := testsupport.CreateProduct(t, db, "SKU-RV89-B", "کالای ب", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ۸۹")

	// موجودی اولیه: الف ۱۰، ب ۵ (با قیمت ۱۰٬۰۰۰)
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{
			{ProductID: a, Quantity: 10, UnitPrice: 10000},
			{ProductID: b, Quantity: 5, UnitPrice: 10000},
		},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := stocktake.New(db)
	d, err := svc.Create(ctx, testsupport.FinancialDate, "شمارش پایان ماه")
	if err != nil {
		t.Fatalf("cannot create stocktake: %v", err)
	}
	if d.Header.Status != "draft" {
		t.Fatalf("new stocktake must be draft, got %s", d.Header.Status)
	}
	if len(d.Items) < 2 {
		t.Fatalf("stocktake must snapshot products, got %d items", len(d.Items))
	}

	// پیش‌نویس نباید موجودی را تغییر دهد
	var qtyBefore int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, a).
		Scan(&qtyBefore); err != nil {
		t.Fatalf("cannot read qty: %v", err)
	}

	// شمارش: الف ۷ (کسری ۳)، ب ۸ (اضافه‌شمارش ۳)
	if err := svc.SetCount(ctx, d.Header.ID, a, 7); err != nil {
		t.Fatalf("cannot set count A: %v", err)
	}
	if err := svc.SetCount(ctx, d.Header.ID, b, 8); err != nil {
		t.Fatalf("cannot set count B: %v", err)
	}
	d, err = svc.Detail(ctx, d.Header.ID)
	if err != nil {
		t.Fatalf("cannot reload: %v", err)
	}
	if d.Header.DiffCount != 2 {
		t.Fatalf("expected 2 differences, got %d", d.Header.DiffCount)
	}

	var qtyAfterDraft int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, a).
		Scan(&qtyAfterDraft); err != nil {
		t.Fatalf("cannot read qty: %v", err)
	}
	if qtyAfterDraft != qtyBefore {
		t.Fatalf("draft must not change stock: %d -> %d", qtyBefore, qtyAfterDraft)
	}

	posted, err := svc.Post(ctx, d.Header.ID, "")
	if err != nil {
		t.Fatalf("cannot post stocktake: %v", err)
	}
	if posted.Header.Status != "posted" {
		t.Fatalf("stocktake must be posted, got %s", posted.Header.Status)
	}

	var qtyA, qtyB int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, a).
		Scan(&qtyA); err != nil {
		t.Fatalf("cannot read qty A: %v", err)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_delta),0) FROM stock_movements WHERE product_id = ?`, b).
		Scan(&qtyB); err != nil {
		t.Fatalf("cannot read qty B: %v", err)
	}
	if qtyA != 7 || qtyB != 8 {
		t.Fatalf("stock must match counted quantities (7/8), got %d/%d", qtyA, qtyB)
	}

	// ارزش انبار باید با ۱۳۰۱ برابر بماند
	stock, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	var stockValue int64
	for _, r := range stock {
		stockValue += r.Value
	}
	var inv int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1301' AND je.status='posted'`).Scan(&inv); err != nil {
		t.Fatalf("cannot read 1301: %v", err)
	}
	if stockValue != inv {
		t.Fatalf("stock value (%d) must equal 1301 (%d)", stockValue, inv)
	}

	// قطعی‌سازی دوباره باید رد شود
	if _, err := svc.Post(ctx, d.Header.ID, ""); err == nil {
		t.Fatal("posting a posted stocktake must be rejected")
	}
}

// REVIEW-090: شمارش بدون مغایرت هیچ سند تعدیلی صادر نمی‌کند.
func TestStocktakeNoDifferences(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV90", "کالا", "moving_average")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    testsupport.CreateSupplier(t, db, "تأمین‌کننده ۹۰"),
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := stocktake.New(db)
	d, err := svc.Create(ctx, testsupport.FinancialDate, "")
	if err != nil {
		t.Fatalf("cannot create: %v", err)
	}
	var before int
	if err := db.QueryRow(`SELECT COUNT(*) FROM stock_documents`).Scan(&before); err != nil {
		t.Fatalf("cannot count docs: %v", err)
	}
	if _, err := svc.Post(ctx, d.Header.ID, ""); err != nil {
		t.Fatalf("cannot post: %v", err)
	}
	var after int
	if err := db.QueryRow(`SELECT COUNT(*) FROM stock_documents`).Scan(&after); err != nil {
		t.Fatalf("cannot count docs: %v", err)
	}
	if after != before {
		t.Fatalf("no differences must create no stock document, %d -> %d", before, after)
	}
}
