-- ============================================================
-- Migration 0001: تنظیمات، واحدها، دوره مالی
-- ============================================================
-- این Migration جداول پایه سیستم را ایجاد می‌کند.
-- ترتیب: تنظیمات → واحدها → دوره مالی
-- وابستگی: هیچ
-- ============================================================

-- --- PRAGMA های پایه ---
-- توجه: این PRAGMAها در زمان اتصال تنظیم می‌شوند، نه در Migration.
-- اینجا فقط مستندسازی شده‌اند.

-- --- جدول schema_migrations ---
-- پیگیری Migrationهای اجراشده
CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    applied_at INTEGER NOT NULL,
    checksum TEXT NOT NULL
) STRICT;

-- --- جدول settings ---
-- تنظیمات سراسری نرم‌افزار (key-value)
CREATE TABLE settings (
    id TEXT PRIMARY KEY,
    category TEXT NOT NULL
        CHECK (category IN ('general', 'financial', 'tax', 'ui', 'backup', 'barcode')),
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    value_type TEXT NOT NULL DEFAULT 'text'
        CHECK (value_type IN ('text', 'int', 'bool', 'json')),
    description TEXT,
    is_system BOOLEAN NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (category, key)
) STRICT;

-- --- جدول units ---
-- واحدهای عمومی اندازه‌گیری (عدد، کیلوگرم، لیتر، ...)
CREATE TABLE units (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    symbol TEXT NOT NULL,
    unit_type TEXT NOT NULL
        CHECK (unit_type IN ('count', 'weight', 'volume', 'length', 'area')),
    scale INTEGER NOT NULL DEFAULT 1
        CHECK (scale >= 1),
    -- مقیاس: 1 = صحیح، 1000 = سه رقم اعشار
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    UNIQUE (symbol)
) STRICT;

-- --- جدول fiscal_periods ---
-- دوره‌های مالی (مالکیت: ماژول Fiscal)
CREATE TABLE fiscal_periods (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    start_date TEXT NOT NULL,        -- ISO-8601 میلادی
    end_date TEXT NOT NULL,          -- ISO-8601 میلادی
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'closing', 'closed', 'reopened')),
    is_current BOOLEAN NOT NULL DEFAULT 0,
    closed_at INTEGER,
    closed_by TEXT,
    close_reason TEXT,
    created_at INTEGER NOT NULL,
    CHECK (end_date > start_date)
) STRICT;

-- --- جدول stock_locations ---
-- محل‌های نگهداری کالا (حتی اگر نسخه اول فقط یک انبار داشته باشد)
CREATE TABLE stock_locations (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    code TEXT NOT NULL,
    location_type TEXT NOT NULL DEFAULT 'sales'
        CHECK (location_type IN ('sales', 'quarantine', 'waste', 'transit')),
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    UNIQUE (code)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_settings_category_key ON settings(category, key);
CREATE INDEX idx_units_type ON units(unit_type);
CREATE INDEX idx_fiscal_periods_dates ON fiscal_periods(start_date, end_date);
CREATE INDEX idx_fiscal_periods_status ON fiscal_periods(status);
CREATE INDEX idx_stock_locations_type ON stock_locations(location_type);

-- --- داده‌های اولیه ---

-- واحد پیش‌فرض: عدد
INSERT INTO units (id, name, symbol, unit_type, scale, is_active, created_at)
VALUES ('unit-piece', 'عدد', 'عدد', 'count', 1, 1, strftime('%s', 'now') * 1000);

INSERT INTO units (id, name, symbol, unit_type, scale, is_active, created_at)
VALUES ('unit-kg', 'کیلوگرم', 'kg', 'weight', 1000, 1, strftime('%s', 'now') * 1000);

INSERT INTO units (id, name, symbol, unit_type, scale, is_active, created_at)
VALUES ('unit-gram', 'گرم', 'g', 'weight', 1, 1, strftime('%s', 'now') * 1000);

INSERT INTO units (id, name, symbol, unit_type, scale, is_active, created_at)
VALUES ('unit-liter', 'لیتر', 'L', 'volume', 1000, 1, strftime('%s', 'now') * 1000);

-- انبار پیش‌فرض: انبار اصلی فروش
INSERT INTO stock_locations (id, name, code, location_type, is_active, created_at)
VALUES ('loc-main', 'انبار اصلی', 'MAIN', 'sales', 1, strftime('%s', 'now') * 1000);

INSERT INTO stock_locations (id, name, code, location_type, is_active, created_at)
VALUES ('loc-quarantine', 'قرنطینه', 'QUAR', 'quarantine', 1, strftime('%s', 'now') * 1000);

INSERT INTO stock_locations (id, name, code, location_type, is_active, created_at)
VALUES ('loc-waste', 'ضایعات', 'WASTE', 'waste', 1, strftime('%s', 'now') * 1000);

-- تنظیمات پیش‌فرض
INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES ('set-currency', 'general', 'currency', 'RIAL', 'text', 'واحد پول پایه', 1, strftime('%s', 'now') * 1000, strftime('%s', 'now') * 1000);

INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES ('set-calendar', 'ui', 'calendar', 'jalali', 'text', 'تقویم نمایش', 1, strftime('%s', 'now') * 1000, strftime('%s', 'now') * 1000);

INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES ('set-lang', 'ui', 'language', 'fa', 'text', 'زبان رابط کاربری', 1, strftime('%s', 'now') * 1000, strftime('%s', 'now') * 1000);

INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES ('set-backup-auto', 'backup', 'auto_enabled', '1', 'bool', 'پشتیبان‌گیری خودکار', 1, strftime('%s', 'now') * 1000, strftime('%s', 'now') * 1000);

INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES ('set-backup-interval', 'backup', 'interval_hours', '24', 'int', 'فاصله پشتیبان‌گیری (ساعت)', 1, strftime('%s', 'now') * 1000, strftime('%s', 'now') * 1000);

INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES ('set-backup-max', 'backup', 'max_versions', '7', 'int', 'حداکثر نسخه‌های پشتیبان', 1, strftime('%s', 'now') * 1000, strftime('%s', 'now') * 1000);

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (1, 'settings_units_fiscal_periods', strftime('%s', 'now') * 1000, '0001_checksum_placeholder');
