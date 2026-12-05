-- ============================================================
-- Migration 0039: مدیریت چک و سفته
-- ============================================================
-- چک دریافتی تا وصول، نقد نیست: بدهکار ۱۲۰۲ (اسناد دریافتنی) /
-- بستانکار ۱۲۰۱ (مشتریان). وصول → ۱۱۰۱ / ۱۲۰۲. برگشت → ۱۲۰۱ / ۱۲۰۲.
-- چک پرداختی: بدهکار ۲۱۰۱ / بستانکار ۲۱۰۲ (اسناد پرداختنی)؛
-- تسویه → ۲۱۰۲ / ۱۱۰۱.
-- ============================================================

INSERT INTO accounts
 (id, code, name, parent_id, level, nature, account_type, is_control, is_system,
  requires_contact, requires_product, is_active, effective_from, version, created_at, updated_at)
VALUES
 ('acc-1202', '1202', 'اسناد دریافتنی (چک)', 'acc-1200', 3, 'debit', 'asset', 1, 1,
  0, 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
 ('acc-2102', '2102', 'اسناد پرداختنی (چک)', 'acc-2100', 3, 'credit', 'liability', 1, 1,
  0, 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES
 ('aet-26', 'cheque.received', 'دریافت چک از مشتری', 1, 1, strftime('%s','now')*1000),
 ('aet-27', 'cheque.paid', 'صدور چک برای تأمین‌کننده', 1, 1, strftime('%s','now')*1000),
 ('aet-28', 'cheque.collected', 'وصول چک دریافتی', 1, 1, strftime('%s','now')*1000),
 ('aet-29', 'cheque.bounced', 'برگشت چک دریافتی', 1, 1, strftime('%s','now')*1000),
 ('aet-30', 'cheque.settled', 'تسویه چک پرداختی', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES
 ('pr-cheque-received-v1', 'cheque.received', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
 ('pr-cheque-paid-v1', 'cheque.paid', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
 ('pr-cheque-collected-v1', 'cheque.collected', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
 ('pr-cheque-bounced-v1', 'cheque.bounced', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000),
 ('pr-cheque-settled-v1', 'cheque.settled', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines
 (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
 ('prl-chq-r1', 'pr-cheque-received-v1', 1, '1202', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-r2', 'pr-cheque-received-v1', 2, '1201', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-p1', 'pr-cheque-paid-v1', 1, '2101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-p2', 'pr-cheque-paid-v1', 2, '2102', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-c1', 'pr-cheque-collected-v1', 1, '1101', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-c2', 'pr-cheque-collected-v1', 2, '1202', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-b1', 'pr-cheque-bounced-v1', 1, '1201', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-b2', 'pr-cheque-bounced-v1', 2, '1202', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-s1', 'pr-cheque-settled-v1', 1, '2102', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
 ('prl-chq-s2', 'pr-cheque-settled-v1', 2, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

CREATE TABLE cheques (
    id TEXT PRIMARY KEY,
    direction TEXT NOT NULL CHECK (direction IN ('received', 'paid')),
    contact_id TEXT NOT NULL,
    amount INTEGER NOT NULL CHECK (amount > 0),
    due_date TEXT NOT NULL,
    cheque_no TEXT NOT NULL DEFAULT '',
    bank_name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'in_hand'
        CHECK (status IN ('in_hand', 'collected', 'bounced', 'settled')),
    financial_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    business_event_id TEXT,
    notes TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id)
) STRICT;

CREATE INDEX idx_cheques_due ON cheques(due_date);
CREATE INDEX idx_cheques_status ON cheques(status);
