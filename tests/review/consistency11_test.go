// Package review — آزمون‌های بازبینی (دور یازدهم): انتخاب واحد در اسناد
package review_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-039: فروش بر حسب واحد غیرپایه باید مقدار را دقیق به واحد پایه
// تبدیل کند و ارزش انبار را با دفتر هم‌خوان نگه دارد.
func TestSaleInNonBaseUnit(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	// کالا با واحد پایه «گرم» و بسته ۹۰۰ گرمی (ضریب ۹۰۰/۱)
	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-RV39", Name: "شکر بسته‌ای", BaseUnitID: "unit-gram",
		CostMethod: "moving_average", MinStock: 0,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	pkgRowID, err := products.New(db).AddUnit(ctx, p.ID, "unit-piece", 900, 1, nil, nil)
	if err != nil {
		t.Fatalf("cannot add package unit: %v", err)
	}

	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	// خرید ۵٬۰۰۰ گرم به قیمت ۱۰۰ ریال هر گرم
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{
			ProductID: p.ID, Quantity: 5000, UnitPrice: 100,
		}},
		PaidTotal: 500000,
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	// فروش ۲ بسته ۹۰۰ گرمی به قیمت ۱۵۰٬۰۰۰ هر بسته
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{
			ProductID: p.ID, ProductUnitID: pkgRowID, Quantity: 2, UnitPrice: 150000,
		}},
		PaidTotal: 300000,
	})
	if err != nil {
		t.Fatalf("sale in package unit failed: %v", err)
	}
	if sale.Total != 300000 {
		t.Fatalf("expected total 300000, got %d", sale.Total)
	}
	if sale.Cost != 180000 { // ۱٬۸۰۰ گرم × ۱۰۰
		t.Fatalf("expected COGS 180000 (1800 g), got %d", sale.Cost)
	}

	// موجودی پایه: ۵٬۰۰۰ − ۱٬۸۰۰ = ۳٬۲۰۰ گرم
	var qty int64
	if err := db.QueryRow(
		`SELECT quantity_balance FROM stock_balances
		  WHERE product_id = ? AND stock_location_id = 'loc-main'`, p.ID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 3200 {
		t.Fatalf("expected 3200 base units left, got %d", qty)
	}

	// قلم سند باید واحد انتخابی و مقدار پایه را ثبت کرده باشد
	var unitName string
	var qtyBase int64
	if err := db.QueryRow(
		`SELECT unit_name_snapshot, quantity_base FROM sale_items WHERE sale_id = ?`, sale.SaleID).
		Scan(&unitName, &qtyBase); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}
	if unitName != "عدد" {
		t.Fatalf("expected unit snapshot عدد, got %s", unitName)
	}
	if qtyBase != 1800 {
		t.Fatalf("expected quantity_base 1800, got %d", qtyBase)
	}

	// ارزش انبار == مانده ۱۳۰۱
	_, value, err := costing.New(db).StockValue(ctx, p.ID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	var ledger int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(debit),0)-COALESCE(SUM(credit),0) FROM journal_lines WHERE account_code='1301'`).
		Scan(&ledger); err != nil {
		t.Fatalf("cannot read ledger: %v", err)
	}
	if value != ledger {
		t.Fatalf("stock value %d != ledger %d", value, ledger)
	}
}

// REVIEW-040: مقدار غیرقابل تبدیل دقیق باید رد شود (مثلاً ۱ بسته از کالای
// با ضریب ۱/۳).
func TestInexactUnitConversionRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-RV40", Name: "کالا", BaseUnitID: "unit-gram",
		CostMethod: "moving_average",
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}
	// بسته ۱ گرمی از ۳ (ضریب 1/3) → ۲ بسته = 0.66 گرم، غیرصحیح
	rowID, err := products.New(db).AddUnit(ctx, p.ID, "unit-piece", 1, 3, nil, nil)
	if err != nil {
		t.Fatalf("cannot add unit: %v", err)
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: p.ID, Quantity: 100, UnitPrice: 10}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{
			ProductID: p.ID, ProductUnitID: rowID, Quantity: 2, UnitPrice: 1000,
		}},
		PaidTotal: 2000,
	}); err == nil {
		t.Fatal("inexact unit conversion must be rejected")
	}
}
