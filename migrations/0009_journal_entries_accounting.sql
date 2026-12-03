-- ============================================================
-- Migration 0009: دفتر کل، اسناد حسابداری و مانده افتتاحیه
-- ============================================================
-- FIX BUG-001: BOOLEAN → INTEGER (در این فایل BOOLEAN وجود ندارد)
-- FIX BUG-003: Trigger توازن سند — منطق اشتباه اصلاح شد
--   قدیم: COUNT(*)=COUNT(*) همیشه true بود + total_debit/total_credit از journal_entries می‌خواند
--   جدید: مقایسه SUM(debit) و SUM(credit) از journal_lines، فقط وقتی سند posted می‌شود
--
-- نکته مهم: کنترل توازن اصلی در Application (Go) انجام می‌شود.
-- این Trigger فقط خط آخر دفاعی است.
-- چالش: Trigger بعد از INSERT هر خط اجرا می‌شود، پس در وسط ثبت سند
-- (وقتی هنوز همه خطوط ثبت نشده‌اند) نباید چک کند.
-- راه‌حل: Trigger فقط روی UPDATE وضعیت journal_entries به 'posted' اجرا می‌شود.
-- ============================================================

CREATE TABLE journal_entries (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    document_no TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    financial_date TEXT NOT NULL,
    description TEXT,
    total_debit INTEGER NOT NULL DEFAULT 0,
    total_credit INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'posted', 'reversed')),
    reversed_by TEXT,
    source_event_type TEXT NOT NULL,
    posting_rule_version INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    posted_at INTEGER,
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id),
    CHECK (total_debit >= 0),
    CHECK (total_credit >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

CREATE TABLE journal_lines (
    id TEXT PRIMARY KEY,
    journal_entry_id TEXT NOT NULL,
    line_order INTEGER NOT NULL,
    account_id TEXT NOT NULL,
    account_code TEXT NOT NULL,
    debit INTEGER NOT NULL DEFAULT 0,
    credit INTEGER NOT NULL DEFAULT 0,
    description TEXT,
    dimension_type TEXT,
    dimension_ref_id TEXT,
    source_document_id TEXT,
    source_document_type TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (journal_entry_id) REFERENCES journal_entries(id),
    FOREIGN KEY (account_id) REFERENCES accounts(id),
    CHECK (debit >= 0),
    CHECK (credit >= 0),
    CHECK ((debit > 0 AND credit = 0) OR (debit = 0 AND credit > 0)),
    CHECK (NOT (debit > 0 AND credit > 0))
) STRICT;

CREATE TABLE opening_balances (
    id TEXT PRIMARY KEY,
    fiscal_period_id TEXT NOT NULL,
    account_id TEXT NOT NULL,
    account_code TEXT NOT NULL,
    debit INTEGER NOT NULL DEFAULT 0,
    credit INTEGER NOT NULL DEFAULT 0,
    product_id TEXT,
    quantity INTEGER,
    unit_cost INTEGER,
    contact_id TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id),
    FOREIGN KEY (account_id) REFERENCES accounts(id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    CHECK (debit >= 0),
    CHECK (credit >= 0),
    CHECK (NOT (debit > 0 AND credit > 0)),
    CHECK (quantity IS NULL OR quantity >= 0),
    CHECK (unit_cost IS NULL OR unit_cost >= 0)
) STRICT;

CREATE INDEX idx_journal_entries_event ON journal_entries(business_event_id);
CREATE INDEX idx_journal_entries_period ON journal_entries(fiscal_period_id);
CREATE INDEX idx_journal_entries_date ON journal_entries(financial_date);
CREATE INDEX idx_journal_entries_status ON journal_entries(status);
CREATE INDEX idx_journal_lines_entry ON journal_lines(journal_entry_id);
CREATE INDEX idx_journal_lines_account ON journal_lines(account_id);
CREATE INDEX idx_journal_lines_dimension ON journal_lines(dimension_type, dimension_ref_id);
CREATE INDEX idx_opening_balances_period ON opening_balances(fiscal_period_id);
CREATE INDEX idx_opening_balances_account ON opening_balances(account_id);

-- --- BUG-003 FIX: Trigger توازن سند ---
-- فقط وقتی وضعیت journal_entries به 'posted' تغییر می‌کند، چک می‌کند.
-- این روش از مشکل "خطوط ناقص در وسط ثبت" جلوگیری می‌کند.
CREATE TRIGGER trg_journal_balance_check
AFTER UPDATE OF status ON journal_entries
FOR EACH ROW
WHEN NEW.status = 'posted' AND OLD.status <> 'posted'
BEGIN
    SELECT CASE
        WHEN (SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE journal_entry_id = NEW.id)
          <> (SELECT COALESCE(SUM(credit), 0) FROM journal_lines WHERE journal_entry_id = NEW.id)
        THEN RAISE(ABORT, 'journal entry is not balanced — debit does not equal credit')
        WHEN (SELECT COUNT(*) FROM journal_lines WHERE journal_entry_id = NEW.id) = 0
        THEN RAISE(ABORT, 'journal entry has no lines')
    END;
END;

-- --- Trigger: محافظت از سند قطعی ---
CREATE TRIGGER trg_journal_lines_no_update_posted
BEFORE UPDATE ON journal_lines
FOR EACH ROW
WHEN EXISTS (
    SELECT 1 FROM journal_entries
    WHERE id = OLD.journal_entry_id AND status = 'posted'
)
BEGIN
    SELECT RAISE(ABORT, 'cannot modify lines of posted journal entry');
END;

CREATE TRIGGER trg_journal_lines_no_delete_posted
BEFORE DELETE ON journal_lines
FOR EACH ROW
WHEN EXISTS (
    SELECT 1 FROM journal_entries
    WHERE id = OLD.journal_entry_id AND status = 'posted'
)
BEGIN
    SELECT RAISE(ABORT, 'cannot delete lines of posted journal entry');
END;

INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (9, 'journal_entries_accounting', strftime('%s', 'now') * 1000, '0009_checksum_placeholder');
