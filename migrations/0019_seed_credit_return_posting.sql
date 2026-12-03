-- ============================================================
-- Migration 0019: ماتریس ثبت برگشت فروش نسیه
-- ============================================================
-- برگشت فروش نسیه نباید صندوق را تغییر دهد؛ باید دریافتنی مشتری را کاهش دهد.
-- اگر مانده مطالبه کمتر از مبلغ برگشت باشد، مازاد به «بستانکاری مشتری»
-- (پیش‌دریافت مشتریان) منتقل می‌شود تا فروشگاه بدهکار مشتری شود.
-- ============================================================

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
('aet-20', 'sale.returned_credit',  'برگشت از فروش نسیه (کاهش دریافتنی)', 1, 1, strftime('%s','now')*1000),
('aet-21', 'customer.credit_balance', 'بستانکاری مشتری (مازاد برگشت)',    1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
('pr-sale-ret-credit-v1', 'sale.returned_credit',   1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-cust-credit-v1',     'customer.credit_balance', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-src-1', 'pr-sale-ret-credit-v1', 1, '4101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-src-2', 'pr-sale-ret-credit-v1', 2, '1201', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-ccb-1', 'pr-cust-credit-v1',     1, '4101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-ccb-2', 'pr-cust-credit-v1',     2, '2300', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);
