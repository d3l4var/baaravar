-- ============================================================
-- Migration 0020: تسویه کارت‌خوان و انتقال بین صندوق/بانک
-- ============================================================
-- ۱۱۰۴ «حساب بانکی» به کدینگ اضافه می‌شود تا واریز کارت‌خوان مقصد داشته باشد.
-- قواعد ثبت:
--   pos.settlement → بدهکار بانک (مبلغ واریز) + بدهکار کارمزد / بستانکار وجوه در راه
--   cash.transfer  → بدهکار حساب مقصد / بستانکار حساب مبدأ
-- کدهای ۱۱۰۱ و ۱۱۰۲ در قاعده انتقال فقط جای‌نگهدار هستند و با Override
-- به حساب واقعی مبدأ/مقصد نگاشت می‌شوند.
-- ============================================================

INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type,
                     is_control, is_system, requires_contact, requires_product,
                     is_active, effective_from, version, created_at, updated_at)
VALUES ('acc-1104', '1104', 'حساب بانکی', 'acc-1100', 3, 'debit', 'asset',
        0, 1, 0, 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

INSERT INTO cash_accounts (id, name, account_type, linked_account_id, account_code, is_active, current_balance, created_at, updated_at)
VALUES ('bank-main', 'حساب بانکی اصلی', 'bank', 'acc-1104', '1104', 1, 0, strftime('%s','now')*1000, strftime('%s','now')*1000);

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
('aet-22', 'pos.settlement', 'تسویه کارت‌خوان به بانک', 1, 1, strftime('%s','now')*1000),
('aet-23', 'cash.transfer',  'انتقال بین صندوق و بانک', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
('pr-pos-settle-v1', 'pos.settlement', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-cash-xfer-v1',  'cash.transfer',  1, '2026-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-pos-1', 'pr-pos-settle-v1', 1, '1104', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-pos-2', 'pr-pos-settle-v1', 2, '5201', 'debit',  'cost',         100, NULL, strftime('%s','now')*1000),
('prl-pos-3', 'pr-pos-settle-v1', 3, '1103', 'credit', 'subtotal',     100, NULL, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-xfer-1', 'pr-cash-xfer-v1', 1, '1101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-xfer-2', 'pr-cash-xfer-v1', 2, '1102', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);
