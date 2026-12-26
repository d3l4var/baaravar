package identity_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"go/parser"
	"go/token"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/identity"
)

// migrationsDir پوشه migrations را از دایرکتوری تست به سمت بالا پیدا می‌کند.
func migrationsDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("cannot resolve working directory: %v", err)
	}
	for i := 0; i < 6; i++ {
		candidate := filepath.Join(dir, "migrations")
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("migrations directory not found above %s", dir)
	return ""
}

// openFreshDB یک پایگاه‌دادهٔ تازه با همهٔ Migrationها باز می‌کند.
func openFreshDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqlite.NewConnector(path).Connect()
	if err != nil {
		t.Fatalf("cannot open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := sqlite.NewMigrator(db, migrationsDir(t)).Up(); err != nil {
		t.Fatalf("cannot migrate database: %v", err)
	}
	return db
}

func countEvents(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM installation_events`).Scan(&n); err != nil {
		t.Fatalf("cannot count installation_events: %v", err)
	}
	return n
}

// T1: دو راه‌انداز هم‌زمان روی یک پایگاه‌دادهٔ تازه به یک شناسهٔ پایدار می‌رسند
// و دقیقاً یک رویداد identity_created ثبت می‌شود.
func TestBootstrapConcurrentFirstStartConverges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "id.db")
	db1 := openFreshDB(t, path)
	db2, err := sqlite.NewConnector(path).Connect()
	if err != nil {
		t.Fatalf("cannot open second connection: %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })

	type outcome struct {
		res identity.Result
		err error
	}
	outs := make([]outcome, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, db := range []*sql.DB{db1, db2} {
		wg.Add(1)
		go func(i int, db *sql.DB) {
			defer wg.Done()
			<-start
			res, err := identity.New(db).Bootstrap(context.Background())
			outs[i] = outcome{res: res, err: err}
		}(i, db)
	}
	close(start)
	wg.Wait()

	for i, o := range outs {
		if o.err != nil {
			t.Fatalf("starter %d failed: %v", i, o.err)
		}
		if !identity.IsCanonical(o.res.ID) {
			t.Fatalf("starter %d produced non-canonical id %q", i, o.res.ID)
		}
	}
	if outs[0].res.ID != outs[1].res.ID {
		t.Fatalf("concurrent starters diverged: %q vs %q", outs[0].res.ID, outs[1].res.ID)
	}
	created := 0
	for _, o := range outs {
		if o.res.Created {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("exactly one starter must create the identity, got %d", created)
	}
	if n := countEvents(t, db1); n != 1 {
		t.Fatalf("expected exactly one identity_created event, got %d", n)
	}
	var newID, reason string
	var oldID sql.NullString
	if err := db1.QueryRow(
		`SELECT old_id, new_id, reason FROM installation_events WHERE event = 'identity_created'`).
		Scan(&oldID, &newID, &reason); err != nil {
		t.Fatalf("cannot read identity_created event: %v", err)
	}
	if newID != outs[0].res.ID {
		t.Fatalf("event new_id %q must equal authoritative id %q", newID, outs[0].res.ID)
	}
	if oldID.Valid {
		t.Fatalf("identity_created must have NULL old_id, got %q", oldID.String)
	}
	if reason != "bootstrap" {
		t.Fatalf("unexpected reason %q", reason)
	}
}

// T2: راه‌اندازی مجدد و اجرای دوبارهٔ Migrationها شناسه را حفظ می‌کند و رویداد
// جدیدی ثبت نمی‌شود.
func TestBootstrapRestartAndMigrationPreserve(t *testing.T) {
	path := filepath.Join(t.TempDir(), "id.db")
	db := openFreshDB(t, path)

	res1, err := identity.New(db).Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("first bootstrap: %v", err)
	}
	if !res1.Created {
		t.Fatal("first bootstrap must create the identity")
	}

	if err := sqlite.NewMigrator(db, migrationsDir(t)).Up(); err != nil {
		t.Fatalf("re-run migrations: %v", err)
	}

	res2, err := identity.New(db).Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("second bootstrap: %v", err)
	}
	if res2.Created {
		t.Fatal("second bootstrap must not create a new identity")
	}
	if res2.ID != res1.ID {
		t.Fatalf("identity changed across restart: %q -> %q", res1.ID, res2.ID)
	}
	if n := countEvents(t, db); n != 1 {
		t.Fatalf("expected exactly one event after restart, got %d", n)
	}
}

// T7: سرویس شناسه هیچ وابستگی شبکه‌ای ندارد.
func TestPackageHasNoNetworkDependency(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("cannot read package directory: %v", err)
	}
	checked := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("cannot parse %s: %v", name, err)
		}
		checked++
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if p == "net" || strings.HasPrefix(p, "net/") || p == "crypto/tls" {
				t.Errorf("%s imports network package %q; identity must stay offline", name, p)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no non-test Go files found in identity package")
	}
}

// T8: مقدار شناسه هرگز در لاگ نمی‌آید (فقط outcome).
func TestBootstrapNeverLogsIdentityValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "id.db")
	db := openFreshDB(t, path)

	var buf bytes.Buffer
	oldOut := log.Writer()
	oldFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(oldOut)
		log.SetFlags(oldFlags)
	})

	res, err := identity.New(db).Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, res.ID) || strings.Contains(out, res.ID[:8]) {
		t.Fatalf("bootstrap log leaked identity value: %q", out)
	}
	if !strings.Contains(out, "outcome=created") {
		t.Fatalf("bootstrap log must record outcome, got %q", out)
	}

	buf.Reset()
	res2, err := identity.New(db).Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("second bootstrap: %v", err)
	}
	out = buf.String()
	if strings.Contains(out, res2.ID) || strings.Contains(out, res2.ID[:8]) {
		t.Fatalf("verify log leaked identity value: %q", out)
	}
	if !strings.Contains(out, "outcome=verified") {
		t.Fatalf("verify log must record outcome, got %q", out)
	}
}

// T9: اجرای دوبارهٔ Migration بی‌اثر است؛ تریگر بیرون از پنجرهٔ بازکلیدزنی
// جلوی تغییر مستقیم را می‌گیرد و داخل پنجره دقیقاً یک تغییر موفق است.
func TestMigrationIdempotentAndGuardWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "id.db")
	db := openFreshDB(t, path)

	var before int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&before); err != nil {
		t.Fatalf("cannot count schema_migrations: %v", err)
	}
	if err := sqlite.NewMigrator(db, migrationsDir(t)).Up(); err != nil {
		t.Fatalf("second migration run failed: %v", err)
	}
	var after int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&after); err != nil {
		t.Fatalf("cannot count schema_migrations: %v", err)
	}
	if before != after {
		t.Fatalf("migration not idempotent: %d -> %d applied rows", before, after)
	}

	if _, err := identity.New(db).Bootstrap(context.Background()); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	// بیرون از پنجره: UPDATE و DELETE مستقیم باید ABORT شوند.
	if _, err := db.Exec(
		`UPDATE settings SET value = ? WHERE category = 'general' AND key = 'installation_id'`,
		"11111111-1111-4111-8111-111111111111"); err == nil {
		t.Fatal("direct UPDATE outside re-key window must be blocked by trigger")
	}
	if _, err := db.Exec(
		`DELETE FROM settings WHERE category = 'general' AND key = 'installation_id'`); err == nil {
		t.Fatal("direct DELETE outside re-key window must be blocked by trigger")
	}

	// داخل پنجره: یک تغییر موفق، سپس پنجره بسته می‌شود و دوباره مسدود است.
	newID := "22222222-2222-4222-8222-222222222222"
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("cannot begin re-key tx: %v", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO installation_rekey_control (id, reason, created_at) VALUES (1, 'test', 1)`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("cannot open re-key window: %v", err)
	}
	if _, err := tx.Exec(
		`UPDATE settings SET value = ? WHERE category = 'general' AND key = 'installation_id'`,
		newID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("UPDATE inside re-key window failed: %v", err)
	}
	if _, err := tx.Exec(`DELETE FROM installation_rekey_control WHERE id = 1`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("cannot close re-key window: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("cannot commit re-key tx: %v", err)
	}

	var stored string
	if err := db.QueryRow(
		`SELECT value FROM settings WHERE category = 'general' AND key = 'installation_id'`).
		Scan(&stored); err != nil {
		t.Fatalf("cannot read re-keyed value: %v", err)
	}
	if stored != newID {
		t.Fatalf("expected re-keyed value %q, got %q", newID, stored)
	}
	if _, err := db.Exec(
		`UPDATE settings SET value = ? WHERE category = 'general' AND key = 'installation_id'`,
		"33333333-3333-4333-8333-333333333333"); err == nil {
		t.Fatal("UPDATE after re-key window closed must be blocked again")
	}
}

// رفتار fail-closed: مقدار نامتعارف باعث بازتولید خاموش نمی‌شود و کد
// تشخیصی identity_malformed برمی‌گردد.
func TestBootstrapMalformedFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "id.db")
	db := openFreshDB(t, path)

	now := int64(1)
	if _, err := db.Exec(
		`INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
		 VALUES ('set-installation-id', 'general', 'installation_id', 'not-a-uuid', 'text', 'x', 1, ?, ?)`,
		now, now); err != nil {
		t.Fatalf("cannot seed malformed identity: %v", err)
	}

	_, err := identity.New(db).Bootstrap(context.Background())
	var diag *identity.Diagnostic
	if !errors.As(err, &diag) {
		t.Fatalf("expected Diagnostic error, got %v", err)
	}
	if diag.Code != identity.CodeMalformed {
		t.Fatalf("expected code %s, got %s", identity.CodeMalformed, diag.Code)
	}
	var stored string
	if err := db.QueryRow(
		`SELECT value FROM settings WHERE category = 'general' AND key = 'installation_id'`).
		Scan(&stored); err != nil {
		t.Fatalf("cannot read stored value: %v", err)
	}
	if stored != "not-a-uuid" {
		t.Fatalf("malformed value must not be silently regenerated, got %q", stored)
	}
	if n := countEvents(t, db); n != 0 {
		t.Fatalf("no event expected on malformed identity, got %d", n)
	}
}
