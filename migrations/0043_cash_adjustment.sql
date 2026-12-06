-- ============================================================
-- Migration 0043: تعدیل دستی مانده صندوق/بانک
-- ============================================================
-- کاربر مانده واقعی حساب را وارد می‌کند و سیستم اختلاف را با سند تعدیل
-- ثبت می‌کند (نه با تغییر مستقیم عدد). افزایش → سایر درآمدها (4901)،
-- کاهش → سایر هزینه‌ها (5199).
-- ============================================================

INSERT INTO accounts
 (id, code, name, parent_id, level, nature, account_type, is_control, is_system,
  requires_contact, requires_product, is_active, effective_from, version, created_at, updated_at)
VALUES
 ('acc-4901', '4901', 'سایر درآمدها', 'acc-4000', 3, 'credit', 'revenue', 0, 1,
  0, 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
 ('aet-31', 'cash.adjustment_increase', 'تعدیل افزایشی مانده صندوق/بانک', 1, 1, strftime('%s','now')*1000),
 ('aet-32', 'cash.adjustment_decrease', 'تعدیل کاهشی مانده صندوق/بانک', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
 ('pr-cash-adj-inc-v1', 'cash.adjustment_increase', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
 ('pr-cash-adj-dec-v1', 'cash.adjustment_decrease', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
 ('prl-cadj-i1', 'pr-cash-adj-inc-v1', 1, '1101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-cadj-i2', 'pr-cash-adj-inc-v1', 2, '4901', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-cadj-d1', 'pr-cash-adj-dec-v1', 1, '5199', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-cadj-d2', 'pr-cash-adj-dec-v1', 2, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);
