package upgrade_test

import (
	"context"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// Migration 0076 must leave no active posting rule whose effective_from is
// later than 2000-01-01; otherwise documents dated before that boundary
// (for example the first nine months of fiscal year 1404) cannot post.
func TestMigration0076BackdatesPostingRuleEffectiveDates(t *testing.T) {
	db := testsupport.OpenDB(t)

	rows, err := db.Query(`SELECT event_type_code, version, effective_from
		FROM posting_rules
		WHERE is_active = 1 AND effective_from > '2000-01-01'
		ORDER BY event_type_code, version`)
	if err != nil {
		t.Fatalf("query posting rules: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var eventType, effectiveFrom string
		var version int
		if err := rows.Scan(&eventType, &version, &effectiveFrom); err != nil {
			t.Fatalf("scan posting rule: %v", err)
		}
		t.Errorf("posting rule %s v%d still starts at %s", eventType, version, effectiveFrom)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate posting rules: %v", err)
	}
}

// A sale dated inside fiscal year 1404 (before 2026-01-01) must post once the
// rules are backdated, and its cost must be resolved from the pre-2026 purchase.
func TestSaleBefore2026PostsAfterMigration0076(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES ('fp-test-1404', 'دوره مالی تست ۱۴۰۴', '2025-03-21', '2026-03-20', 'open', 0, ?)`, now); err != nil {
		t.Fatalf("seed 1404 period: %v", err)
	}
	productID := testsupport.CreateProduct(t, db, "SKU-PRE2026", "کالای پیش از ۲۰۲۶", "moving_average")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کنندهٔ ۱۴۰۴")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: "2025-06-10",
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 60000}},
	}); err != nil {
		t.Fatalf("purchase dated 2025-06-10 failed: %v", err)
	}
	res, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: "2025-06-15", CashAccountID: "cash-main", PaidTotal: 100000,
		Items: []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("sale dated 2025-06-15 failed: %v", err)
	}
	if res.Provisional || res.Cost != 60000 {
		t.Fatalf("sale cost = %d provisional=%v, want 60000 resolved", res.Cost, res.Provisional)
	}
}
