package reconcile_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// آزمون‌های سناریوی دروازهٔ تطبیق مالی (FINANCIAL_RECONCILIATION_GATE).
// هر سناریو پس از هر مرحله نامتغیرهای پایه را با testsupport.AssertInvariants
// بررسی می‌کند؛ روش بهای تمام‌شده در جایی که پشتیبانی می‌شود هر دو است.

func TestScenarioR05PurchaseReturnWithTaxAndLanded(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R05-"+method, "کالای R05", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R05")
			if _, err := db.ExecContext(ctx,
				`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
				t.Fatalf("enable tax: %v", err)
			}
			if _, err := db.ExecContext(ctx,
				`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
				t.Fatalf("set tax rate: %v", err)
			}
			purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items:      []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 10000}},
				LandedCost: 800,
			})
			if err != nil {
				t.Fatalf("purchase: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			var itemID string
			if err := db.QueryRowContext(ctx,
				`SELECT id FROM purchase_items WHERE purchase_id = ?`, purchase.PurchaseID).Scan(&itemID); err != nil {
				t.Fatalf("load purchase item: %v", err)
			}
			if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
				PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 2}},
			}); err != nil {
				t.Fatalf("return: %v", err)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

func TestScenarioR07R08SalesWithTaxAndPartialReceipt(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R07-"+method, "کالای R07", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R07")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R07")
			if _, err := db.ExecContext(ctx,
				`UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
				t.Fatalf("set tax rate: %v", err)
			}
			if _, err := db.ExecContext(ctx,
				`UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
				t.Fatalf("enable tax: %v", err)
			}
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			// R07: فروش نقدی ۲ قلم + مالیات
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				FinancialDate: testsupport.FinancialDate,
				Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 15000}},
				PaidTotal:     32700,
			}); err != nil {
				t.Fatalf("cash sale: %v", err)
			}
			var cashAfterSale int64
			if err := db.QueryRowContext(ctx, `SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&cashAfterSale); err != nil {
				t.Fatalf("read cash after sale: %v", err)
			}
			if cashAfterSale != 32700 {
				t.Fatalf("cash balance after cash sale = %d, want 32700", cashAfterSale)
			}
			testsupport.AssertInvariants(t, db)

			// R08: فروش نسیه ۳ قلم، دریافت جزئی ۲۰٬۰۰۰
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 15000}},
			})
			if err != nil {
				t.Fatalf("credit sale: %v", err)
			}
			testsupport.AssertInvariants(t, db)
			if _, err := cash.New(db).Receive(ctx, cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 20000,
				FinancialDate: testsupport.FinancialDate,
			}); err != nil {
				t.Fatalf("partial receipt: %v", err)
			}
			var receivableBalance, allocatedToSale int64
			if err := db.QueryRowContext(ctx, `SELECT balance FROM receivables WHERE source_document_id = ?`, sale.SaleID).Scan(&receivableBalance); err != nil {
				t.Fatalf("read sale receivable: %v", err)
			}
			if err := db.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(ra.allocated_amount),0)
				  FROM receivable_allocations ra JOIN receivables r ON r.id = ra.receivable_id
				 WHERE r.source_document_id = ?`, sale.SaleID).Scan(&allocatedToSale); err != nil {
				t.Fatalf("sum sale receipt allocations: %v", err)
			}
			if receivableBalance != sale.Due-20000 || allocatedToSale != 20000 {
				t.Fatalf("R08 open-item mismatch: balance=%d want=%d allocated=%d want=20000", receivableBalance, sale.Due-20000, allocatedToSale)
			}
			var cashAfterReceipt int64
			if err := db.QueryRowContext(ctx, `SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&cashAfterReceipt); err != nil {
				t.Fatalf("read cash after receipt: %v", err)
			}
			if cashAfterReceipt != 52700 {
				t.Fatalf("cash balance after receipt = %d, want 52700", cashAfterReceipt)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

func TestScenarioR21NegativeStockSaleAndProvisionalSettlement(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R21-"+method, "کالای R21", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R21")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R21")

			// بدون سابقهٔ خرید، فروش باید رد شود و هیچ اثر نیمه‌کاره‌ای باقی نماند.
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 15000}},
			}); err == nil {
				t.Fatal("sale without any cost basis must be rejected")
			}
			testsupport.AssertInvariants(t, db)

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 12000}},
			}); err != nil {
				t.Fatalf("initial purchase: %v", err)
			}

			// فروش سه واحد با موجودی یک واحد باید یک کسری با بهای موقت معتبر بسازد.
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 15000}},
			})
			if err != nil {
				t.Fatalf("provisional negative-stock sale: %v", err)
			}
			if !sale.Provisional || sale.Cost != 36000 {
				t.Fatalf("expected provisional COGS 36000, got %+v", sale)
			}
			var costStatus, shortfallStatus string
			var shortfallQty, provisionalValue int64
			if err := db.QueryRowContext(ctx, `SELECT cost_status FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&costStatus); err != nil {
				t.Fatalf("read sale cost status: %v", err)
			}
			if costStatus != "provisional" {
				t.Fatalf("sale cost status = %q, want provisional", costStatus)
			}
			if err := db.QueryRowContext(ctx, `
				SELECT status, shortfall_quantity, provisional_total
				  FROM negative_stock_shortfalls WHERE product_id = ?`, productID).
				Scan(&shortfallStatus, &shortfallQty, &provisionalValue); err != nil {
				t.Fatalf("read negative stock shortfall: %v", err)
			}
			if shortfallStatus != "pending" || shortfallQty != 2 || provisionalValue != 24000 {
				t.Fatalf("shortfall state mismatch: %s / %d / %d", shortfallStatus, shortfallQty, provisionalValue)
			}
			stockRows, err := reporting.New(db).StockOnHand(ctx)
			if err != nil {
				t.Fatalf("read stock report during negative stock: %v", err)
			}
			found := false
			for _, row := range stockRows {
				if row.ProductID == productID {
					found = true
					if row.Quantity != -2 || row.Value != -24000 {
						t.Fatalf("negative stock report = quantity %d / value %d, want -2 / -24000", row.Quantity, row.Value)
					}
				}
			}
			if !found {
				t.Fatal("negative-stock product missing from stock report")
			}
			testsupport.AssertInvariants(t, db)

			firstSettlement, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 14000}},
			})
			if err != nil {
				t.Fatalf("first purchase to partially settle shortfall: %v", err)
			}
			if firstSettlement.CostAdjustment != 2000 {
				t.Fatalf("first shortfall revaluation adjustment = %d, want 2000", firstSettlement.CostAdjustment)
			}
			var settledQty int64
			if err := db.QueryRowContext(ctx, `
				SELECT status, settled_quantity FROM negative_stock_shortfalls WHERE product_id = ?`, productID).
				Scan(&shortfallStatus, &settledQty); err != nil {
				t.Fatalf("read partially settled shortfall: %v", err)
			}
			if shortfallStatus != "partial" || settledQty != 1 {
				t.Fatalf("shortfall partial state mismatch: %s / %d", shortfallStatus, settledQty)
			}
			stockRows, err = reporting.New(db).StockOnHand(ctx)
			if err != nil {
				t.Fatalf("read stock report after partial settlement: %v", err)
			}
			for _, row := range stockRows {
				if row.ProductID == productID && (row.Quantity != -1 || row.Value != -12000) {
					t.Fatalf("stock after partial settlement = quantity %d / value %d, want -1 / -12000", row.Quantity, row.Value)
				}
			}
			testsupport.AssertInvariants(t, db)

			secondSettlement, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: 13000}},
			})
			if err != nil {
				t.Fatalf("second purchase to finish shortfall settlement: %v", err)
			}
			if secondSettlement.CostAdjustment != 1000 {
				t.Fatalf("second shortfall revaluation adjustment = %d, want 1000", secondSettlement.CostAdjustment)
			}
			if err := db.QueryRowContext(ctx, `
				SELECT status, settled_quantity FROM negative_stock_shortfalls WHERE product_id = ?`, productID).
				Scan(&shortfallStatus, &settledQty); err != nil {
				t.Fatalf("read fully settled shortfall: %v", err)
			}
			if shortfallStatus != "settled" || settledQty != 2 {
				t.Fatalf("shortfall final state mismatch: %s / %d", shortfallStatus, settledQty)
			}
			stockRows, err = reporting.New(db).StockOnHand(ctx)
			if err != nil {
				t.Fatalf("read stock report after full settlement: %v", err)
			}
			for _, row := range stockRows {
				if row.ProductID == productID && (row.Quantity != 0 || row.Value != 0) {
					t.Fatalf("stock after full settlement = quantity %d / value %d, want 0 / 0", row.Quantity, row.Value)
				}
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// Partial-return rounding coverage: three one-unit returns must allocate every
// original integer amount exactly, without losing division remainders.
func TestScenarioPurchaseReturnsPreserveRoundingRemainders(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-ROUND-PUR-"+method, "کالای برگشت خرید", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده گردکردن")
			if _, err := db.ExecContext(ctx, `UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
				t.Fatalf("enable tax: %v", err)
			}
			if _, err := db.ExecContext(ctx, `UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
				t.Fatalf("set tax rate: %v", err)
			}
			purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items:      []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 1005, LineDiscount: 1}},
				LandedCost: 1,
			})
			if err != nil {
				t.Fatalf("purchase: %v", err)
			}
			var itemID string
			var lineTotal, lineTax, landed int64
			if err := db.QueryRowContext(ctx,
				`SELECT id, line_total, line_tax, landed_cost_allocated FROM purchase_items WHERE purchase_id = ?`,
				purchase.PurchaseID).Scan(&itemID, &lineTotal, &lineTax, &landed); err != nil {
				t.Fatalf("load purchase line: %v", err)
			}
			for i := 0; i < 3; i++ {
				if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
					PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
					Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
				}); err != nil {
					t.Fatalf("purchase return %d: %v", i+1, err)
				}
				testsupport.AssertInvariants(t, db)
			}
			var returnedNet, returnedLanded, returnedGross int64
			if err := db.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(return_amount),0), COALESCE(SUM(landed_cost_reversed),0)
				  FROM purchase_return_items WHERE original_purchase_item_id = ?`, itemID).
				Scan(&returnedNet, &returnedLanded); err != nil {
				t.Fatalf("sum purchase return allocations: %v", err)
			}
			if err := db.QueryRowContext(ctx,
				`SELECT COALESCE(SUM(return_total),0) FROM purchase_returns WHERE original_purchase_id = ?`,
				purchase.PurchaseID).Scan(&returnedGross); err != nil {
				t.Fatalf("sum purchase return totals: %v", err)
			}
			if returnedNet != lineTotal-lineTax || returnedLanded != landed || returnedGross != lineTotal-lineTax+landed {
				t.Fatalf("purchase return allocation mismatch: net=%d want=%d landed=%d want=%d gross=%d want=%d",
					returnedNet, lineTotal-lineTax, returnedLanded, landed, returnedGross, lineTotal-lineTax+landed)
			}
			var taxBalance int64
			if err := db.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(jl.debit-jl.credit),0)
				  FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
				 WHERE jl.account_code = '2200' AND je.status = 'posted'`).Scan(&taxBalance); err != nil {
				t.Fatalf("read input-tax control: %v", err)
			}
			if taxBalance != 0 {
				t.Fatalf("input-tax control after full return = %d, want 0", taxBalance)
			}
			var payableBalance int64
			if err := db.QueryRowContext(ctx, `SELECT balance FROM payables WHERE source_document_id = ?`, purchase.PurchaseID).Scan(&payableBalance); err != nil {
				t.Fatalf("read supplier payable after full return: %v", err)
			}
			if payableBalance != 0 {
				t.Fatalf("supplier payable after full return = %d, want 0", payableBalance)
			}
		})
	}
}

func TestScenarioSalesReturnsPreserveRoundingRemainders(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-ROUND-SALE-"+method, "کالای برگشت فروش", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده فروش")
			customerID := testsupport.CreateCustomer(t, db, "مشتری گردکردن")
			if _, err := db.ExecContext(ctx, `UPDATE settings SET value = '1' WHERE category = 'tax' AND key = 'enabled'`); err != nil {
				t.Fatalf("enable tax: %v", err)
			}
			if _, err := db.ExecContext(ctx, `UPDATE settings SET value = '900' WHERE category = 'tax' AND key = 'rate_bp'`); err != nil {
				t.Fatalf("set tax rate: %v", err)
			}
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items:      []purchasing.Item{{ProductID: productID, Quantity: 3, UnitPrice: 1001}},
				LandedCost: 1,
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 1004}},
			})
			if err != nil {
				t.Fatalf("credit sale: %v", err)
			}
			var itemID string
			var lineTotal, lineTax, costAmount int64
			if err := db.QueryRowContext(ctx,
				`SELECT id, line_total, line_tax, cost_amount FROM sale_items WHERE sale_id = ?`, sale.SaleID).
				Scan(&itemID, &lineTotal, &lineTax, &costAmount); err != nil {
				t.Fatalf("load sale line: %v", err)
			}
			for i := 0; i < 3; i++ {
				if _, err := sales.New(db).Return(ctx, sales.ReturnRequest{
					SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
					Items: []sales.ReturnItem{{SaleItemID: itemID, Quantity: 1, QualityStatus: "sellable"}},
				}); err != nil {
					t.Fatalf("sales return %d: %v", i+1, err)
				}
				testsupport.AssertInvariants(t, db)
			}
			var returnedGross, returnedTax, returnedCost int64
			if err := db.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(return_amount),0), COALESCE(SUM(return_tax),0), COALESCE(SUM(recovered_cost),0)
				  FROM sales_return_items WHERE original_sale_item_id = ?`, itemID).
				Scan(&returnedGross, &returnedTax, &returnedCost); err != nil {
				t.Fatalf("sum sales return allocations: %v", err)
			}
			if returnedGross != lineTotal || returnedTax != lineTax || returnedCost != costAmount {
				t.Fatalf("sales return allocation mismatch: gross=%d want=%d tax=%d want=%d cost=%d want=%d",
					returnedGross, lineTotal, returnedTax, lineTax, returnedCost, costAmount)
			}
			var receivableBalance int64
			if err := db.QueryRowContext(ctx,
				`SELECT COALESCE(SUM(balance),0) FROM receivables WHERE contact_id = ?`, customerID).
				Scan(&receivableBalance); err != nil {
				t.Fatalf("read customer receivable: %v", err)
			}
			if receivableBalance != 0 {
				t.Fatalf("customer receivable after full return = %d, want 0", receivableBalance)
			}
		})
	}
}
