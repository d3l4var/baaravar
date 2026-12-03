-- ============================================================
-- Migration 0005: حساب‌ها، کدینگ، ابعاد تحلیلی و قواعد ثبت
-- ============================================================
-- ساختار کدینگ حسابداری سلسله‌مراتب و قواعد ثبت خودکار.
-- وابستگی: 0001 (settings), 0003 (products), 0004 (contacts)
-- ============================================================

-- --- جدول accounts ---
-- ساختار سلسله‌مراتبی حساب‌ها (کل → معین → تفصیلی)
CREATE TABLE accounts (
    id TEXT PRIMARY KEY,
    code TEXT NOT NULL,                  -- کد حساب (مثلاً 1100)
    name TEXT NOT NULL,
    parent_id TEXT,                      -- حساب والد
    level INTEGER NOT NULL
        CHECK (level IN (1, 2, 3, 4)),  -- 1=کل، 2=معین، 3=تفصیلی، 4=بعد تحلیلی
    nature TEXT NOT NULL
        CHECK (nature IN ('debit', 'credit')),
    account_type TEXT NOT NULL
        CHECK (account_type IN (
            'asset', 'liability', 'equity',
            'revenue', 'expense', 'cost',
            'contra_revenue', 'intermediate', 'control'
        )),
    is_control BOOLEAN NOT NULL DEFAULT 0,   -- حساب کنترلی
    is_system BOOLEAN NOT NULL DEFAULT 0,    -- حساب سیستمی (محافظت‌شده)
    requires_contact BOOLEAN NOT NULL DEFAULT 0, -- نیاز به بُعد شخص
    requires_product BOOLEAN NOT NULL DEFAULT 0,  -- نیاز به بُعد کالا
    is_active BOOLEAN NOT NULL DEFAULT 1,
    effective_from TEXT NOT NULL,         -- ISO-8601
    version INTEGER NOT NULL DEFAULT 1,   -- نسخه ساختار حساب‌ها
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (parent_id)
        REFERENCES accounts(id),
    UNIQUE (code)
) STRICT;

-- --- جدول account_versions ---
-- نسخه‌های ساختار حساب‌ها (تغییر کدینگ نباید اسناد تاریخی را تغییر دهد)
CREATE TABLE account_versions (
    id TEXT PRIMARY KEY,
    version INTEGER NOT NULL,
    effective_from TEXT NOT NULL,
    effective_until TEXT,
    change_reason TEXT,
    created_at INTEGER NOT NULL,
    UNIQUE (version)
) STRICT;

-- --- جدول accounting_event_types ---
-- کاتالوگ انواع رویداد حسابداری
CREATE TABLE accounting_event_types (
    id TEXT PRIMARY KEY,
    event_type_code TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL,
    posting_rule_version INTEGER NOT NULL DEFAULT 1,
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL
) STRICT;

-- --- جدول posting_rules ---
-- قواعد ثبت نسخه‌گذاری‌شده (موتور ثبت خودکار)
CREATE TABLE posting_rules (
    id TEXT PRIMARY KEY,
    event_type_code TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    effective_from TEXT NOT NULL,
    effective_until TEXT,
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (event_type_code)
        REFERENCES accounting_event_types(event_type_code),
    UNIQUE (event_type_code, version)
) STRICT;

-- --- جدول posting_rule_lines ---
-- اقلام ثبت برای هر قاعده (بدهکار/بستانکار)
CREATE TABLE posting_rule_lines (
    id TEXT PRIMARY KEY,
    posting_rule_id TEXT NOT NULL,
    line_order INTEGER NOT NULL,
    account_code TEXT NOT NULL,
    entry_type TEXT NOT NULL
        CHECK (entry_type IN ('debit', 'credit')),
    amount_source TEXT NOT NULL
        CHECK (amount_source IN ('fixed', 'event_amount', 'subtotal', 'tax', 'discount', 'cost', 'remainder')),
    amount_factor INTEGER NOT NULL DEFAULT 100,  -- ضریب درصد (100 = کامل، 10 = ۱۰٪)
    dimension_type TEXT,                          -- بُعد تحلیلی اگر لازم
    created_at INTEGER NOT NULL,
    FOREIGN KEY (posting_rule_id)
        REFERENCES posting_rules(id),
    FOREIGN KEY (account_code)
        REFERENCES accounts(code)
) STRICT;

-- --- جدول accounting_dimensions ---
-- ابعاد تحلیلی (کالا، شخص، انبار)
CREATE TABLE accounting_dimensions (
    id TEXT PRIMARY KEY,
    dimension_type TEXT NOT NULL
        CHECK (dimension_type IN ('product', 'contact', 'stock_location', 'cost_center')),
    dimension_ref_id TEXT NOT NULL,       -- شناسه موجودیت مرتبط
    dimension_code TEXT,                  -- کد نمایشی
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    UNIQUE (dimension_type, dimension_ref_id)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_accounts_code ON accounts(code);
CREATE INDEX idx_accounts_parent ON accounts(parent_id);
CREATE INDEX idx_accounts_type ON accounts(account_type);
CREATE INDEX idx_accounts_control ON accounts(is_control);
CREATE INDEX idx_accounts_active ON accounts(is_active);
CREATE INDEX idx_posting_rules_event ON posting_rules(event_type_code);
CREATE INDEX idx_posting_rule_lines_rule ON posting_rule_lines(posting_rule_id);
CREATE INDEX idx_dimensions_type ON accounting_dimensions(dimension_type);
CREATE INDEX idx_dimensions_ref ON accounting_dimensions(dimension_type, dimension_ref_id);

-- --- داده‌های اولیه: کدینگ پایه ---
-- ساختار سلسله‌مراتبی حساب‌های پایه
-- دارایی‌ها
INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type, is_control, is_system, effective_from, version, created_at, updated_at)
VALUES
('acc-1000', '1000', 'دارایی‌ها', NULL, 1, 'debit', 'asset', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1100', '1100', 'نقد و بانک', 'acc-1000', 2, 'debit', 'asset', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1101', '1101', 'صندوق فروش', 'acc-1100', 3, 'debit', 'asset', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1102', '1102', 'تنخواه', 'acc-1100', 3, 'debit', 'asset', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1103', '1103', 'وجوه در راه کارت‌خوان', 'acc-1100', 3, 'debit', 'asset', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1200', '1200', 'دریافتنی‌ها', 'acc-1000', 2, 'debit', 'asset', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1201', '1201', 'مشتریان', 'acc-1200', 3, 'debit', 'asset', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1300', '1300', 'موجودی کالا', 'acc-1000', 2, 'debit', 'asset', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1301', '1301', 'موجودی کالای تجاری', 'acc-1300', 3, 'debit', 'asset', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1400', '1400', 'پیش‌پرداخت‌ها', 'acc-1000', 2, 'debit', 'asset', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-1401', '1401', 'پیش‌پرداخت تأمین‌کنندگان', 'acc-1400', 3, 'debit', 'asset', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- بدهی‌ها
INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type, is_control, is_system, effective_from, version, created_at, updated_at)
VALUES
('acc-2000', '2000', 'بدهی‌ها', NULL, 1, 'credit', 'liability', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-2100', '2100', 'پرداختنی‌ها', 'acc-2000', 2, 'credit', 'liability', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-2101', '2101', 'تأمین‌کنندگان', 'acc-2100', 3, 'credit', 'liability', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-2200', '2200', 'مالیات و عوارض پرداختنی', 'acc-2000', 2, 'credit', 'liability', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-2300', '2300', 'پیش‌دریافت مشتریان', 'acc-2000', 2, 'credit', 'liability', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- حقوق مالکانه
INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type, is_control, is_system, effective_from, version, created_at, updated_at)
VALUES
('acc-3000', '3000', 'حقوق مالکانه', NULL, 1, 'credit', 'equity', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-3001', '3001', 'سرمایه', 'acc-3000', 2, 'credit', 'equity', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- درآمدها
INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type, is_control, is_system, effective_from, version, created_at, updated_at)
VALUES
('acc-4000', '4000', 'درآمدها', NULL, 1, 'credit', 'revenue', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-4100', '4100', 'فروش کالا', 'acc-4000', 2, 'credit', 'revenue', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-4101', '4101', 'برگشت از فروش', 'acc-4100', 2, 'debit', 'contra_revenue', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- بهای تمام‌شده و هزینه‌ها
INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type, is_control, is_system, effective_from, version, created_at, updated_at)
VALUES
('acc-5000', '5000', 'بهای تمام‌شده', NULL, 1, 'debit', 'cost', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5001', '5001', 'بهای کالای فروش‌رفته', 'acc-5000', 2, 'debit', 'cost', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5100', '5100', 'هزینه‌های عملیاتی', NULL, 1, 'debit', 'expense', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5101', '5101', 'اجاره', 'acc-5100', 2, 'debit', 'expense', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5102', '5102', 'حقوق', 'acc-5100', 2, 'debit', 'expense', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5103', '5103', 'آب و برق و گاز', 'acc-5100', 2, 'debit', 'expense', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5200', '5200', 'هزینه‌های مالی', NULL, 1, 'debit', 'expense', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5201', '5201', 'کارمزد بانکی', 'acc-5200', 2, 'debit', 'expense', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- حساب‌های واسط و کنترلی
INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type, is_control, is_system, effective_from, version, created_at, updated_at)
VALUES
('acc-6000', '6000', 'حساب‌های واسط و کنترلی', NULL, 1, 'debit', 'intermediate', 1, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-6001', '6001', 'ارزش‌گذاری موقت', 'acc-6000', 2, 'debit', 'intermediate', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- نسخه اولیه کدینگ
INSERT INTO account_versions (id, version, effective_from, effective_until, change_reason, created_at)
VALUES ('av-1', 1, '2026-01-01', NULL, 'کدینگ پایه اولیه', strftime('%s','now')*1000);

-- انواع رویداد حسابداری
INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
('aet-01', 'sale.posted', 'فروش قطعی', 1, 1, strftime('%s','now')*1000),
('aet-02', 'sale.reversed', 'معکوس فروش', 1, 1, strftime('%s','now')*1000),
('aet-03', 'purchase.posted', 'خرید قطعی', 1, 1, strftime('%s','now')*1000),
('aet-04', 'purchase.received', 'دریافت کالای خرید', 1, 1, strftime('%s','now')*1000),
('aet-05', 'purchase.returned', 'برگشت از خرید', 1, 1, strftime('%s','now')*1000),
('aet-06', 'stock.adjusted', 'اصلاح انبار', 1, 1, strftime('%s','now')*1000),
('aet-07', 'cash.received', 'دریافت وجه', 1, 1, strftime('%s','now')*1000),
('aet-08', 'cash.paid', 'پرداخت وجه', 1, 1, strftime('%s','now')*1000),
('aet-09', 'inventory.revalued', 'تعدیل ارزش‌گذاری', 1, 1, strftime('%s','now')*1000),
('aet-10', 'cost.method_changed', 'تغییر روش بهای تمام‌شده', 1, 1, strftime('%s','now')*1000),
('aet-11', 'fiscal_period.closed', 'بستن دوره مالی', 1, 1, strftime('%s','now')*1000);

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (5, 'accounts_chart_posting_rules', strftime('%s', 'now') * 1000, '0005_checksum_placeholder');
