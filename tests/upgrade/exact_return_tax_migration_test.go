package upgrade_test

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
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
