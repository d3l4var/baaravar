package reporting_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// BenchmarkStockOnHand سنجش زمان گزارش موجودی با ۳۰۰ کالا.
func BenchmarkStockOnHand(b *testing.B) {
	db := testsupport.OpenDB(b)
	ctx := context.Background()

	const count = 300
	tx, err := db.Begin()
	if err != nil {
		b.Fatalf("begin: %v", err)
	}
	now := int64(1700000000000)
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("prd-bench-%03d", i)
		if _, err := tx.Exec(
			`INSERT INTO products (id, sku, name, base_unit_id, cost_method, min_stock,
			                       is_active, is_service, created_at, updated_at)
			 VALUES (?, ?, ?, 'unit-kg', 'moving_average', 10, 1, 0, ?, ?)`,
			id, fmt.Sprintf("SKU-B%03d", i), fmt.Sprintf("کالای %d", i), now, now); err != nil {
			b.Fatalf("insert product: %v", err)
		}
		if _, err := tx.Exec(
			`INSERT INTO stock_balances (product_id, stock_location_id, quantity_balance, updated_at)
			 VALUES (?, 'loc-main', 5, ?)`, id, now); err != nil {
			b.Fatalf("insert balance: %v", err)
		}
		if _, err := tx.Exec(
			`INSERT INTO valuation_averages (product_id, stock_location_id, quantity_total, value_total, updated_at)
			 VALUES (?, 'loc-main', 5, 50000, ?)`, id, now); err != nil {
			b.Fatalf("insert average: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatalf("commit: %v", err)
	}

	rep := reporting.New(db)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := rep.StockOnHand(ctx)
		if err != nil {
			b.Fatalf("StockOnHand: %v", err)
		}
		if len(rows) < count {
			b.Fatalf("expected at least %d rows, got %d", count, len(rows))
		}
	}
}
