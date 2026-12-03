-- ============================================================
-- Migration 0013: داده‌های پایه عملیاتی (محل انبار پیش‌فرض + ماتریس ثبت)
-- ============================================================
-- این Migration هیچ جدولی نمی‌سازد؛ فقط داده‌های مرجع لازم برای
-- موتور ثبت حسابداری (posting_rules) و سند انبار (stock_locations) را
-- به‌صورت نسخه‌گذاری‌شده وارد می‌کند.
--
-- نکته: نسخه ۱ ماتریس ثبت بر اساس ACCOUNTING_RULES §4 و MODULE_CONTRACTS §7.
-- تغییر قواعد در آینده باید با نسخه جدید (version = 2) و effective_from انجام شود،
-- نه با ویرایش این ردیف‌ها؛ اسناد تاریخی با نسخه زمان ثبت خود باقی می‌مانند.
-- ============================================================

-- --- محل‌های انبار پیش‌فرض قبلاً در Migration 0001 وارد شده‌اند (loc-main / loc-quarantine / loc-waste) ---

-- --- انواع رویداد حسابداری که فقط در لایه حسابداری معنا دارند ---
-- (رویداد کسب‌وکار مربوطه همان sale.posted است؛ این نوع، ثبت بهای تمام‌شده را
--  از ثبت درآمد جدا می‌کند تا هر سند یک ماتریس ثبت مستقل داشته باشد.)
INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES ('aet-12', 'sale.cost_posted', 'ثبت بهای کالای فروش‌رفته', 1, 1, strftime('%s','now')*1000);

-- --- ماتریس ثبت نسخه ۱ ---
INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
('pr-sale-posted-v1',       'sale.posted',       1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-sale-cost-v1',         'sale.cost_posted',  1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-sale-reversed-v1',     'sale.reversed',     1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-purchase-posted-v1',   'purchase.posted',   1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-purchase-returned-v1', 'purchase.returned', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-inv-revalued-v1',      'inventory.revalued',1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-stock-adjusted-v1',    'stock.adjusted',    1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-cash-received-v1',     'cash.received',     1, '2026-01-01', NULL, 1, strftime('%s','now')*1000),
('pr-cash-paid-v1',         'cash.paid',         1, '2026-01-01', NULL, 1, strftime('%s','now')*1000);

-- فروش نقدی: صندوق (بدهکار) = فروش خالص + مالیات − تخفیف
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-sale-1', 'pr-sale-posted-v1', 1, '1101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-sale-2', 'pr-sale-posted-v1', 2, '4001', 'credit', 'subtotal',     100, NULL, strftime('%s','now')*1000),
('prl-sale-3', 'pr-sale-posted-v1', 3, '4102', 'debit',  'discount',     100, NULL, strftime('%s','now')*1000),
('prl-sale-4', 'pr-sale-posted-v1', 4, '2200', 'credit', 'tax',          100, NULL, strftime('%s','now')*1000);

-- بهای کالای فروش‌رفته: بدهکار بهای تمام‌شده / بستانکار موجودی کالا
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-cost-1', 'pr-sale-cost-v1', 1, '5001', 'debit',  'cost', 100, NULL, strftime('%s','now')*1000),
('prl-cost-2', 'pr-sale-cost-v1', 2, '1301', 'credit', 'cost', 100, NULL, strftime('%s','now')*1000);

-- معکوس فروش
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-rev-1', 'pr-sale-reversed-v1', 1, '4001', 'debit',  'subtotal',     100, NULL, strftime('%s','now')*1000),
('prl-rev-2', 'pr-sale-reversed-v1', 2, '2200', 'debit',  'tax',          100, NULL, strftime('%s','now')*1000),
('prl-rev-3', 'pr-sale-reversed-v1', 3, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-rev-4', 'pr-sale-reversed-v1', 4, '4102', 'credit', 'discount',     100, NULL, strftime('%s','now')*1000);

-- خرید نسیه: موجودی کالا / پرداختنی تأمین‌کننده
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-pur-1', 'pr-purchase-posted-v1', 1, '1301', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-pur-2', 'pr-purchase-posted-v1', 2, '2101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- برگشت به تأمین‌کننده
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-pret-1', 'pr-purchase-returned-v1', 1, '2101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-pret-2', 'pr-purchase-returned-v1', 2, '1301', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- تعدیل ارزش‌گذاری موقت کسری
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-rv-1', 'pr-inv-revalued-v1', 1, '5001', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-rv-2', 'pr-inv-revalued-v1', 2, '1301', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- اصلاح انبار: موجودی کالا / حساب واسط ارزش‌گذاری
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-adj-1', 'pr-stock-adjusted-v1', 1, '1301', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-adj-2', 'pr-stock-adjusted-v1', 2, '6001', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- دریافت از مشتری
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-cr-1', 'pr-cash-received-v1', 1, '1101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-cr-2', 'pr-cash-received-v1', 2, '1201', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- پرداخت به تأمین‌کننده
INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-cp-1', 'pr-cash-paid-v1', 1, '2101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-cp-2', 'pr-cash-paid-v1', 2, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);
