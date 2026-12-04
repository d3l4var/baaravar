package review

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-064: سود دسته، برگشت از فروش را کم می‌کند.
func TestCategoryProfitSubtractsReturns(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	rep := reporting.New(db)

	categoryID := testsupport.CreateCategory(t, db, "CAT-RV64", "لبنیات")
	productID := testsupport.CreateProduct(t, db, "SKU-RV64", "ماست", "moving_average")
	if _, err := db.Exec(`UPDATE products SET category_id = ? WHERE id = ?`, categoryID, productID); err != nil {
		t.Fatalf("cannot assign category: %v", err)
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 40000}},
		PaidTotal: 400000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 6, UnitPrice: 70000}},
		PaidTotal:     420000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	// برگشت ۲ عدد
	if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{
			SaleItemID:    firstSaleItemID(t, db, sale.SaleID),
			Quantity:      2,
			QualityStatus: "sellable",
		}},
	}); err != nil {
		t.Fatalf("cannot return: %v", err)
	}

	rows, err := rep.ProfitByCategory(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot compute category profit: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 category row, got %d", len(rows))
	}
	r := rows[0]
	if r.CategoryName != "لبنیات" {
		t.Fatalf("unexpected category %q", r.CategoryName)
	}
	// ۴ عدد باقی‌مانده: ۴×۷۰٬۰۰۰ = ۲۸۰٬۰۰۰ درآمد، ۴×۴۰٬۰۰۰ = ۱۶۰٬۰۰۰ بهای تمام‌شده
	if r.QuantitySold != 4 || r.Revenue != 280000 || r.COGS != 160000 || r.GrossProfit != 120000 {
		t.Fatalf("unexpected category profit: %+v", r)
	}
}

// REVIEW-065: گروه‌بندی ماهانه بر اساس ماه شمسی است، نه میلادی.
func TestMonthlySalesGroupsByJalaliMonth(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	rep := reporting.New(db)

	productID := testsupport.CreateProduct(t, db, "SKU-RV65", "کالا", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: "2026-11-01",
		Items:     []purchasing.Item{{ProductID: productID, Quantity: 20, UnitPrice: 10000}},
		PaidTotal: 200000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	// ۲۰۲۶-۱۱-۲۰ در آبان (۱۴۰۵/۰۸) و ۲۰۲۶-۱۱-۲۵ در آذر (۱۴۰۵/۰۹)
	for _, date := range []string{"2026-11-20", "2026-11-25"} {
		if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
			FinancialDate: date,
			Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
			PaidTotal:     20000,
		}); err != nil {
			t.Fatalf("cannot sell on %s: %v", date, err)
		}
	}
	_ = customerID

	rows, err := rep.MonthlySales(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot compute monthly sales: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 jalali months, got %d: %+v", len(rows), rows)
	}
	if rows[0].Key != "1405/08" || rows[1].Key != "1405/09" {
		t.Fatalf("unexpected month keys: %+v", rows)
	}
	if rows[0].Revenue != 20000 || rows[1].Revenue != 20000 {
		t.Fatalf("unexpected revenues: %+v", rows)
	}
	if rows[0].Label == "" || rows[1].Label == "" {
		t.Fatalf("month labels missing: %+v", rows)
	}
}

// firstSaleItemID نخستین قلم فروش را برمی‌گرداند.
func firstSaleItemID(t *testing.T, db *sql.DB, saleID string) string {
	t.Helper()
	var id string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? ORDER BY line_order LIMIT 1`,
		saleID).Scan(&id); err != nil {
		t.Fatalf("cannot find sale item: %v", err)
	}
	return id
}
