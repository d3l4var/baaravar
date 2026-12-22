package sqlite_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
)

func writeMigration(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("cannot write migration %s: %v", name, err)
	}
	return path
}

// AUD-018/020/023: Migration بدون تراکنش (migrate:no-transaction) که در میانهٔ
// اجرا شکست می‌خورد نباید هیچ اثر نیمه‌کاره‌ای به جا بگذارد و اجرای مجدد آن
// پس از اصلاح فایل باید موفق شود.
func TestNoTransactionMigrationIsAtomic(t *testing.T) {
	conn, _ := openTestDB(t)
	db, err := conn.Connect()
	if err != nil {
		t.Fatalf("cannot connect: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	writeMigration(t, dir, "0001_init.sql", `
CREATE TABLE parent (id TEXT PRIMARY KEY) STRICT;
CREATE TABLE child (
    id TEXT PRIMARY KEY,
    parent_id TEXT NOT NULL REFERENCES parent(id)
) STRICT;
`)
	if err := sqlite.NewMigrator(db, dir).Up(); err != nil {
		t.Fatalf("initial up failed: %v", err)
	}
	// یک ردیف فرزند که هنگام بازسازی جدول والد باید حفظ شود
	if _, err := db.Exec(`INSERT INTO parent (id) VALUES ('p1')`); err != nil {
		t.Fatalf("cannot insert parent: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO child (id, parent_id) VALUES ('c1', 'p1')`); err != nil {
		t.Fatalf("cannot insert child: %v", err)
	}

	// Migration بدون تراکنش که در میانه (پس از درج و ساخت جدول جدید) شکست می‌خورد
	broken := `
-- migrate:no-transaction
INSERT INTO parent (id) VALUES ('p2');
CREATE TABLE half_done (id TEXT PRIMARY KEY) STRICT;
INSERT INTO nonexistent_table (id) VALUES ('boom');
`
	writeMigration(t, dir, "0002_rebuild.sql", broken)
	if err := sqlite.NewMigrator(db, dir).Up(); err == nil {
		t.Fatal("expected failed migration")
	}

	// هیچ اثر نیمه‌کاره‌ای نباید باقی مانده باشد
	var parents, halfDone int
	if err := db.QueryRow(`SELECT COUNT(*) FROM parent WHERE id = 'p2'`).Scan(&parents); err != nil {
		t.Fatalf("cannot count parent: %v", err)
	}
	if parents != 0 {
		t.Fatalf("failed no-transaction migration leaked %d inserted rows", parents)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='half_done'`).Scan(&halfDone); err != nil {
		t.Fatalf("cannot inspect schema: %v", err)
	}
	if halfDone != 0 {
		t.Fatal("failed no-transaction migration leaked a half-created table")
	}
	var applied int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 2`).Scan(&applied); err != nil {
		t.Fatalf("cannot count migrations: %v", err)
	}
	if applied != 0 {
		t.Fatal("failed migration must not be recorded in schema_migrations")
	}

	// اجرای مجدد پس از اصلاح فایل باید موفق شود (بازیابی مسدود نمی‌شود)
	fixed := `
-- migrate:no-transaction
PRAGMA foreign_keys = OFF;
CREATE TABLE parent_new (id TEXT PRIMARY KEY) STRICT;
INSERT INTO parent_new (id) SELECT id FROM parent;
DROP TABLE parent;
ALTER TABLE parent_new RENAME TO parent;
PRAGMA foreign_keys = ON;
`
	writeMigration(t, dir, "0002_rebuild.sql", fixed)
	if err := sqlite.NewMigrator(db, dir).Up(); err != nil {
		t.Fatalf("retry of fixed migration failed: %v", err)
	}
	var children int
	if err := db.QueryRow(`SELECT COUNT(*) FROM child WHERE parent_id = 'p1'`).Scan(&children); err != nil {
		t.Fatalf("cannot count children: %v", err)
	}
	if children != 1 {
		t.Fatalf("child row must survive parent rebuild, got %d", children)
	}
	// کلید خارجی باید پس از اجرا دوباره فعال باشد
	var fk int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatalf("cannot read foreign_keys pragma: %v", err)
	}
	if fk != 1 {
		t.Fatalf("foreign_keys must be re-enabled after migration, got %d", fk)
	}
	var violations int
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("foreign_key_check failed: %v", err)
	}
	for rows.Next() {
		violations++
	}
	rows.Close()
	if violations != 0 {
		t.Fatalf("foreign_key_check reported %d violations", violations)
	}
}
