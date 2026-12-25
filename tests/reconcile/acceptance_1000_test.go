package reconcile_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// سناریوی پذیرش سند مشخصات (بخش ششم): ۱۰۰۰ کالا با تراکنش‌های واقعی و تطبیق
// تراز بدهکار=بستانکار با اعداد مرجع مستقل که در خود آزمون محاسبه می‌شوند.
// نیمی از کالاها میانگین موزون و نیمی FIFO هستند.
func TestAcceptance1000Products(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	now := int64(1)

	// ۱۰۰۰ کالا با درج مستقیم (دادهٔ اولیه) — نیمی میانگین موزون، نیمی FIFO
	productIDs := make([]string, 1000)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < 1000; i++ {
		id := fmt.Sprintf("prd-acc-%04d", i)
		productIDs[i] = id
		method := costing.MethodMovingAverage
		if i%2 == 1 {
			method = costing.MethodFIFO
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO products (id, sku, name, base_unit_id, cost_method, min_stock, is_active, is_service, created_at, updated_at)
			 VALUES (?, ?, ?, 'unit-piece', ?, 0, 1, 0, ?, ?)`,
			id, fmt.Sprintf("SKU-ACC-%04d", i), fmt.Sprintf("کالای پذیرش %d", i), method, now, now); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed product %d: %v", i, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator, factor_denominator, is_active, created_at)
			 VALUES (?, ?, 'unit-piece', 1, 1, 1, 1, ?)`, fmt.Sprintf("pu-acc-%04d", i), id, now); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed unit %d: %v", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit products: %v", err)
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده پذیرش")

	price := func(i int) int64 { return int64(1000 + i%500) }

	// یک سند خرید با ۱۰۰۰ قلم: هر کالا ۱۰ واحد با بهای price(i)
	purchaseItems := make([]purchasing.Item, 0, 1000)
	var purchaseTotal int64
	for i := 0; i < 1000; i++ {
		purchaseItems = append(purchaseItems, purchasing.Item{
			ProductID: productIDs[i], Quantity: 10, UnitPrice: price(i),
		})
		purchaseTotal += 10 * price(i)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: purchaseItems,
	}); err != nil {
		t.Fatalf("bulk purchase: %v", err)
	}
	testsupport.AssertInvariants(t, db)

	// ۱۰ سند فروش نقدی (هر سند ۱۰۰ قلم):
	//   گروه الف (کالاهای ۰..۴۹۹): ۱ واحد به ۲۰۰۰
	//   گروه ب  (کالاهای ۵۰۰..۹۹۹): ۲ واحد به ۲۵۰۰
	var revenue, cogs int64
	for doc := 0; doc < 10; doc++ {
		items := make([]sales.Item, 0, 100)
		for j := 0; j < 100; j++ {
			idx := doc*100 + j
			if idx < 500 {
				items = append(items, sales.Item{ProductID: productIDs[idx], Quantity: 1, UnitPrice: 2000})
				revenue += 2000
				cogs += price(idx)
			} else {
				items = append(items, sales.Item{ProductID: productIDs[idx], Quantity: 2, UnitPrice: 2500})
				revenue += 2 * 2500
				cogs += 2 * price(idx)
			}
		}
		if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
			FinancialDate: testsupport.FinancialDate, CashAccountID: "cash-main",
			PaidTotal: docRevenue(doc), Items: items,
		}); err != nil {
			t.Fatalf("sale doc %d: %v", doc, err)
		}
	}
	testsupport.AssertInvariants(t, db)

	// تراز دفتر کل: بدهکار = بستانکار
	var debit, credit int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(jl.debit),0), COALESCE(SUM(jl.credit),0)
		FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		WHERE je.status = 'posted'`).Scan(&debit, &credit); err != nil {
		t.Fatalf("trial balance: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance mismatch: debit=%d credit=%d", debit, credit)
	}

	// اعداد مرجع مستقل
	if got := glNetOf(t, db, "4001"); got != -revenue {
		t.Fatalf("revenue 4001 = %d, want %d", got, -revenue)
	}
	if got := glNetOf(t, db, "5001"); got != cogs {
		t.Fatalf("COGS 5001 = %d, want %d", got, cogs)
	}
	wantInventory := purchaseTotal - cogs
	if got := glNetOf(t, db, "1301"); got != wantInventory {
		t.Fatalf("inventory 1301 = %d, want %d (purchases %d − COGS %d)", got, wantInventory, purchaseTotal, cogs)
	}
	// ارزش انبار گزارش‌شده باید با ۱۳۰۱ برابر باشد
	var stockValue int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(value_total),0) FROM valuation_averages`).Scan(&stockValue); err != nil {
		t.Fatalf("read averages: %v", err)
	}
	var layerValue int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(remaining_value),0) FROM valuation_layers`).Scan(&layerValue); err != nil {
		t.Fatalf("read layers: %v", err)
	}
	if stockValue+layerValue != wantInventory {
		t.Fatalf("valuation total = %d, want %d", stockValue+layerValue, wantInventory)
	}

	// موجودی نهایی هر کالا: گروه الف ۹ واحد، گروه ب ۸ واحد
	var qtyA, qtyB int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(quantity_balance),0) FROM stock_balances
		WHERE stock_location_id = 'loc-main' AND product_id = ?`, productIDs[0]).Scan(&qtyA); err != nil {
		t.Fatalf("read qty A: %v", err)
	}
	if err := db.QueryRow(`SELECT COALESCE(SUM(quantity_balance),0) FROM stock_balances
		WHERE stock_location_id = 'loc-main' AND product_id = ?`, productIDs[500]).Scan(&qtyB); err != nil {
		t.Fatalf("read qty B: %v", err)
	}
	if qtyA != 9 || qtyB != 8 {
		t.Fatalf("remaining quantities = %d/%d, want 9/8", qtyA, qtyB)
	}
}

// docRevenue درآمد یک سند فروش ۱۰۰ قلمی (نیمی از کالاهای گروه الف/ب بر اساس شمارهٔ سند).
func docRevenue(doc int) int64 {
	var r int64
	for j := 0; j < 100; j++ {
		idx := doc*100 + j
		if idx < 500 {
			r += 2000
		} else {
			r += 2 * 2500
		}
	}
	return r
}
