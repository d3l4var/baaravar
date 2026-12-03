-- ============================================================
-- Migration 0015: ماتریس ثبت فروش نسیه و تسویه نقدی خرید
-- ============================================================
-- بدون این قواعد، خرید نقدی یک «پرداختنی» دائمی و فروش نسیه یک «صندوق»
-- بیش‌برآورد باقی می‌گذاشت. تفکیک ثبت به دو مرحله، دفتر کل را با واقعیت
-- تسویه هماهنگ می‌کند:
--   sale.credit_posted   → بدهکار دریافتنی مشتری / بستانکار فروش
--   sale.cash_received   → بدهکار صندوق / بستانکار دریافتنی (بخش پرداخت‌شده)
--   purchase.cash_paid   → بدهکار پرداختنی تأمین‌کننده / بستانکار صندوق
-- ============================================================

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
('aet-15', 'sale.credit_posted', 'فروش نسیه',                1, 1, strftime('%s','now')*1000),
('aet-16', 'sale.cash_received', 'دریافت هم‌زمان با فروش',    1, 1, strftime('%s','now')*1000),
('aet-17', 'purchase.cash_paid', 'پرداخت هم‌زمان با خرید',    1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
('pr-sale-credit-v1',     'sale.credit_posted', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-sale-cash-rcv-v1',   'sale.cash_received', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-purchase-cash-v1',   'purchase.cash_paid', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000);

-- فروش نسیه: کل مبلغ فاکتور به دریافتنی می‌رود
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-scr-1', 'pr-sale-credit-v1', 1, '1201', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-scr-2', 'pr-sale-credit-v1', 2, '4001', 'credit', 'subtotal',     100, NULL, strftime('%s','now')*1000),
('prl-scr-3', 'pr-sale-credit-v1', 3, '4102', 'debit',  'discount',     100, NULL, strftime('%s','now')*1000),
('prl-scr-4', 'pr-sale-credit-v1', 4, '2200', 'credit', 'tax',          100, NULL, strftime('%s','now')*1000);

-- دریافت هم‌زمان با فروش نسیه: تبدیل بخشی از دریافتنی به صندوق
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-scrc-1', 'pr-sale-cash-rcv-v1', 1, '1101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-scrc-2', 'pr-sale-cash-rcv-v1', 2, '1201', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- پرداخت هم‌زمان با خرید: کاهش پرداختنی و صندوق
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-pcp-1', 'pr-purchase-cash-v1', 1, '2101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-pcp-2', 'pr-purchase-cash-v1', 2, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);
