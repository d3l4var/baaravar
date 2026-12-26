package upgrade_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestMigration0075EnforcesValuationAllocationLayerIdentity(t *testing.T) {
	db := testsupport.OpenDB(t)
	productA := testsupport.CreateProduct(t, db, "SKU-VAL-A", "کالای A", "moving_average")
	productB := testsupport.CreateProduct(t, db, "SKU-VAL-B", "کالای B", "moving_average")
	now := time.Now().UTC().UnixMilli()

	if _, err := db.Exec(`INSERT INTO business_events
		(id,event_type,source_document_id,source_document_type,occurred_at,financial_date,
		 fiscal_period_id,idempotency_key,content_hash,status,created_at)
		VALUES ('evt-val-075','stock.adjusted','doc-val-075','stock_document',?,
		        '2026-06-15',?,'idem-val-075','hash-val-075','posted',?)`,
		now, testsupport.PeriodID, now); err != nil {
		t.Fatalf("seed business event: %v", err)
	}

	if _, err := db.Exec(`INSERT INTO valuation_layers
		(id,product_id,stock_location_id,business_event_id,source_document_id,
		 quantity_in,quantity_remaining,unit_cost,total_cost,remaining_value,
		 layer_date,sequence_no,is_active,created_at)
		VALUES ('layer-val-075',?,'loc-main','evt-val-075','doc-val-075',
		        5,5,100,500,500,'2026-06-15',1,1,?)`, productA, now); err != nil {
		t.Fatalf("seed valuation layer: %v", err)
	}

	insertAllocation := func(id, productID, locationID string) error {
		_, err := db.Exec(`INSERT INTO valuation_allocations
			(id,layer_id,stock_location_id,business_event_id,source_document_id,
			 source_document_type,product_id,quantity_allocated,unit_cost,total_cost,
			 allocation_date,is_provisional,created_at)
			VALUES (?,'layer-val-075',?,'evt-val-075','doc-val-075','stock_document',
			        ?,1,100,100,'2026-06-15',0,?)`,
			id, locationID, productID, now)
		return err
	}

	if err := insertAllocation("alloc-valid-075", productA, "loc-main"); err != nil {
		t.Fatalf("valid allocation rejected: %v", err)
	}
	if err := insertAllocation("alloc-wrong-product-075", productB, "loc-main"); err == nil {
		t.Fatal("allocation with a different product than its layer was accepted")
	}
	if err := insertAllocation("alloc-wrong-location-075", productA, "loc-quarantine"); err == nil {
		t.Fatal("allocation with a different location than its layer was accepted")
	}

	if _, err := db.Exec(`UPDATE valuation_allocations
		SET product_id = ? WHERE id = 'alloc-valid-075'`, productB); err == nil {
		t.Fatal("UPDATE changing allocation product away from its layer was accepted")
	}
	if _, err := db.Exec(`UPDATE valuation_allocations
		SET stock_location_id = 'loc-quarantine' WHERE id = 'alloc-valid-075'`); err == nil {
		t.Fatal("UPDATE changing allocation location away from its layer was accepted")
	}

	if _, err := db.Exec(`UPDATE valuation_layers
		SET product_id = ? WHERE id = 'layer-val-075'`, productB); err == nil {
		t.Fatal("UPDATE changing a referenced layer product was accepted")
	}
	if _, err := db.Exec(`UPDATE valuation_layers
		SET stock_location_id = 'loc-quarantine' WHERE id = 'layer-val-075'`); err == nil {
		t.Fatal("UPDATE changing a referenced layer location was accepted")
	}
}

// Migration 0075 must fail closed when upgrading a database that already
// contains an allocation whose product does not match its referenced layer.
func TestMigration0075RejectsLegacyAllocationIdentityMismatch(t *testing.T) {
	fullDir := migrationsDir(t)
	names := migrationFiles(t, fullDir)
	migrationIndex := -1
	for i, name := range names {
		if strings.HasPrefix(name, "0075_") {
			migrationIndex = i
			break
		}
	}
	if migrationIndex < 0 {
		t.Fatal("migration 0075 not found")
	}
	// Copy every migration before 0075, independent of how many migration
	// files exist. Migration numbers are identifiers, not file counts.
	legacyDir := copyMigrations(t, fullDir, names, migrationIndex)
	db, err := sqlite.NewConnector(filepath.Join(t.TempDir(), "legacy-74.db")).Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := sqlite.NewMigrator(db, legacyDir).Up(); err != nil {
		t.Fatalf("cannot create migration-74 database: %v", err)
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(`INSERT INTO fiscal_periods
		(id,name,start_date,end_date,status,is_current,created_at)
		VALUES ('fp-legacy-075','دوره مهاجرت','2026-01-01','2026-12-31','open',1,?)`, now); err != nil {
		t.Fatalf("seed fiscal period: %v", err)
	}
	productA := testsupport.CreateProduct(t, db, "SKU-VAL-LEGACY-A", "کالای لایه", "moving_average")
	productB := testsupport.CreateProduct(t, db, "SKU-VAL-LEGACY-B", "کالای تخصیص", "moving_average")
	if _, err := db.Exec(`INSERT INTO business_events
		(id,event_type,source_document_id,source_document_type,occurred_at,financial_date,
		 fiscal_period_id,idempotency_key,content_hash,status,created_at)
		VALUES ('evt-val-legacy-075','stock.adjusted','doc-val-legacy-075','stock_document',?,
		        '2026-06-15','fp-legacy-075','idem-val-legacy-075','hash-val-legacy-075','posted',?)`,
		now, now); err != nil {
		t.Fatalf("seed business event: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO valuation_layers
		(id,product_id,stock_location_id,business_event_id,source_document_id,
		 quantity_in,quantity_remaining,unit_cost,total_cost,remaining_value,
		 layer_date,sequence_no,is_active,created_at)
		VALUES ('layer-val-legacy-075',?,'loc-main','evt-val-legacy-075','doc-val-legacy-075',
		        1,1,100,100,100,'2026-06-15',1,1,?)`, productA, now); err != nil {
		t.Fatalf("seed valuation layer: %v", err)
	}
	// Migration 0070 only checks location, so this product mismatch is legal
	// in the legacy schema and must be caught by migration 0075.
	if _, err := db.Exec(`INSERT INTO valuation_allocations
		(id,layer_id,stock_location_id,business_event_id,source_document_id,
		 source_document_type,product_id,quantity_allocated,unit_cost,total_cost,
		 allocation_date,is_provisional,created_at)
		VALUES ('alloc-val-legacy-075','layer-val-legacy-075','loc-main',
		        'evt-val-legacy-075','doc-val-legacy-075','stock_document',?,1,100,100,'2026-06-15',0,?)`,
		productB, now); err != nil {
		t.Fatalf("seed legacy mismatched allocation: %v", err)
	}

	if err := sqlite.NewMigrator(db, fullDir).Up(); err == nil {
		t.Fatal("migration 0075 accepted a pre-existing allocation/product mismatch")
	}
}
