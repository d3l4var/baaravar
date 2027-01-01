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
	// اطمینان از وجود پوشه داده
	dir := filepath.Dir(c.dbPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("cannot create data directory: %w", err)
		}
		if err := os.Chmod(dir, 0700); err != nil {
			return nil, fmt.Errorf("cannot restrict data directory permissions: %w", err)
		}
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

	// Restrict the database and any WAL sidecars. The private parent directory
	// also protects sidecars created later during the process lifetime.
	for _, path := range []string{c.dbPath, c.dbPath + "-wal", c.dbPath + "-shm"} {
		if _, err := os.Stat(path); err == nil {
			if err := os.Chmod(path, 0600); err != nil {
				db.Close()
				return nil, fmt.Errorf("cannot restrict database file permissions: %w", err)
			}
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

	return db, nil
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

	// Fail closed if the applied ledger references a migration that is no
	// longer present, or if a version has been reused under a different name.
	// Silently ignoring either case can make an incomplete schema look current.
	filesByVersion := make(map[int]migrationFile, len(files))
	for _, file := range files {
		filesByVersion[file.Version] = file
	}
	for version, info := range applied {
		file, ok := filesByVersion[version]
		if !ok {
			return fmt.Errorf("applied migration %04d (%s) is missing from migration directory", version, info.Name)
		}
		if info.Name != file.Name {
			return fmt.Errorf("applied migration %04d name mismatch: ledger has %q, file has %q", version, info.Name, file.Name)
		}
	}

	// Never apply a newly introduced lower version after a higher version has
	// already been recorded. That would make the schema history non-monotonic
	// (for example, adding 0051 after a database has already applied 0065).
	for _, file := range files {
		if _, ok := applied[file.Version]; ok {
			continue
		}
		firstLaterApplied := 0
		for version := range applied {
			if version > file.Version && (firstLaterApplied == 0 || version < firstLaterApplied) {
				firstLaterApplied = version
			}
		}
		if firstLaterApplied != 0 {
			return fmt.Errorf(
				"unapplied migration %04d (%s) precedes already applied migration %04d; restore a pre-%04d database or provide an explicit reviewed migration plan",
				file.Version, file.Name, firstLaterApplied, firstLaterApplied)
		}
	}

	// کنترل تغییرناپذیری: Migration اجراشده نباید بعد از اجرا تغییر کند.
	for _, file := range files {
		if info, ok := applied[file.Version]; ok {
			if !checksumMatches(info.Checksum, file.Content) {
				return fmt.Errorf(
					"migration %04d (%s) changed after it was applied: checksum mismatch (stored %s, actual %s)",
					file.Version, file.Name, info.Checksum, checksumOf(file.Content))
			}
			// ارتقای checksum قدیمی به SHA-256 پس از تأیید صحت.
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

// MigrationValidation نتیجهٔ اعتبارسنجی فقط‌خواندنی مهاجرت‌ها.
type MigrationValidation struct {
	Applied    []MigrationStatus // اجراشده و سازگار با فایل
	Pending    []MigrationStatus // فایل موجود ولی اجرانشده
	Missing    []MigrationStatus // در لجر ثبت شده ولی فایلش در پوشه نیست
	Renamed    []MigrationStatus // نام ثبت‌شده با نام فایل متفاوت
	Modified   []MigrationStatus // checksum ذخیره‌شده با محتوای فایل مغایر است
	Duplicates []string          // نسخه‌های تکراری بین فایل‌ها
	Errors     []string          // خطای خواندن دیتابیس/فایل یا تاریخچهٔ غیر یکنوا
	Healthy    bool              // بدون Missing/Renamed/Modified/Duplicate/Error
}

// Validate وضعیت مهاجرت‌ها را بدون هیچ اثر جانبی می‌سنجد.
//
// قرارداد P0: هیچ جدولی ساخته نمی‌شود، هیچ checksumی ارتقا نمی‌یابد و هیچ
// مایگریشنی اجرا نمی‌شود — این کار فقط Up() مجاز است. خطای خواندن دیتابیس یا
// فایل هرگز به‌عنوان سلامت تفسیر نمی‌شود. Pending مشکل صحت نیست و فقط گزارش
// می‌شود؛ مصرف‌کننده (health-check) خودش تصمیم می‌گیرد چگونه طبقه‌بندی کند.
func (m *Migrator) Validate(ctx context.Context) MigrationValidation {
	v := MigrationValidation{Healthy: true}

	// نسخه‌های تکراری: readMigrationFiles روی تکرار خطای سخت می‌دهد؛ برای
	// گزارش ساخت‌یافته، نام فایل‌ها را جداگانه پیش‌اسکن می‌کنیم.
	if v.Duplicates = m.scanDuplicateVersions(); len(v.Duplicates) > 0 {
		v.Healthy = false
		return v
	}

	files, err := m.readMigrationFiles()
	if err != nil {
		v.Errors = append(v.Errors, err.Error())
		v.Healthy = false
		return v
	}

	applied, err := m.getAppliedMigrations()
	if err != nil {
		v.Errors = append(v.Errors, err.Error())
		v.Healthy = false
		return v
	}

	filesByVersion := make(map[int]migrationFile, len(files))
	for _, file := range files {
		filesByVersion[file.Version] = file
	}

	for version, info := range applied {
		st := MigrationStatus{Version: version, Name: info.Name, Applied: true, AppliedAt: info.AppliedAt}
		file, ok := filesByVersion[version]
		if !ok {
			v.Missing = append(v.Missing, st)
			continue
		}
		if info.Name != file.Name {
			v.Renamed = append(v.Renamed, st)
			continue
		}
		if !checksumMatches(info.Checksum, file.Content) {
			v.Modified = append(v.Modified, st)
			continue
		}
		v.Applied = append(v.Applied, st)
	}

	for _, file := range files {
		if _, ok := applied[file.Version]; ok {
			continue
		}
		v.Pending = append(v.Pending, MigrationStatus{Version: file.Version, Name: file.Name})
		// تاریخچهٔ غیر یکنوا: همان شرط fail-closed اجرای Up().
		firstLaterApplied := 0
		for version := range applied {
			if version > file.Version && (firstLaterApplied == 0 || version < firstLaterApplied) {
				firstLaterApplied = version
			}
		}
		if firstLaterApplied != 0 {
			v.Errors = append(v.Errors, fmt.Sprintf(
				"unapplied migration %04d (%s) precedes already applied migration %04d",
				file.Version, file.Name, firstLaterApplied))
		}
	}

	sortMigrationStatuses(v.Applied)
	sortMigrationStatuses(v.Pending)
	sortMigrationStatuses(v.Missing)
	sortMigrationStatuses(v.Renamed)
	sortMigrationStatuses(v.Modified)

	if len(v.Missing) > 0 || len(v.Renamed) > 0 || len(v.Modified) > 0 || len(v.Errors) > 0 {
		v.Healthy = false
	}
	return v
}

// scanDuplicateVersions نسخه‌های تکراری بین نام فایل‌های *.sql را برمی‌گرداند.
func (m *Migrator) scanDuplicateVersions() []string {
	entries, err := os.ReadDir(m.migrationsDir)
	if err != nil {
		return nil // نبود پوشه توسط readMigrationFiles با پیام دقیق گزارش می‌شود
	}
	seen := make(map[int]string)
	var dups []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		parts := strings.SplitN(entry.Name(), "_", 2)
		if len(parts) < 2 {
			continue // نام نامعتبر توسط readMigrationFiles گزارش می‌شود
		}
		version, err := strconv.Atoi(parts[0])
		if err != nil || version <= 0 {
			continue
		}
		if first, ok := seen[version]; ok {
			dups = append(dups, fmt.Sprintf("duplicate migration version %04d: %s and %s", version, first, entry.Name()))
			continue
		}
		seen[version] = entry.Name()
	}
	sort.Strings(dups)
	return dups
}

func sortMigrationStatuses(s []MigrationStatus) {
	sort.Slice(s, func(i, j int) bool { return s[i].Version < s[j].Version })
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
		// Every SQL migration must have an explicit numeric version and name.
		// Ignoring a malformed file can silently omit schema changes.
		parts := strings.SplitN(name, "_", 2)
		if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid migration filename %q: expected NNNN_name.sql", name)
		}

		version, err := strconv.Atoi(parts[0])
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("invalid migration version in filename %q", name)
		}
		for _, existing := range files {
			if existing.Version == version {
				return nil, fmt.Errorf("duplicate migration version %04d: %s and %s", version, existing.Name, name)
			}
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
func (m *Migrator) executeWithoutTransaction(file migrationFile) error {
	// SQLite requires foreign_keys=OFF to be set outside a transaction for
	// table rebuilds. Keep that pragma outside, but execute the rebuild and
	// migration ledger insert atomically on the same pinned connection.
	if strings.Contains(strings.ToLower(file.Content), "pragma foreign_keys = off") {
		return m.executeForeignKeyRebuild(file)
	}
	if _, err := m.db.Exec(file.Content); err != nil {
		return fmt.Errorf("SQL execution failed (no-transaction migration): %w", err)
	}
	checksum := checksumOf(file.Content)
	if _, err := m.db.Exec(
		"INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (?, ?, ?, ?)",
		file.Version, file.Name, currentTimestamp(), checksum,
	); err != nil {
		return fmt.Errorf("cannot record migration: %w", err)
	}
	return nil
}

func (m *Migrator) executeForeignKeyRebuild(file migrationFile) error {
	ctx := context.Background()
	conn, err := m.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("cannot pin SQLite connection for table rebuild: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("cannot disable foreign keys for table rebuild: %w", err)
	}
	reenable := func() error {
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
			return fmt.Errorf("cannot re-enable foreign keys after table rebuild: %w", err)
		}
		var enabled int
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
			return fmt.Errorf("cannot verify foreign-key enforcement: %w", err)
		}
		if enabled != 1 {
			return fmt.Errorf("foreign-key enforcement remained disabled after table rebuild")
		}
		return nil
	}
	committed := false
	defer func() {
		if !committed {
			_ = reenable()
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin atomic table rebuild: %w", err)
	}
	body := strings.Split(file.Content, "\n")
	filtered := make([]string, 0, len(body))
	for _, line := range body {
		trimmed := strings.ToLower(strings.TrimSpace(line))
		switch trimmed {
		case "pragma foreign_keys = off;", "pragma foreign_keys = on;",
			"begin;", "begin transaction;", "begin immediate;", "commit;", "end;":
			// The runner owns the transaction boundary. Strip legacy inline
			// transaction statements while preserving the migration body.
			continue
		}
		filtered = append(filtered, line)
	}
	if _, err := tx.ExecContext(ctx, strings.Join(filtered, "\n")); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("atomic table rebuild failed: %w", err)
	}
	checksum := checksumOf(file.Content)
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (?, ?, ?, ?)",
		file.Version, file.Name, currentTimestamp(), checksum,
	); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("cannot record atomic table rebuild: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit atomic table rebuild: %w", err)
	}
	committed = true
	if err := reenable(); err != nil {
		return err
	}
	return nil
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
