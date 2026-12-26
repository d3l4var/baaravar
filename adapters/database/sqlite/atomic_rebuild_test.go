package sqlite

import (
	"testing"
)

func TestForeignKeyRebuildMigrationRollsBackAtomicallyOnFailure(t *testing.T) {
	db, err := NewConnector(t.TempDir() + "/migration.db").Connect()
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL, checksum TEXT NOT NULL
	) STRICT`); err != nil {
		t.Fatalf("create migration ledger: %v", err)
	}
	if _, err := db.Exec("CREATE TABLE business_events (id TEXT PRIMARY KEY, source_type TEXT NOT NULL) STRICT; INSERT INTO business_events VALUES ('keep', 'sale')"); err != nil {
		t.Fatalf("seed original table: %v", err)
	}

	file := migrationFile{
		Version: 999, Name: "atomic rebuild test",
		Content: `-- migrate:no-transaction
PRAGMA foreign_keys = OFF;
CREATE TABLE business_events_new (id TEXT PRIMARY KEY, source_type TEXT NOT NULL, extra TEXT) STRICT;
INSERT INTO business_events_new (id, source_type) SELECT id, source_type FROM business_events;
DROP TABLE business_events;
INSERT INTO missing_table(value) VALUES ('force failure');
ALTER TABLE business_events_new RENAME TO business_events;
PRAGMA foreign_keys = ON;`,
	}
	if err := NewMigrator(db, t.TempDir()).executeMigration(file); err == nil {
		t.Fatal("expected migration failure")
	}

	var sourceType string
	if err := db.QueryRow("SELECT source_type FROM business_events WHERE id = 'keep'").Scan(&sourceType); err != nil {
		t.Fatalf("original table must survive failed rebuild: %v", err)
	}
	if sourceType != "sale" {
		t.Fatalf("original row changed: %s", sourceType)
	}
	var applied int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = 999").Scan(&applied); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if applied != 0 {
		t.Fatalf("failed migration must not be recorded, got %d rows", applied)
	}
	var foreignKeys int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("read foreign_keys pragma: %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys must be re-enabled after failure, got %d", foreignKeys)
	}
}
