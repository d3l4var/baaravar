// Package sqlite — آداپتور اتصال و Migration SQLite
//
// این پکیج اتصال به SQLite را با PRAGMA های مناسب برقرار می‌کند
// و Migrationهای SQL را به ترتیب اجرا می‌کند.
package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Connector اتصال به SQLite با PRAGMA های مناسب
type Connector struct {
	dbPath string
}

// NewConnector ایجاد اتصال جدید
func NewConnector(dbPath string) *Connector {
	return &Connector{dbPath: dbPath}
}

// Connect برقراری اتصال با PRAGMA های مناسب
func (c *Connector) Connect() (*sql.DB, error) {
	// اطمینان از وجود پوشه داده با مجوز محدود مالک (P0.3)
	dir := filepath.Dir(c.dbPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("cannot create data directory: %w", err)
		}
		if st, err := os.Lstat(dir); err == nil {
			if st.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("data directory %s must not be a symbolic link", dir)
			}
			if st.IsDir() && st.Mode().Perm() != 0o700 {
				if err := os.Chmod(dir, 0o700); err != nil && !os.IsPermission(err) {
					// پوشهٔ مشترک مثل /tmp ممکن است مالک ما نباشد؛ محدودسازی
					// بهترین‌تلاش است و استفاده از --db در آن مسیر را نمی‌شکند.
					return nil, fmt.Errorf("cannot restrict data directory: %w", err)
				}
			}
		}
	}
	// فایل پایگاه‌داده و فایل‌های جانبی موجود هم فقط برای مالک باز می‌مانند.
	if err := tightenDatabaseFile(c.dbPath); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", dsnFor(c.dbPath))
	if err != nil {
		return nil, fmt.Errorf("cannot open database: %w", err)
	}

	// SQLite تک‌نویسنده است؛ یک اتصال مشترک از بن‌بست و قفل‌شدن جلوگیری می‌کند.
	// PRAGMA های حیاتی در DSN تنظیم می‌شوند تا روی هر اتصال جدید هم اعمال شوند.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	// تنظیم PRAGMA های حیاتی (تأیید پس از اتصال)
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA encoding = 'UTF-8'",
	}

	for _, pragma := range pragmas {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to set %s: %w", pragma, err)
		}
	}

	// بررسی حداقل نسخه SQLite
	var version string
	err = db.QueryRow("SELECT sqlite_version()").Scan(&version)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("cannot get SQLite version: %w", err)
	}

	parts := strings.Split(version, ".")
	if len(parts) >= 2 {
		major, _ := strconv.Atoi(parts[0])
		minor, _ := strconv.Atoi(parts[1])
		if major < 3 || (major == 3 && minor < 37) {
			db.Close()
			return nil, fmt.Errorf("SQLite version %s is too old, need 3.37+ for STRICT tables", version)
		}
	}

	// فایل تازه‌ساخته‌شده (و WAL/SHM) پس از اتصال محدود می‌شود.
	if err := tightenDatabaseFile(c.dbPath); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// tightenDatabaseFile مجوز فایل پایگاه‌داده و فایل‌های جانبی آن را به 0600
// محدود می‌کند؛ پیوند نمادین دنبال نمی‌شود.
func tightenDatabaseFile(path string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		st, err := os.Lstat(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("cannot stat database file: %w", err)
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("database file %s must not be a symbolic link", p)
		}
		if st.Mode().IsRegular() && st.Mode().Perm() != 0o600 {
			if err := os.Chmod(p, 0o600); err != nil {
				return fmt.Errorf("cannot restrict database file: %w", err)
			}
		}
	}
	return nil
}

// dsnFor رشته اتصال SQLite را با PRAGMA های لازم می‌سازد.
// _txlock=immediate طبق ARCHITECTURE §8.2 برای جلوگیری از بن‌بست نوشتن است.
// نکته: PRAGMA encoding در DSN قابل تنظیم نیست (مقدار UTF-8 شامل «-» است و
// پارسر درایور آن را به‌صورت عبارت SQL تفسیر می‌کند)؛ پیش‌فرض SQLite همان UTF-8 است.
func dsnFor(path string) string {
	return fmt.Sprintf(
		"file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate",
		path)
}

// Close بستن اتصال
func (c *Connector) Close(db *sql.DB) error {
	return db.Close()
}

// Migrator اجرای Migrationهای SQL
type Migrator struct {
	db            *sql.DB
	migrationsDir string
}

// NewMigrator ایجاد Migrator جدید
func NewMigrator(db *sql.DB, migrationsDir string) *Migrator {
	return &Migrator{
		db:            db,
		migrationsDir: migrationsDir,
	}
}

// MigrationStatus وضعیت یک Migration
type MigrationStatus struct {
	Version   int
	Name      string
	Applied   bool
	AppliedAt int64
}

// Up اجرای تمام Migrationهای معوق
func (m *Migrator) Up() error {
	// اطمینان از وجود جدول schema_migrations
	if _, err := m.db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at INTEGER NOT NULL,
			checksum TEXT NOT NULL
		) STRICT
	`); err != nil {
		return fmt.Errorf("cannot create schema_migrations table: %w", err)
	}

	// خواندن فایل‌های Migration
	files, err := m.readMigrationFiles()
	if err != nil {
		return err
	}

	if len(files) == 0 {
		return fmt.Errorf("no migration files found in %s", m.migrationsDir)
	}

	// دریافت Migrationهای اجراشده
	applied, err := m.getAppliedMigrations()
	if err != nil {
		return err
	}

	// اگر پایگاه‌داده Migrationهایی دارد که این نسخه از برنامه نمی‌شناسد،
	// یعنی با نسخهٔ جدیدتری ساخته شده است؛ اجرای نسخهٔ قدیمی روی طرح جدید
	// می‌تواند داده را خراب کند، پس باید صریحاً متوقف شود.
	known := make(map[int]struct{}, len(files))
	for _, file := range files {
		known[file.Version] = struct{}{}
	}
	for version := range applied {
		if _, ok := known[version]; !ok {
			return fmt.Errorf(
				"database contains migration %d which this version does not know; it was created by a newer version of baravar — upgrade the application instead of downgrading the database",
				version)
		}
	}

	// کنترل تغییرناپذیری: Migration اجراشده نباید بعد از اجرا تغییر کند
	for _, file := range files {
		if info, ok := applied[file.Version]; ok {
			if !checksumMatches(info.Checksum, file.Content) {
				return fmt.Errorf(
					"migration %04d (%s) changed after it was applied: checksum mismatch (stored %s, actual %s)",
					file.Version, file.Name, info.Checksum, checksumOf(file.Content))
			}
			// ارتقای checksum قدیمی به SHA-256 پس از تأیید صحت
			if !strings.HasPrefix(info.Checksum, checksumPrefix) {
				if _, err := m.db.Exec(
					`UPDATE schema_migrations SET checksum = ? WHERE version = ?`,
					checksumOf(file.Content), file.Version); err != nil {
					return fmt.Errorf("cannot upgrade migration checksum: %w", err)
				}
			}
		}
	}

	// اجرای Migrationهای معوق
	count := 0
	for _, file := range files {
		if _, ok := applied[file.Version]; ok {
			continue // قبلاً اجرا شده
		}

		if err := m.executeMigration(file); err != nil {
			return fmt.Errorf("migration %d (%s) failed: %w", file.Version, file.Name, err)
		}
		count++
		fmt.Printf("  ✓ Migration %04d: %s\n", file.Version, file.Name)
	}

	if count == 0 {
		fmt.Println("  All migrations are already applied")
	} else {
		fmt.Printf("  %d migration(s) applied successfully\n", count)
	}

	return nil
}

// Status نمایش وضعیت Migrationها
func (m *Migrator) Status() ([]MigrationStatus, error) {
	files, err := m.readMigrationFiles()
	if err != nil {
		return nil, err
	}

	applied, err := m.getAppliedMigrations()
	if err != nil {
		return nil, err
	}

	var statuses []MigrationStatus
	for _, file := range files {
		status := MigrationStatus{
			Version: file.Version,
			Name:    file.Name,
			Applied: false,
		}
		if info, ok := applied[file.Version]; ok {
			status.Applied = true
			status.AppliedAt = info.AppliedAt
		}
		statuses = append(statuses, status)
	}

	return statuses, nil
}

// migrationFile فایل Migration
type migrationFile struct {
	Version int
	Name    string
	Path    string
	Content string
}

// readMigrationFiles خواندن فایل‌های Migration از دایرکتوری
func (m *Migrator) readMigrationFiles() ([]migrationFile, error) {
	entries, err := os.ReadDir(m.migrationsDir)
	if err != nil {
		return nil, fmt.Errorf("cannot read migrations directory: %w", err)
	}

	var files []migrationFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}

		name := entry.Name()
		// استخراج شماره نسخه از نام فایل (مثلاً 0001_name.sql → 1)
		parts := strings.SplitN(name, "_", 2)
		if len(parts) < 2 {
			continue
		}

		version, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}

		// خواندن محتوای فایل
		path := filepath.Join(m.migrationsDir, name)
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("cannot read migration file %s: %w", name, err)
		}

		// استخراج نام Migration از نام فایل
		migName := strings.TrimSuffix(name, ".sql")
		migName = strings.ReplaceAll(migName, "_", " ")

		files = append(files, migrationFile{
			Version: version,
			Name:    migName,
			Path:    path,
			Content: string(content),
		})
	}

	// مرتب‌سازی بر اساس نسخه
	sort.Slice(files, func(i, j int) bool {
		return files[i].Version < files[j].Version
	})

	return files, nil
}

// appliedMigrationInfo اطلاعات Migration اجراشده
type appliedMigrationInfo struct {
	Name      string
	AppliedAt int64
	Checksum  string
}

// getAppliedMigrations دریافت Migrationهای اجراشده
func (m *Migrator) getAppliedMigrations() (map[int]appliedMigrationInfo, error) {
	rows, err := m.db.Query("SELECT version, name, applied_at, checksum FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("cannot query schema_migrations: %w", err)
	}
	defer rows.Close()

	applied := make(map[int]appliedMigrationInfo)
	for rows.Next() {
		var version int
		var info appliedMigrationInfo
		if err := rows.Scan(&version, &info.Name, &info.AppliedAt, &info.Checksum); err != nil {
			return nil, fmt.Errorf("cannot scan migration row: %w", err)
		}
		applied[version] = info
	}

	return applied, nil
}

// executeMigration اجرای یک Migration در تراکنش اتمیک
//
// نکته: ثبت در schema_migrations فقط توسط همین اجراکننده انجام می‌شود.
// فایل‌های SQL نباید خودشان رکورد Migration را درج کنند؛ در غیر این صورت
// دو منبع حقیقت برای دفتر Migrationها ایجاد می‌شود و checksum واقعی از دست می‌رود.
func (m *Migrator) executeMigration(file migrationFile) error {
	// Migrationهای بازسازی جدول (table rebuild) به PRAGMA خارج از تراکنش نیاز دارند.
	// این موارد با دستور «-- migrate:no-transaction» علامت‌گذاری می‌شوند و
	// مسئولیت اتمیک بودن با خود فایل است (BEGIN/COMMIT داخل فایل).
	if strings.Contains(file.Content, "migrate:no-transaction") {
		return m.executeWithoutTransaction(file)
	}

	tx, err := m.db.Begin()
	if err != nil {
		return fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	// اجرای اسکریپت SQL
	if _, err := tx.Exec(file.Content); err != nil {
		return fmt.Errorf("SQL execution failed: %w", err)
	}

	// ثبت در schema_migrations (داخل همان تراکنش)
	checksum := checksumOf(file.Content)
	_, err = tx.Exec(
		"INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (?, ?, ?, ?)",
		file.Version, file.Name, currentTimestamp(), checksum,
	)
	if err != nil {
		return fmt.Errorf("cannot record migration: %w", err)
	}

	return tx.Commit()
}

// executeWithoutTransaction اجرای Migration بدون پوشش تراکنش اجراکننده.
// فقط برای Migrationهایی که به PRAGMA در سطح اتصال نیاز دارند استفاده می‌شود
// (مثلاً PRAGMA foreign_keys=OFF برای بازسازی جدول در SQLite).
//
// فایل‌هایی که خودشان BEGIN/COMMIT دارند (سنت قدیم) همان‌طور اجرا می‌شوند؛
// اما فایل‌هایی که تراکنش صریح ندارند به‌طور خودکار داخل یک تراکنش اتمیک با
// foreign_keys=OFF اجرا می‌شوند تا شکست میانهٔ Migration هیچ اثر نیمه‌کاره‌ای
// به جا نگذارد و اجرای مجدد مسدود نشود.
func (m *Migrator) executeWithoutTransaction(file migrationFile) error {
	if hasExplicitTransaction(file.Content) {
		return m.executeScriptedNonTxMigration(file)
	}
	return m.executeAtomicNonTxMigration(file)
}

// hasExplicitTransaction بررسی می‌کند آیا اسکریپت خودش BEGIN دارد یا نه
// (سطرهای توضیحی -- نادیده گرفته می‌شوند).
func hasExplicitTransaction(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if idx := strings.Index(line, "--"); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(strings.ToUpper(line))
		if line == "" {
			continue
		}
		if fields := strings.Fields(line); len(fields) > 0 && strings.TrimRight(fields[0], ";") == "BEGIN" {
			return true
		}
	}
	return false
}

// executeAtomicNonTxMigration یک Migration بدون تراکنش صریح را به‌صورت اتمیک
// اجرا می‌کند: کلید خارجی پیش از BEGIN روی همان اتصال خاموش، کل اسکریپت و ثبت
// schema_migrations داخل یک تراکنش اجرا، foreign_key_check پیش از Commit بررسی،
// و پس از Commit کلید خارجی دوباره روشن می‌شود.
func (m *Migrator) executeAtomicNonTxMigration(file migrationFile) error {
	ctx := context.Background()
	conn, err := m.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("cannot acquire connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("cannot disable foreign keys: %w", err)
	}
	restored := false
	restoreFK := func() error {
		return restoreForeignKeys(ctx, conn)
	}
	defer func() {
		if !restored {
			_ = restoreFK()
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, file.Content); err != nil {
		return fmt.Errorf("SQL execution failed (no-transaction migration): %w", err)
	}
	if err := checkForeignKeysTx(ctx, tx); err != nil {
		return err
	}
	checksum := checksumOf(file.Content)
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (?, ?, ?, ?)",
		file.Version, file.Name, currentTimestamp(), checksum,
	); err != nil {
		return fmt.Errorf("cannot record migration: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit migration: %w", err)
	}
	if err := restoreFK(); err != nil {
		return fmt.Errorf("cannot re-enable foreign keys: %w", err)
	}
	restored = true
	return nil
}

// executeScriptedNonTxMigration مسیر سازگاری برای فایل‌های قدیمی که خودشان
// BEGIN/COMMIT و PRAGMA foreign_keys دارند. پس از اجرا وضعیت کلید خارجی و
// foreign_key_check بررسی می‌شود.
func (m *Migrator) executeScriptedNonTxMigration(file migrationFile) error {
	if _, err := m.db.Exec(file.Content); err != nil {
		return fmt.Errorf("SQL execution failed (no-transaction migration): %w", err)
	}
	ctx := context.Background()
	conn, err := m.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("cannot acquire connection: %w", err)
	}
	defer conn.Close()
	if err := restoreForeignKeys(ctx, conn); err != nil {
		return fmt.Errorf("foreign keys were not restored by migration: %w", err)
	}
	if err := checkForeignKeysConn(ctx, conn); err != nil {
		return err
	}
	checksum := checksumOf(file.Content)
	if _, err := conn.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (?, ?, ?, ?)",
		file.Version, file.Name, currentTimestamp(), checksum,
	); err != nil {
		return fmt.Errorf("cannot record migration: %w", err)
	}
	return nil
}

func restoreForeignKeys(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return err
	}
	var enabled int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return err
	}
	if enabled != 1 {
		return fmt.Errorf("PRAGMA foreign_keys is still off")
	}
	return nil
}

func checkForeignKeysTx(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign_key_check failed: %w", err)
	}
	defer rows.Close()
	return findForeignKeyViolation(rows)
}

func checkForeignKeysConn(ctx context.Context, conn *sql.Conn) error {
	rows, err := conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign_key_check failed: %w", err)
	}
	defer rows.Close()
	return findForeignKeyViolation(rows)
}

func findForeignKeyViolation(rows *sql.Rows) error {
	if rows.Next() {
		var table, parent string
		var rowid, fkid sql.NullInt64
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("cannot scan foreign_key_check: %w", err)
		}
		return fmt.Errorf("foreign key violation after migration: table %s references %s", table, parent)
	}
	return rows.Err()
}

// checksumPrefix نشانه الگوریتم SHA-256 در ستون checksum است.
// مقادیر قدیمی بدون پیشوند، با الگوریتم legacy بررسی می‌شوند و پس از
// تأیید، به SHA-256 ارتقا می‌یابند.
const checksumPrefix = "sha256:"

// checksumOf محتوای Migration را با SHA-256 خلاصه می‌کند.
func checksumOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return checksumPrefix + hex.EncodeToString(sum[:])
}

// legacyChecksum الگوریتم قدیمی (uint32 با ضریب ۳۱) برای سازگاری با
// دیتابیس‌هایی که پیش از این تغییر ساخته شده‌اند.
func legacyChecksum(content string) string {
	hash := uint32(0)
	for _, c := range content {
		hash = hash*31 + uint32(c)
	}
	return fmt.Sprintf("%x", hash)
}

// checksumMatches بررسی می‌کند checksum ذخیره‌شده با محتوا می‌خواند یا نه.
func checksumMatches(stored, content string) bool {
	if strings.HasPrefix(stored, checksumPrefix) {
		return stored == checksumOf(content)
	}
	return stored == legacyChecksum(content)
}

// currentTimestamp زمان فعلی به میلی‌ثانیه (UTC)
func currentTimestamp() int64 {
	return time.Now().UTC().UnixMilli()
}
