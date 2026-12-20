package upgrade_test

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func exactFloorMulDiv(t *testing.T, a, b, c int64) int64 {
	t.Helper()
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Quo(n, big.NewInt(c))
	if !n.IsInt64() {
		t.Fatal("reference result overflows int64")
	}
	return n.Int64()
}

func TestMigration0052RebuildsReturnTaxWithExactIntegerMath(t *testing.T) {
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(migrationsDir(t), "0052_exact_return_tax_backfill.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0052_exact_return_tax_backfill.sql"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	db, err := sqlite.NewConnector(filepath.Join(t.TempDir(), "returns.db")).Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	schema := `
CREATE TABLE purchase_items(id TEXT PRIMARY KEY, quantity INTEGER NOT NULL, line_tax INTEGER NOT NULL) STRICT;
CREATE TABLE purchase_returns(id TEXT PRIMARY KEY, created_at INTEGER NOT NULL, document_no TEXT NOT NULL) STRICT;
CREATE TABLE purchase_return_items(id TEXT PRIMARY KEY, purchase_return_id TEXT NOT NULL, original_purchase_item_id TEXT NOT NULL, return_quantity INTEGER NOT NULL, return_tax INTEGER NOT NULL DEFAULT 0) STRICT;
CREATE TABLE sale_items(id TEXT PRIMARY KEY, quantity INTEGER NOT NULL, line_tax INTEGER NOT NULL) STRICT;
CREATE TABLE sales_returns(id TEXT PRIMARY KEY, created_at INTEGER NOT NULL, document_no TEXT NOT NULL) STRICT;
CREATE TABLE sales_return_items(id TEXT PRIMARY KEY, sales_return_id TEXT NOT NULL, original_sale_item_id TEXT NOT NULL, return_quantity INTEGER NOT NULL, return_tax INTEGER NOT NULL DEFAULT 0) STRICT;
`
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}

	const tax int64 = 4611686018427387903
	seeds := []struct {
		query string
		args  []any
	}{
		{"INSERT INTO purchase_items VALUES ('pi', 7, ?)", []any{tax}},
		{"INSERT INTO sale_items VALUES ('si', 7, ?)", []any{tax}},
		{"INSERT INTO purchase_returns VALUES ('pr1', 1, 'PR-001'), ('pr2', 2, 'PR-002'), ('pr3', 3, 'PR-003')", nil},
		{"INSERT INTO sales_returns VALUES ('sr1', 1, 'SR-001'), ('sr2', 2, 'SR-002'), ('sr3', 3, 'SR-003')", nil},
		{`INSERT INTO purchase_return_items(id,purchase_return_id,original_purchase_item_id,return_quantity) VALUES
 ('pri1','pr1','pi',2), ('pri2','pr2','pi',1), ('pri3','pr3','pi',4)`, nil},
		{`INSERT INTO sales_return_items(id,sales_return_id,original_sale_item_id,return_quantity) VALUES
 ('sri1','sr1','si',2), ('sri2','sr2','si',1), ('sri3','sr3','si',4)`, nil},
	}
	for _, seed := range seeds {
		if _, err := db.Exec(seed.query, seed.args...); err != nil {
			t.Fatal(err)
		}
	}

	if err := sqlite.NewMigrator(db, dir).Up(); err != nil {
		t.Fatalf("exact return-tax migration failed: %v", err)
	}

	want := []int64{
		exactFloorMulDiv(t, tax, 2, 7),
		exactFloorMulDiv(t, tax, 3, 7) - exactFloorMulDiv(t, tax, 2, 7),
		tax - exactFloorMulDiv(t, tax, 3, 7),
	}
	for _, table := range []struct {
		name, query, prefix string
	}{
		{"purchase", "SELECT id, return_tax FROM purchase_return_items ORDER BY id", "pri"},
		{"sale", "SELECT id, return_tax FROM sales_return_items ORDER BY id", "sri"},
	} {
		rows, err := db.Query(table.query)
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]int64)
		for rows.Next() {
			var id string
			var value int64
			if err := rows.Scan(&id, &value); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			got[id] = value
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()

		sum := int64(0)
		for i := 1; i <= 3; i++ {
			id := table.prefix + string(rune('0'+i))
			if got[id] != want[i-1] {
				t.Fatalf("%s return %s tax = %d, want exact %d", table.name, id, got[id], want[i-1])
			}
			sum += got[id]
		}
		if sum != tax {
			t.Fatalf("%s cumulative return tax = %d, want original tax %d", table.name, sum, tax)
		}
	}
}

func TestExactMulDivSQLiteFunctionRejectsInvalidInputs(t *testing.T) {
	db, err := sqlite.NewConnector(filepath.Join(t.TempDir(), "integer-math.db")).Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var got int64
	if err := db.QueryRow("SELECT baravar_mul_div_floor(4611686018427387903, 3, 7)").Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := exactFloorMulDiv(t, 4611686018427387903, 3, 7)
	if got != want {
		t.Fatalf("exact function = %d, want %d", got, want)
	}
	if err := db.QueryRow("SELECT baravar_mul_div_floor(1, 1, 0)").Scan(&got); err == nil {
		t.Fatal("expected division-by-zero input to fail")
	}
}

// UPGRADE-004: a real database at migration 0050 with boundary-sized tax values
// upgrades through 0051 and 0052 and ends with exact cumulative return tax for
// both sales and purchase returns (the intermediate 0051 SQL may overflow).
func TestUpgradeFrom50To52RecomputesBoundaryReturnTax(t *testing.T) {
	fullDir := migrationsDir(t)
	names := migrationFiles(t, fullDir)
	partialDir := copyMigrations(t, fullDir, names, 50)

	dbPath := filepath.Join(t.TempDir(), "legacy-50.db")
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()
	if err := sqlite.NewMigrator(db, partialDir).Up(); err != nil {
		t.Fatalf("cannot migrate to 50: %v", err)
	}

	now := time.Now().UTC().UnixMilli()
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("seed failed: %v\nquery: %s", err, query)
		}
	}
	mustExec(`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		VALUES ('fp-legacy', 'دوره قدیمی', '2026-01-01', '2026-12-31', 'open', 1, ?)`, now)
	customerID := testsupport.CreateCustomer(t, db, "مشتری مرزی")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده مرزی")
	productID := testsupport.CreateProduct(t, db, "SKU-LEG-BOUND", "کالای مرزی", costing.MethodMovingAverage)
	var productUnitID string
	if err := db.QueryRow(`SELECT id FROM product_units WHERE product_id = ?`, productID).Scan(&productUnitID); err != nil {
		t.Fatalf("cannot find product unit: %v", err)
	}

	const tax int64 = 4611686018427387903 // 7*tax overflows int64
	const qty int64 = 7
	const net int64 = 7
	const lineTotal int64 = tax + net

	mustExec(`INSERT INTO business_events
		(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		 fiscal_period_id, idempotency_key, content_hash, status, created_at)
		VALUES ('ev-sale', 'sale.posted', 'sal-b', 'sale', ?, '2026-06-15', 'fp-legacy', 'idem-sb', 'h1', 'posted', ?)`, now, now)
	mustExec(`INSERT INTO business_events
		(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		 fiscal_period_id, idempotency_key, content_hash, status, created_at)
		VALUES ('ev-pur', 'purchase.posted', 'pur-b', 'purchase', ?, '2026-06-15', 'fp-legacy', 'idem-pb', 'h2', 'posted', ?)`, now, now)
	mustExec(`INSERT INTO sales
		(id, document_no, business_event_id, customer_id, financial_date, fiscal_period_id,
		 subtotal, discount_total, tax_total, total, paid_total, due_total,
		 document_status, payment_status, revenue_status, created_at, updated_at, posted_at)
		VALUES ('sal-b', 'S-B-1', 'ev-sale', ?, '2026-06-15', 'fp-legacy',
		        ?, 0, ?, ?, ?, 0, 'posted', 'paid', 'recognized', ?, ?, ?)`,
		customerID, net, tax, lineTotal, lineTotal, now, now, now)
	mustExec(`INSERT INTO sale_items
		(id, sale_id, line_order, product_id, product_unit_id, product_name_snapshot,
		 product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
		 line_discount, line_tax, line_total, cost_amount, cost_status, returned_quantity, created_at)
		VALUES ('si-b', 'sal-b', 1, ?, ?, 'کالای مرزی', 'SKU-LEG-BOUND', 'عدد', ?, ?, 1, 0, ?, ?, NULL, 'pending', ?, ?)`,
		productID, productUnitID, qty, qty, tax, lineTotal, qty, now)
	mustExec(`INSERT INTO purchases
		(id, document_no, business_event_id, supplier_id, financial_date, receipt_date, fiscal_period_id,
		 subtotal, discount_total, tax_deductible, tax_nondeductible, landed_cost_total,
		 total, paid_total, due_total, invoice_status, receipt_status, payment_status, notes, created_at, updated_at, posted_at)
		VALUES ('pur-b', 'P-B-1', 'ev-pur', ?, '2026-06-15', NULL, 'fp-legacy',
		        ?, 0, ?, 0, 0, ?, 0, ?, 'posted', 'received', 'unpaid', NULL, ?, ?, ?)`,
		supplierID, net, tax, lineTotal, lineTotal, now, now, now)
	mustExec(`INSERT INTO purchase_items
		(id, purchase_id, line_order, product_id, product_unit_id, product_name_snapshot,
		 product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
		 line_discount, line_tax, line_total, landed_cost_allocated, received_quantity, returned_quantity, created_at)
		VALUES ('pi-b', 'pur-b', 1, ?, ?, 'کالای مرزی', 'SKU-LEG-BOUND', 'عدد', ?, ?, 1, 0, ?, ?, 0, ?, ?, ?)`,
		productID, productUnitID, qty, qty, tax, lineTotal, qty, qty, now)

	for i := 1; i <= 3; i++ {
		saleRetID := fmt.Sprintf("sr-b%d", i)
		purRetID := fmt.Sprintf("pr-b%d", i)
		saleEvID := fmt.Sprintf("ev-sr%d", i)
		purEvID := fmt.Sprintf("ev-pr%d", i)
		returnQty := []int64{2, 1, 4}[i-1]
		mustExec(`INSERT INTO business_events
			(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
			 fiscal_period_id, idempotency_key, content_hash, status, created_at)
			VALUES (?, 'sale.reversed', ?, 'sale', ?, '2026-06-16', 'fp-legacy', ?, 'h', 'posted', ?)`,
			saleEvID, saleRetID, now, "idem-"+saleEvID, now)
		mustExec(`INSERT INTO business_events
			(id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
			 fiscal_period_id, idempotency_key, content_hash, status, created_at)
			VALUES (?, 'purchase.returned', ?, 'purchase', ?, '2026-06-16', 'fp-legacy', ?, 'h', 'posted', ?)`,
			purEvID, purRetID, now, "idem-"+purEvID, now)
		mustExec(`INSERT INTO sales_returns
			(id, business_event_id, original_sale_id, document_no, financial_date, fiscal_period_id,
			 return_total, document_status, created_at)
			VALUES (?, ?, 'sal-b', ?, '2026-06-16', 'fp-legacy', 0, 'posted', ?)`,
			saleRetID, saleEvID, fmt.Sprintf("SR-B-%d", i), now+int64(i))
		mustExec(`INSERT INTO purchase_returns
			(id, business_event_id, original_purchase_id, document_no, financial_date, fiscal_period_id,
			 return_total, document_status, created_at)
			VALUES (?, ?, 'pur-b', ?, '2026-06-16', 'fp-legacy', 0, 'posted', ?)`,
			purRetID, purEvID, fmt.Sprintf("PR-B-%d", i), now+int64(i))
		mustExec(`INSERT INTO sales_return_items
			(id, sales_return_id, original_sale_item_id, product_id, return_quantity,
			 return_amount, quality_status, destination_location_id, recovered_cost, created_at)
			VALUES (?, ?, 'si-b', ?, ?, 0, 'sellable', 'loc-main', 0, ?)`,
			fmt.Sprintf("sri-b%d", i), saleRetID, productID, returnQty, now+int64(i))
		mustExec(`INSERT INTO purchase_return_items
			(id, purchase_return_id, original_purchase_item_id, product_id, return_quantity, return_amount, created_at)
			VALUES (?, ?, 'pi-b', ?, ?, 0, ?)`,
			fmt.Sprintf("pri-b%d", i), purRetID, productID, returnQty, now+int64(i))
	}

	if err := sqlite.NewMigrator(db, fullDir).Up(); err != nil {
		t.Fatalf("upgrade 50->52 failed: %v", err)
	}

	want := []int64{
		exactFloorMulDiv(t, tax, 2, qty),
		exactFloorMulDiv(t, tax, 3, qty) - exactFloorMulDiv(t, tax, 2, qty),
		tax - exactFloorMulDiv(t, tax, 3, qty),
	}
	for _, table := range []struct{ name, query, prefix string }{
		{"purchase", "SELECT id, return_tax FROM purchase_return_items ORDER BY id", "pri-b"},
		{"sale", "SELECT id, return_tax FROM sales_return_items ORDER BY id", "sri-b"},
	} {
		rows, err := db.Query(table.query)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int64{}
		for rows.Next() {
			var id string
			var value int64
			if err := rows.Scan(&id, &value); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			got[id] = value
		}
		rows.Close()
		var sum int64
		for i := 1; i <= 3; i++ {
			id := fmt.Sprintf("%s%d", table.prefix, i)
			if got[id] != want[i-1] {
				t.Fatalf("%s %s return_tax = %d, want %d (all: %v)", table.name, id, got[id], want[i-1], got)
			}
			sum += got[id]
		}
		if sum != tax {
			t.Fatalf("%s cumulative return tax = %d, want %d", table.name, sum, tax)
		}
	}
}
