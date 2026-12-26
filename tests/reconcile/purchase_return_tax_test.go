package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// پورت P0-0051/0052: مالیات ورودی هر قلم برگشت خرید در purchase_return_items
// ذخیره می‌شود، برگشت‌های جزئی سهم تجمعی را دقیق تقسیم می‌کنند (بدون گم‌شدن
// ریال) و پس از برگشت کامل، ۲۲۰۰ به صفر می‌رسد.
func TestPurchaseReturnTaxStoredPerItemAndReversed(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-PRT", "کالای مالیات برگشت خرید", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده PRT")
			for _, stmt := range []string{
				`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`,
				`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`,
			} {
				if _, err := db.ExecContext(ctx, stmt); err != nil {
					t.Fatalf("enable tax: %v", err)
				}
			}

			// خرید ۳ واحد ۱۰۰٬۰۰۰ + مالیات ۹٪ = ۲۷٬۰۰۰ → جمع ۳۲۷٬۰۰۰
			purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 100000}},
			})
			if err != nil {
				t.Fatalf("purchase: %v", err)
			}
			if purchase.Total != 327000 {
				t.Fatalf("purchase total = %d, want 327000", purchase.Total)
			}
			var itemID string
			if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
				t.Fatalf("load purchase item: %v", err)
			}

			// سه برگشت یک‌واحدی: سهم مالیات هر کدام ۹٬۰۰۰ و جمع ۲۷٬۰۰۰
			var taxSum, returnTotalSum int64
			for i := 0; i < 3; i++ {
				res, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
					PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
					Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
				})
				if err != nil {
					t.Fatalf("return %d: %v", i+1, err)
				}
				returnTotalSum += res.ReturnTotal
				var tax int64
				if err := db.QueryRow(`SELECT return_tax FROM purchase_return_items
			WHERE original_purchase_item_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`, itemID).Scan(&tax); err != nil {
					t.Fatalf("load return_tax: %v", err)
				}
				if tax != 9000 {
					t.Fatalf("return %d tax = %d, want 9000", i+1, tax)
				}
				taxSum += tax
				testsupport.AssertInvariants(t, db)
			}
			if taxSum != 27000 {
				t.Fatalf("sum of stored return tax = %d, want 27000", taxSum)
			}
			if returnTotalSum != 300000 {
				t.Fatalf("sum of return totals (net) = %d, want 300000", returnTotalSum)
			}
			if got := glNetOf(t, db, "2200"); got != 0 {
				t.Fatalf("input VAT 2200 after full purchase return = %d, want 0", got)
			}
			if got := glNetOf(t, db, "1301"); got != 0 {
				t.Fatalf("inventory 1301 after full purchase return = %d, want 0", got)
			}
		})
	}
}
