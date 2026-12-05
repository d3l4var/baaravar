-- ============================================================
-- Migration 0036: برگشت خرید با مالیات
-- ============================================================
-- قاعده purchase.returned نسخه ۱ فقط دو خط داشت (بدهی تأمین‌کننده /
-- موجودی) و مالیات ورودی (۲۲۰۰) را معکوس نمی‌کرد؛ در نتیجه پس از هر
-- برگشت خریدِ مشمول مالیات، دارایی مالیاتی موهومی روی دفتر می‌ماند و
-- بدهی تأمین‌کننده به اندازه مبلغ فاکتور کاهش نمی‌یافت.
--
-- نسخه ۲ سه خط دارد:
--   ۲۱۰۱ بدهکار = مبلغ برگشت (کالا + مالیات)
--   ۱۳۰۱ بستانکار = بهای تمام‌شده کالای برگشتی (بدون مالیات)
--   ۲۲۰۰ بستانکار = سهم مالیات ورودی
-- ============================================================

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES ('pr-purchase-returned-v2', 'purchase.returned', 2, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
 ('prl-prt2-1', 'pr-purchase-returned-v2', 1, '2101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-prt2-2', 'pr-purchase-returned-v2', 2, '1301', 'credit', 'cost',         100, NULL, strftime('%s','now')*1000),
 ('prl-prt2-3', 'pr-purchase-returned-v2', 3, '2200', 'credit', 'tax',          100, NULL, strftime('%s','now')*1000);

UPDATE posting_rules SET is_active = 0
 WHERE event_type_code = 'purchase.returned' AND version < 2;
