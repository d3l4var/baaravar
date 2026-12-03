-- ============================================================
-- Migration 0009: دفتر کل، اسناد حسابداری و مانده افتتاحیه
-- ============================================================
-- journal_entries سربرگ سند و journal_lines اقلام بدهکار/بستانکار.
-- کنترل توازن سند در سطح دیتابیس و Application.
-- وابستگی: 0002 (business_events), 0005 (accounts), 0001 (fiscal_periods)
-- ============================================================

-- --- جدول journal_entries ---
-- سربرگ سند حسابداری
CREATE TABLE journal_entries (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    document_no TEXT NOT NULL,           -- شماره سند (J-1405-000001)
    fiscal_period_id TEXT NOT NULL,
    financial_date TEXT NOT NULL,        -- ISO-8601
    description TEXT,
    total_debit INTEGER NOT NULL DEFAULT 0,  -- مجموع بدهکار
    total_credit INTEGER NOT NULL DEFAULT 0, -- مجموع بستانکار
    status TEXT NOT NULL DEFAULT 'posted'
        CHECK (status IN ('draft', 'posted', 'reversed')),
    reversed_by TEXT,                    -- شناسه سند معکوس
    source_event_type TEXT NOT NULL,     -- نوع رویداد ایجادکننده
    posting_rule_version INTEGER NOT NULL, -- نسخه ماتریس ثبت
    created_at INTEGER NOT NULL,
    posted_at INTEGER NOT NULL,
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    CHECK (total_debit >= 0),
    CHECK (total_credit >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

-- --- جدول journal_lines ---
-- اقلام بدهکار/بستانکار — مرجع رسمی مانده حساب‌ها
-- هر ردیف فقط یکی از debit یا credit مثبت دارد.
CREATE TABLE journal_lines (
    id TEXT PRIMARY KEY,
    journal_entry_id TEXT NOT NULL,
    line_order INTEGER NOT NULL,
    account_id TEXT NOT NULL,
    account_code TEXT NOT NULL,          -- Snapshot کد حساب
    debit INTEGER NOT NULL DEFAULT 0,    -- مبلغ بدهکار
    credit INTEGER NOT NULL DEFAULT 0,   -- مبلغ بستانکار
    description TEXT,
    -- ابعاد تحلیلی (اختیاری)
    dimension_type TEXT,
    dimension_ref_id TEXT,
    -- مرجع سند عملیاتی (قابل ردیابی)
    source_document_id TEXT,
    source_document_type TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (journal_entry_id)
        REFERENCES journal_entries(id),
    FOREIGN KEY (account_id)
        REFERENCES accounts(id),
    CHECK (debit >= 0),
    CHECK (credit >= 0),
    CHECK ((debit > 0 AND credit = 0) OR (debit = 0 AND credit > 0)),
    CHECK (NOT (debit > 0 AND credit > 0)) -- فقط یکی می‌تواند مثبت باشد
) STRICT;

-- --- جدول opening_balances ---
-- مانده‌های افتتاحیه
CREATE TABLE opening_balances (
    id TEXT PRIMARY KEY,
    fiscal_period_id TEXT NOT NULL,
    account_id TEXT NOT NULL,
    account_code TEXT NOT NULL,
    debit INTEGER NOT NULL DEFAULT 0,
    credit INTEGER NOT NULL DEFAULT 0,
    -- برای موجودی کالا: مقدار و بهای هر کالا
    product_id TEXT,
    quantity INTEGER,
    unit_cost INTEGER,
    -- برای اشخاص
    contact_id TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    FOREIGN KEY (account_id)
        REFERENCES accounts(id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id),
    CHECK (debit >= 0),
    CHECK (credit >= 0),
    CHECK (NOT (debit > 0 AND credit > 0)),
    CHECK (quantity IS NULL OR quantity >= 0),
    CHECK (unit_cost IS NULL OR unit_cost >= 0)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_journal_entries_event ON journal_entries(business_event_id);
CREATE INDEX idx_journal_entries_period ON journal_entries(fiscal_period_id);
CREATE INDEX idx_journal_entries_date ON journal_entries(financial_date);
CREATE INDEX idx_journal_entries_status ON journal_entries(status);
CREATE INDEX idx_journal_lines_entry ON journal_lines(journal_entry_id);
CREATE INDEX idx_journal_lines_account ON journal_lines(account_id);
CREATE INDEX idx_journal_lines_dimension ON journal_lines(dimension_type, dimension_ref_id);
CREATE INDEX idx_opening_balances_period ON opening_balances(fiscal_period_id);
CREATE INDEX idx_opening_balances_account ON opening_balances(account_id);

-- --- Trigger: کنترل توازن سند ---
-- خط آخر دفاعی: مجموع بدهکار باید برابر با مجموع بستانکار باشد
-- کنترل اصلی در Application (Go) انجام می‌شود (REV-019)
CREATE TRIGGER trg_journal_entries_balance_check
AFTER INSERT ON journal_lines
FOR EACH ROW
BEGIN
    SELECT CASE
        WHEN (SELECT total_debit FROM journal_entries WHERE id = NEW.journal_entry_id)
          <> (SELECT total_credit FROM journal_entries WHERE id = NEW.journal_entry_id)
         AND (SELECT COUNT(*) FROM journal_lines WHERE journal_entry_id = NEW.journal_entry_id)
              = (SELECT COUNT(*) FROM journal_lines WHERE journal_entry_id = NEW.journal_entry_id)
        THEN RAISE(ABORT, 'journal entry is not balanced')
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

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (9, 'journal_entries_accounting', strftime('%s', 'now') * 1000, '0009_checksum_placeholder');
