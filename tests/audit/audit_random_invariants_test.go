package audit_test

import (
	"context"
	"math/rand"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUDIT-016: fixed-seed randomized sequence mixing invoice-level discounts,
// landed cost, line discounts, tax, partial payments and partial/full returns
// on both a moving-average and a FIFO product. After EVERY step all core
// invariants must hold (ledger balanced, stock value == 1301, subledgers ==
// ledger accounts, cash projections == ledger, balance sheet balanced).
func TestRandomizedDiscountLandedReturnInvariants(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	for _, kv := range [][2]string{{"enabled", "1"}, {"rate_bp", "900"}} {
		if _, err := db.Exec(
			`INSERT INTO settings (id, category, key, value, created_at, updated_at)
			 VALUES (?, 'tax', ?, ?, 1, 1)
			 ON CONFLICT(category, key) DO UPDATE SET value = excluded.value`,
			"audit-rnd-tax-"+kv[0], kv[0], kv[1],
		); err != nil {
			t.Fatalf("cannot configure tax: %v", err)
		}
	}
	products := []string{
		testsupport.CreateProduct(t, db, "SKU-AUD-RND-A", "کالای تصادفی الف", costing.MethodMovingAverage),
		testsupport.CreateProduct(t, db, "SKU-AUD-RND-B", "کالای تصادفی ب", costing.MethodFIFO),
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده تصادفی")
	customerID := testsupport.CreateCustomer(t, db, "مشتری تصادفی")

	type line struct {
		id       string
		quantity int64
		returned int64
	}
	var purchaseLines, saleLines []line

	rng := rand.New(rand.NewSource(20261220))
	purchaseSvc := purchasing.New(db)
	saleSvc := sales.New(db)

	for step := 0; step < 30; step++ {
		productID := products[rng.Intn(len(products))]
		quantity := int64(rng.Intn(5) + 1)
		unitPrice := int64(rng.Intn(20)+1) * 5000

		switch rng.Intn(5) {
		case 0, 1: // purchase with line discount, invoice discount, landed cost, partial payment
			lineDiscount := int64(rng.Intn(3)) * 1000
			invoiceDiscount := int64(rng.Intn(4)) * 500
			landed := int64(rng.Intn(3)) * 2000
			paid := int64(rng.Intn(2)) * unitPrice * quantity / 2
			res, err := purchaseSvc.Post(ctx, purchasing.PurchaseRequest{
				SupplierID:           supplierID,
				FinancialDate:        testsupport.FinancialDate,
				InvoiceDiscountTotal: invoiceDiscount,
				LandedCost:           landed,
				PaidTotal:            paid,
				Items: []purchasing.Item{{
					ProductID: productID, Quantity: quantity,
					UnitPrice: unitPrice, LineDiscount: lineDiscount,
				}},
			})
			if err != nil {
				t.Fatalf("step %d purchase failed: %v", step, err)
			}
			var itemID string
			if err := db.QueryRow(`SELECT id FROM purchase_items WHERE purchase_id = ?`, res.PurchaseID).Scan(&itemID); err != nil {
				t.Fatal(err)
			}
			purchaseLines = append(purchaseLines, line{id: itemID, quantity: quantity})
		case 2: // sale with invoice discount and partial payment
			invoiceDiscount := int64(rng.Intn(4)) * 500
			paid := int64(rng.Intn(3)) * unitPrice * quantity / 2
			res, err := saleSvc.Post(ctx, sales.SaleRequest{
				CustomerID:           customerID,
				FinancialDate:        testsupport.FinancialDate,
				InvoiceDiscountTotal: invoiceDiscount,
				PaidTotal:            paid,
				Items: []sales.Item{{
					ProductID: productID, Quantity: quantity, UnitPrice: unitPrice * 2,
				}},
			})
			if err != nil {
				t.Fatalf("step %d sale failed: %v", step, err)
			}
			var itemID string
			if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, res.SaleID).Scan(&itemID); err != nil {
				t.Fatal(err)
			}
			saleLines = append(saleLines, line{id: itemID, quantity: quantity})
		case 3: // partial purchase return
			candidates := make([]int, 0)
			for i := range purchaseLines {
				if purchaseLines[i].returned < purchaseLines[i].quantity {
					candidates = append(candidates, i)
				}
			}
			if len(candidates) == 0 {
				break
			}
			idx := candidates[rng.Intn(len(candidates))]
			remaining := purchaseLines[idx].quantity - purchaseLines[idx].returned
			qty := int64(rng.Intn(int(remaining)) + 1)
			var purchaseID string
			if err := db.QueryRow(
				`SELECT purchase_id FROM purchase_items WHERE id = ?`, purchaseLines[idx].id).Scan(&purchaseID); err != nil {
				t.Fatal(err)
			}
			if _, err := purchaseSvc.Return(ctx, purchasing.ReturnRequest{
				IdempotencyKey: "audit-rnd-pret-" + string(rune('a'+step)),
				PurchaseID:     purchaseID,
				FinancialDate:  testsupport.FinancialDate,
				Items:          []purchasing.ReturnItem{{PurchaseItemID: purchaseLines[idx].id, Quantity: qty}},
			}); err != nil {
				t.Fatalf("step %d purchase return failed: %v", step, err)
			}
			purchaseLines[idx].returned += qty
		case 4: // partial sale return
			candidates := make([]int, 0)
			for i := range saleLines {
				if saleLines[i].returned < saleLines[i].quantity {
					candidates = append(candidates, i)
				}
			}
			if len(candidates) == 0 {
				break
			}
			idx := candidates[rng.Intn(len(candidates))]
			remaining := saleLines[idx].quantity - saleLines[idx].returned
			qty := int64(rng.Intn(int(remaining)) + 1)
			var saleID string
			if err := db.QueryRow(
				`SELECT sale_id FROM sale_items WHERE id = ?`, saleLines[idx].id).Scan(&saleID); err != nil {
				t.Fatal(err)
			}
			if _, err := saleSvc.Return(ctx, sales.ReturnRequest{
				IdempotencyKey: "audit-rnd-sret-" + string(rune('a'+step)),
				SaleID:         saleID,
				FinancialDate:  testsupport.FinancialDate,
				Items:          []sales.ReturnItem{{SaleItemID: saleLines[idx].id, Quantity: qty, QualityStatus: "sellable"}},
			}); err != nil {
				t.Fatalf("step %d sale return failed: %v", step, err)
			}
			saleLines[idx].returned += qty
		}

		assertCoreInvariants(t, db)
	}
}
