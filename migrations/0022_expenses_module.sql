-- ============================================================
-- Migration 0022: ماژول هزینه‌ها
-- ============================================================
-- هزینه‌های جاری فروشگاه (اجاره، حقوق، آب و برق، حمل، لوازم مصرفی) که از
-- صندوق یا بانک پرداخت می‌شوند. سند: بدهکار حساب هزینه / بستانکار صندوق.
-- قاعده ثبت با کدهای «جایگزین‌شدنی» نوشته می‌شود: 5100 برای حساب هزینه و
-- 1101 برای صندوق؛ سرویس هزینه با Override حساب واقعی را جایگزین می‌کند.
-- ============================================================

-- --- حساب‌های هزینه تکمیلی ---
INSERT INTO accounts (id, code, name, parent_id, level, nature, account_type, is_control, is_system, effective_from, version, created_at, updated_at)
VALUES
('acc-5104', '5104', 'حمل و نقل',      'acc-5100', 2, 'debit', 'expense', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5105', '5105', 'لوازم مصرفی',    'acc-5100', 2, 'debit', 'expense', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('acc-5199', '5199', 'سایر هزینه‌ها',  'acc-5100', 2, 'debit', 'expense', 0, 1, '2026-01-01', 1, strftime('%s','now')*1000, strftime('%s','now')*1000);

-- --- نوع رویداد و قاعده ثبت ---
INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES ('aet-24', 'expense.recorded', 'ثبت هزینه جاری', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES ('pr-expense-v1', 'expense.recorded', 1, '2026-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-exp-1', 'pr-expense-v1', 1, '5100', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-exp-2', 'pr-expense-v1', 2, '1101', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- --- جدول هزینه‌ها ---
CREATE TABLE expenses (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    document_no TEXT NOT NULL,
    financial_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    expense_account_code TEXT NOT NULL,
    cash_account_id TEXT NOT NULL,
    amount INTEGER NOT NULL CHECK (amount > 0),
    contact_id TEXT,
    description TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id),
    FOREIGN KEY (cash_account_id) REFERENCES cash_accounts(id),
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

CREATE INDEX idx_expenses_date ON expenses(financial_date);
CREATE INDEX idx_expenses_account ON expenses(expense_account_code);
