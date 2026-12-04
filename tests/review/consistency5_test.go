// Package review — آزمون‌های بازبینی (دور پنجم): تغییرناپذیری ارزش انبار،
// بارکد، و ثبت در دوره بسته.
package review_test

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-020: در یک توالی تصادفی خرید/فروش/برگشت، ارزش انبار باید همیشه با
// مانده حساب ۱۳۰۱ برابر باشد و دفتر کل متوازن بماند (ریسک R-02).
func TestStockValueMatchesLedgerAcrossRandomOperations(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	productsIDs := []string{
		testsupport.CreateProduct(t, db, "SKU-RND-A", "کالای الف", costing.MethodMovingAverage),
		testsupport.CreateProduct(t, db, "SKU-RND-B", "کالای ب", costing.MethodFIFO),
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	customerID := testsupport.CreateCustomer(t, db, "مشتری")

	rng := rand.New(rand.NewSource(20261203))
	purchasingSvc := purchasing.New(db)
	salesSvc := sales.New(db)

	for step := 0; step < 40; step++ {
		productID := productsIDs[rng.Intn(len(productsIDs))]
		quantity := int64(rng.Intn(5) + 1)
		unitPrice := int64(rng.Intn(20)+1) * 5000
		discount := int64(rng.Intn(3)) * 1000

		switch rng.Intn(3) {
		case 0, 1: // خرید
			if _, err := purchasingSvc.Post(ctx, purchasing.PurchaseRequest{
				SupplierID:    supplierID,
				FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{
					ProductID: productID, Quantity: quantity,
					UnitPrice: unitPrice, LineDiscount: discount,
				}},
				PaidTotal: 0,
			}); err != nil {
				t.Fatalf("step %d purchase failed: %v", step, err)
			}
		case 2: // فروش
			if _, err := salesSvc.Post(ctx, sales.SaleRequest{
				CustomerID:    customerID,
				FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{
					ProductID: productID, Quantity: quantity, UnitPrice: unitPrice * 2,
				}},
				PaidTotal: 0,
			}); err != nil {
				t.Fatalf("step %d sale failed: %v", step, err)
			}
		}

		assertStockMatchesLedger(t, db, productsIDs, step)
	}
}

// assertStockMatchesLedger ارزش انبار همه کالاها را با مانده حساب ۱۳۰۱ می‌سنجد.
func assertStockMatchesLedger(t *testing.T, db *sql.DB, productIDs []string, step int) {
	t.Helper()
	ctx := context.Background()
	var stockValue int64
	for _, id := range productIDs {
		_, value, err := costing.New(db).StockValue(ctx, id)
		if err != nil {
			t.Fatalf("step %d: cannot read stock value: %v", step, err)
		}
		stockValue += value
	}

	var ledger int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(debit), 0) - COALESCE(SUM(credit), 0)
		   FROM journal_lines WHERE account_code = '1301'`).Scan(&ledger); err != nil {
		t.Fatalf("step %d: cannot read inventory account: %v", step, err)
	}
	if stockValue != ledger {
		t.Fatalf("step %d: stock value %d != inventory account 1301 %d", step, stockValue, ledger)
	}

	var debit, credit int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0) FROM journal_lines`).
		Scan(&debit, &credit); err != nil {
		t.Fatalf("step %d: cannot read ledger totals: %v", step, err)
	}
	if debit != credit {
		t.Fatalf("step %d: ledger unbalanced: %d vs %d", step, debit, credit)
	}
}

// REVIEW-021: اعتبارسنجی بارکد و یکتایی آن
func TestBarcodeValidationAndUniqueness(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)

	// EAN-13 با رقم کنترل نادرست
	if _, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-BC-1", Name: "کالا", BaseUnitID: "unit-piece", CostMethod: "moving_average",
		Barcodes: []products.BarcodeInput{{Barcode: "6260109999996", Type: "ean13"}},
	}); err == nil {
		t.Fatal("expected invalid EAN-13 check digit to be rejected")
	}

	// EAN-13 درست
	p, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-BC-2", Name: "کالا", BaseUnitID: "unit-piece", CostMethod: "moving_average",
		Barcodes: []products.BarcodeInput{{Barcode: "6260109999993", Type: "ean13"}},
	})
	if err != nil {
		t.Fatalf("valid barcode rejected: %v", err)
	}
	if p.ID == "" {
		t.Fatal("product must be created")
	}

	// همان بارکد برای کالای دیگر → تعارض
	if _, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-BC-3", Name: "کالای دیگر", BaseUnitID: "unit-piece", CostMethod: "moving_average",
		Barcodes: []products.BarcodeInput{{Barcode: "6260109999993", Type: "ean13"}},
	}); err == nil {
		t.Fatal("expected duplicate barcode to be rejected")
	}

	// جست‌وجو با بارکد
	m, err := svc.LookupByBarcode(ctx, "6260109999993")
	if err != nil {
		t.Fatalf("lookup failed: %v", err)
	}
	if m.ProductID != p.ID {
		t.Fatalf("lookup returned wrong product: %s", m.ProductID)
	}

	// بارکد داخلی دلخواه
	if _, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-BC-4", Name: "کالای داخلی", BaseUnitID: "unit-piece", CostMethod: "moving_average",
		Barcodes: []products.BarcodeInput{{Barcode: "INT-0001", Type: "internal"}},
	}); err != nil {
		t.Fatalf("internal barcode rejected: %v", err)
	}
}

// REVIEW-022: ثبت سند در دوره بسته باید رد شود و هیچ اثری نگذارد.
func TestPostingIntoClosedPeriodRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV22", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	if _, err := db.Exec(`UPDATE fiscal_periods SET status = 'closed' WHERE id = ?`, testsupport.PeriodID); err != nil {
		t.Fatalf("cannot close period: %v", err)
	}

	var salesBefore int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales`).Scan(&salesBefore); err != nil {
		t.Fatalf("cannot count sales: %v", err)
	}

	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err == nil {
		t.Fatal("expected posting into a closed period to fail")
	}

	var salesAfter int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sales`).Scan(&salesAfter); err != nil {
		t.Fatalf("cannot count sales: %v", err)
	}
	if salesAfter != salesBefore {
		t.Fatalf("failed posting must leave no document: %d -> %d", salesBefore, salesAfter)
	}

	var qty int64
	if err := db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ?`, productID).Scan(&qty); err != nil {
		t.Fatalf("cannot read stock: %v", err)
	}
	if qty != 5 {
		t.Fatalf("stock must stay 5 after rejected posting, got %d", qty)
	}
	_ = fmt.Sprint
}
