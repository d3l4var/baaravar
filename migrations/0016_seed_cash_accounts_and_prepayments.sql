-- ============================================================
-- Migration 0016: صندوق/کارت‌خوان پیش‌فرض و ماتریس پیش‌دریافت/پیش‌پرداخت
-- ============================================================
-- cash_accounts.account_code نگاشت حساب این صندوق در دفتر کل را نگه می‌دارد؛
-- موتور ثبت، کد حساب قاعده را با این کد جایگزین می‌کند (Override).
-- ============================================================

INSERT INTO cash_accounts (id, name, account_type, linked_account_id, account_code, is_active, current_balance, created_at, updated_at)
VALUES
('cash-main', 'صندوق فروش', 'cash', 'acc-1101', '1101', 1, 0, strftime('%s','now')*1000, strftime('%s','now')*1000),
('pos-main',  'کارت‌خوان فروشگاه', 'pos', 'acc-1103', '1103', 1, 0, strftime('%s','now')*1000, strftime('%s','now')*1000);

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
('aet-18', 'customer.prepayment', 'پیش‌دریافت مشتری',     1, 1, strftime('%s','now')*1000),
('aet-19', 'supplier.prepayment', 'پیش‌پرداخت تأمین‌کننده', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
('pr-cust-prepay-v1', 'customer.prepayment', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-sup-prepay-v1',  'supplier.prepayment', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000);

-- پیش‌دریافت مشتری: بدهکار صندوق / بستانکار پیش‌دریافت مشتریان (بدهی)
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-cprep-1', 'pr-cust-prepay-v1', 1, '1101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-cprep-2', 'pr-cust-prepay-v1', 2, '2300', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- پیش‌پرداخت تأمین‌کننده: بدهکار پیش‌پرداخت / بستانکار صندوق
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-sprep-1', 'pr-sup-prepay-v1', 1, '1401', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-sprep-2', 'pr-sup-prepay-v1', 2, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);
