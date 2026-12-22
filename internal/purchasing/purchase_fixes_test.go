package purchasing_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// PUR-001: پرداخت کامل فاکتور شامل مالیات و هزینه جانبی باید پذیرفته شود؛
// اعتبارسنجی قبلی سقف پرداخت را بدون مالیات و هزینه جانبی حساب می‌کرد.
func TestPurchasePaidTotalValidatedAgainstFinalTotal(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	for _, kv := range [][2]string{{"enabled", "1"}, {"rate_bp", "900"}} {
		if _, err := db.Exec(
			`INSERT INTO settings (id, category, key, value, created_at, updated_at)
			 VALUES (?, 'tax', ?, ?, 1, 1)
			 ON CONFLICT(category, key) DO UPDATE SET value = excluded.value`,
			"set-tax-"+kv[0], kv[0], kv[1]); err != nil {
			t.Fatalf("cannot seed tax setting: %v", err)
		}
	}
	productID := testsupport.CreateProduct(t, db, "SKU-PUR-TAX", "کالای مالیاتی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	// 100,000 + 9% مالیات (9,000) + 5,000 هزینه جانبی = 114,000
	res, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		LandedCost:    5000,
		PaidTotal:     114000,
	})
	if err != nil {
		t.Fatalf("full payment including tax and landed cost must be accepted: %v", err)
	}
	if res.Paid != 114000 || res.Due != 0 {
		t.Fatalf("unexpected paid/due: paid=%d due=%d", res.Paid, res.Due)
	}
	// ارزش انبار باید 100,000 + 5,000 هزینه جانبی باشد (مالیات ورودی جدا است).
	_, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if value != 105000 {
		t.Fatalf("stock value = %d, want 105000", value)
	}

	// پرداخت بیش از مبلغ نهایی باید رد شود.
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
		LandedCost:    5000,
		PaidTotal:     114001,
	}); err == nil {
		t.Fatal("payment above final invoice total must be rejected")
	}
}

// PUR-002: اگر ارزش خالص اقلام صفر باشد (تخفیف کامل)، هزینه جانبی نباید حذف
// شود؛ باید سرشکن و در ارزش انبار و دفتر کل لحاظ شود.
func TestLandedCostAllocatedWhenNetItemValueIsZero(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-PUR-FREE", "کالای هدیه", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{
			ProductID: productID, Quantity: 2, UnitPrice: 50000, LineDiscount: 100000,
		}},
		LandedCost: 30000,
	}); err != nil {
		t.Fatalf("purchase with fully discounted item and landed cost failed: %v", err)
	}

	var allocated int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(landed_cost_allocated), 0) FROM purchase_items`).Scan(&allocated); err != nil {
		t.Fatalf("cannot sum landed cost: %v", err)
	}
	if allocated != 30000 {
		t.Fatalf("landed cost allocated = %d, want 30000", allocated)
	}
	_, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if value != 30000 {
		t.Fatalf("stock value = %d, want 30000 (landed cost must be capitalized)", value)
	}
	ledger, err := accounting.New(db).Balance(ctx, "1301", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read inventory ledger: %v", err)
	}
	if ledger != 30000 {
		t.Fatalf("inventory ledger 1301 = %d, want 30000", ledger)
	}
}
