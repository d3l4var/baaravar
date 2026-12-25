package reconcile_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func columnExists(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatalf("pragma_table_info(%s): %v", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		if name == column {
			return true
		}
	}
	return false
}

// TestADR005LocationValuationGapTripwire سند اجرایی شکاف ADR-005 است: مقدار
// فیزیکی هر مکان درست است، اما ارزش‌گذاری محصول‌محور است؛ فروش از loc-main وقتی
// موجودی همان مکان صفر است، ارزش قرنطینه را مصرف می‌کند و به جای ثبت کسری موقت
// مکان‌محور، دارایی قرنطینه را از ۱۳۰۱ خارج می‌کند.
//
// سناریو (FIFO): خرید ۲×۱۰۰، فروش ۱، برگشت ۱ معیوب (قرنطینه)، فروش ۱، سپس فروش ۱
// دیگر از loc-main در حالی که loc-main صفر و loc-quarantine یک واحد است.
// رفتار فعلی (سبد محصول‌محور): موجودی قرنطینه به فروش loc-main می‌رود →
// COGS=100، ۱۳۰۱=۰ و loc-main=-1.
// انتظار ADR-005: فروش loc-main نباید هرگز ارزش قرنطینه را مصرف کند → کسری موقت
// مکان‌محور برای loc-main، ۱۳۰۱=۱۰۰ (فقط قرنطینه) و COGS بدون بهای قطعی.
//
// این آزمون tripwire است: با پیاده‌سازی مکان‌محور، این اعداد تغییر می‌کنند و آزمون
// باید با ادعاهای تفکیک‌شدهٔ ADR-005 جایگزین شود.
func TestADR005LocationValuationGapTripwire(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	// شکاف ساختاری: جدول‌های ارزش‌گذاری ستون مکان ندارند.
	if columnExists(t, db, "cost_layers", "stock_location_id") {
		t.Fatal("cost_layers.stock_location_id اضافه شده است؛ آزمون‌های مکان‌محور ADR-005 را جایگزین کنید")
	}
	if columnExists(t, db, "moving_average_values", "stock_location_id") {
		t.Fatal("moving_average_values.stock_location_id اضافه شده است؛ آزمون‌های مکان‌محور ADR-005 را جایگزین کنید")
	}

	productID := testsupport.CreateProduct(t, db, "SKU-REC-ADR005", "کالای ADR-005", costing.MethodFIFO)
	customerID := testsupport.CreateCustomer(t, db, "مشتری ADR-005")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ADR-005")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100}},
	}); err != nil {
		t.Fatalf("purchase: %v", err)
	}
	firstSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	})
	if err != nil {
		t.Fatalf("first sale: %v", err)
	}
	if firstSale.Cost != 100 {
		t.Fatalf("first FIFO sale cost = %d, want 100", firstSale.Cost)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, firstSale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("load sale item: %v", err)
	}
	ret, err := sales.New(db).Return(ctx, sales.ReturnRequest{
		SaleID: firstSale.SaleID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "defective"}},
	})
	if err != nil {
		t.Fatalf("defective return: %v", err)
	}
	if ret.RecoveredCost != 100 {
		t.Fatalf("recovered cost = %d, want 100", ret.RecoveredCost)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	}); err != nil {
		t.Fatalf("second sale (main goes to zero, quarantine still holds one): %v", err)
	}
	testsupport.AssertInvariants(t, db)

	// فروش سوم از loc-main با موجودی صفرِ همان مکان و یک واحد در قرنطینه.
	thirdSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 200}},
	})
	if err != nil {
		t.Fatalf("third sale from empty loc-main: %v", err)
	}
	if thirdSale.Cost != 100 {
		t.Fatalf("current pooled cost consuming quarantine = %d, want 100 (ADR-005 forbids consuming quarantine valuation)", thirdSale.Cost)
	}
	if got := glNetOf(t, db, "1301"); got != 0 {
		t.Fatalf("1301 under pooled valuation = %d, want 0 (quarantine asset drained) — ADR-005 requires 100 retained", got)
	}

	var mainQty, quarantineQty int64
	if err := db.QueryRow(`SELECT COALESCE(quantity_balance,0) FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&mainQty); err != nil {
		t.Fatalf("main qty: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(quantity_balance,0) FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-quarantine'`, productID).Scan(&quarantineQty); err != nil {
		t.Fatalf("quarantine qty: %v", err)
	}
	if mainQty != -1 || quarantineQty != 1 {
		t.Fatalf("physical qty main/quarantine = %d/%d, want -1/1", mainQty, quarantineQty)
	}
	testsupport.AssertInvariants(t, db)
}
