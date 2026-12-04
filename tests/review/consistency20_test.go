package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-062: پیشنهاد تأمین‌کننده — اولویت با تأمین‌کننده پیش‌فرض کالا،
// و در نبود آن، آخرین تأمین‌کننده‌ای که این کالا را فروخته است (PRD §4.4).
func TestLowStockSupplierSuggestion(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	rep := reporting.New(db)

	// تأمین‌کننده اول و دوم با شماره تماس
	firstID := testsupport.CreateSupplier(t, db, "تأمین‌کننده اول")
	secondID := testsupport.CreateSupplier(t, db, "تأمین‌کننده دوم")
	if _, err := db.Exec(`UPDATE contacts SET phone = ? WHERE id = ?`, "02111111111", firstID); err != nil {
		t.Fatalf("cannot set phone: %v", err)
	}
	if _, err := db.Exec(`UPDATE contacts SET mobile = ? WHERE id = ?`, "09120000000", secondID); err != nil {
		t.Fatalf("cannot set mobile: %v", err)
	}

	// کالا بدون تأمین‌کننده پیش‌فرض
	productID := testsupport.CreateProduct(t, db, "SKU-RV62", "کالا", "moving_average")
	if _, err := db.Exec(`UPDATE products SET min_stock = 10 WHERE id = ?`, productID); err != nil {
		t.Fatalf("cannot set min stock: %v", err)
	}

	// خرید از تأمین‌کننده اول (تاریخ قدیمی‌تر) و دوم (جدیدتر)
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: firstID, FinancialDate: "2026-06-01",
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 10000}},
		PaidTotal: 20000,
	}); err != nil {
		t.Fatalf("cannot purchase from first: %v", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: secondID, FinancialDate: "2026-06-05",
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 12000}},
		PaidTotal: 12000,
	}); err != nil {
		t.Fatalf("cannot purchase from second: %v", err)
	}

	// موجودی ۳ < حداقل ۱۰ → پیشنهاد باید آخرین تأمین‌کننده (دوم) باشد
	low, err := rep.LowStock(ctx)
	if err != nil {
		t.Fatalf("cannot compute low stock: %v", err)
	}
	if len(low) != 1 {
		t.Fatalf("expected 1 low stock row, got %d", len(low))
	}
	if low[0].SupplierName != "تأمین‌کننده دوم" {
		t.Fatalf("expected last purchase supplier, got %q", low[0].SupplierName)
	}
	if low[0].SupplierPhone != "09120000000" {
		t.Fatalf("expected mobile fallback for phone, got %q", low[0].SupplierPhone)
	}

	// تعیین تأمین‌کننده پیش‌فرض → باید بر آخرین خرید اولویت داشته باشد
	if _, err := db.Exec(`UPDATE products SET default_supplier_id = ? WHERE id = ?`, firstID, productID); err != nil {
		t.Fatalf("cannot set default supplier: %v", err)
	}
	low, err = rep.LowStock(ctx)
	if err != nil {
		t.Fatalf("cannot compute low stock: %v", err)
	}
	if low[0].SupplierName != "تأمین‌کننده اول" {
		t.Fatalf("default supplier must win, got %q", low[0].SupplierName)
	}
	if low[0].SupplierPhone != "02111111111" {
		t.Fatalf("expected phone, got %q", low[0].SupplierPhone)
	}
}

// REVIEW-063: کالای بدون سابقه خرید و بدون تأمین‌کننده، پیشنهاد خالی دارد
// ولی از گزارش حذف نمی‌شود.
func TestLowStockWithoutSupplierStillReported(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	created, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-RV63", Name: "کالای بدون تأمین‌کننده", BaseUnitID: "unit-kg",
		CostMethod: "moving_average", MinStock: 5,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	_ = created

	low, err := reporting.New(db).LowStock(ctx)
	if err != nil {
		t.Fatalf("cannot compute low stock: %v", err)
	}
	if len(low) != 1 {
		t.Fatalf("expected 1 row, got %d", len(low))
	}
	if low[0].SupplierName != "" || low[0].SupplierPhone != "" {
		t.Fatalf("expected empty suggestion, got %q / %q", low[0].SupplierName, low[0].SupplierPhone)
	}
}
