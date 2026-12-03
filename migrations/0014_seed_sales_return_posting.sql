-- ============================================================
-- Migration 0014: ماتریس ثبت برگشت از فروش
-- ============================================================
-- برگشت جزئی از فروش، معکوس کامل سند نیست؛ بنابراین ماتریس ثبت مستقل دارد:
--   sale.returned     → بدهکار «برگشت از فروش» / بستانکار صندوق-دریافتنی
--   sale.return_cost  → بدهکار موجودی کالا / بستانکار بهای تمام‌شده
--
-- نسخه ۱ بر اساس ACCOUNTING_RULES §4 و §9.
-- ============================================================

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
('aet-13', 'sale.returned',    'برگشت از فروش',            1, 1, strftime('%s','now')*1000),
('aet-14', 'sale.return_cost', 'برگشت بهای تمام‌شده فروش', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
('pr-sale-returned-v1',    'sale.returned',    1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-sale-return-cost-v1', 'sale.return_cost', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-sret-1', 'pr-sale-returned-v1',    1, '4101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-sret-2', 'pr-sale-returned-v1',    2, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-sretc-1','pr-sale-return-cost-v1', 1, '1301', 'debit',  'cost',         100, NULL, strftime('%s','now')*1000),
('prl-sretc-2','pr-sale-return-cost-v1', 2, '5001', 'credit', 'cost',         100, NULL, strftime('%s','now')*1000);
