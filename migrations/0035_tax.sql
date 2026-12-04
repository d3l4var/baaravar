-- ============================================================
-- Migration 0035: فعال‌سازی مالیات و قاعده ثبت خرید با مالیات
-- ============================================================
-- ستون‌های line_tax/tax_total از ابتدا در اسکیما بودند ولی هیچ منطقی آن‌ها
-- را پر نمی‌کرد. اکنون نرخ مالیات در تنظیمات است و سرویس فروش/خرید آن را
-- محاسبه و در سند ثبت می‌کند.
-- ============================================================

-- --- تنظیمات مالیات (پیش‌فرض غیرفعال تا فروشگاه نرخ خود را وارد کند) ---
INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES
 ('set-tax-enabled', 'tax', 'enabled', '0', 'bool',
  'محاسبه مالیات بر ارزش افزوده در فروش و خرید', 0, strftime('%s','now')*1000, strftime('%s','now')*1000),
 ('set-tax-rate', 'tax', 'rate_bp', '900', 'int',
  'نرخ مالیات به پایه یک‌ده‌هزارم (۹۰۰ = ۹٪)', 0, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- --- افزودن منبع مبلغ «total» (جمع نهایی سند) ---
-- قاعده خرید با مالیات به خطی نیاز دارد که جمع ناخالص را بستانکار کند.
CREATE TABLE posting_rule_lines_new (
    id TEXT PRIMARY KEY,
    posting_rule_id TEXT NOT NULL,
    line_order INTEGER NOT NULL,
    account_code TEXT NOT NULL,
    entry_type TEXT NOT NULL CHECK (entry_type IN ('debit', 'credit')),
    amount_source TEXT NOT NULL
        CHECK (amount_source IN ('fixed', 'event_amount', 'subtotal', 'tax', 'discount', 'cost', 'remainder', 'total')),
    amount_factor INTEGER NOT NULL DEFAULT 100,
    dimension_type TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (posting_rule_id) REFERENCES posting_rules(id),
    FOREIGN KEY (account_code) REFERENCES accounts(code),
    UNIQUE (posting_rule_id, line_order)
) STRICT;

INSERT INTO posting_rule_lines_new
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
SELECT id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at
  FROM posting_rule_lines;

DROP TABLE posting_rule_lines;
ALTER TABLE posting_rule_lines_new RENAME TO posting_rule_lines;

-- --- قاعده جدید ثبت خرید: موجودی (خالص) + مالیات ورودی + بدهی (ناخالص) ---
INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES ('pr-purchase-tax-v2', 'purchase.posted', 2, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
 ('prl-ptx-1', 'pr-purchase-tax-v2', 1, '1301', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-ptx-2', 'pr-purchase-tax-v2', 2, '2200', 'debit',  'tax',          100, NULL, strftime('%s','now')*1000),
 ('prl-ptx-3', 'pr-purchase-tax-v2', 3, '2101', 'credit', 'total',        100, NULL, strftime('%s','now')*1000);

-- نسخه قبلی غیرفعال می‌شود تا موتور فقط نسخه ۲ را انتخاب کند.
UPDATE posting_rules SET is_active = 0
 WHERE event_type_code = 'purchase.posted' AND version < 2;
