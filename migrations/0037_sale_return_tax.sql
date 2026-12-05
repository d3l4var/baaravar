-- ============================================================
-- Migration 0037: برگشت فروش با مالیات
-- ============================================================
-- قاعده‌های sale.returned و sale.returned_credit فقط دو خط داشتند و مالیات
-- خروجی (۲۲۰۰) را معکوس نمی‌کردند؛ در نتیجه پس از برگشت یک فروش مشمول
-- مالیات، بدهی مالیاتی فروشگاه کاهش نمی‌یافت.
--
-- نسخه ۲ هر سه قاعده سه خط دارد:
--   ۴۱۰۱ بدهکار = مبلغ خالص برگشت (بدون مالیات)
--   ۲۲۰۰ بدهکار = سهم مالیات خروجی
--   ۱۱۰۱/۱۲۰۱/۲۳۰۰ بستانکار = مبلغ ناخالص برگشت
-- ============================================================

-- برگشت فروش نقدی
INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES ('pr-sale-returned-v2', 'sale.returned', 2, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
 ('prl-srt2-1', 'pr-sale-returned-v2', 1, '4101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-srt2-2', 'pr-sale-returned-v2', 2, '2200', 'debit',  'tax',          100, NULL, strftime('%s','now')*1000),
 ('prl-srt2-3', 'pr-sale-returned-v2', 3, '1101', 'credit', 'total',        100, NULL, strftime('%s','now')*1000);

-- برگشت فروش نسیه (کاهش دریافتنی)
INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES ('pr-sale-returned-credit-v2', 'sale.returned_credit', 2, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
 ('prl-src2-1', 'pr-sale-returned-credit-v2', 1, '4101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-src2-2', 'pr-sale-returned-credit-v2', 2, '2200', 'debit',  'tax',          100, NULL, strftime('%s','now')*1000),
 ('prl-src2-3', 'pr-sale-returned-credit-v2', 3, '1201', 'credit', 'total',        100, NULL, strftime('%s','now')*1000);

-- مازاد برگشت نسیه (بستانکاری مشتری)
INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES ('pr-customer-credit-v2', 'customer.credit_balance', 2, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
 ('prl-ccb2-1', 'pr-customer-credit-v2', 1, '4101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-ccb2-2', 'pr-customer-credit-v2', 2, '2200', 'debit',  'tax',          100, NULL, strftime('%s','now')*1000),
 ('prl-ccb2-3', 'pr-customer-credit-v2', 3, '2300', 'credit', 'total',        100, NULL, strftime('%s','now')*1000);

UPDATE posting_rules SET is_active = 0
 WHERE event_type_code IN ('sale.returned', 'sale.returned_credit', 'customer.credit_balance')
   AND version < 2;
