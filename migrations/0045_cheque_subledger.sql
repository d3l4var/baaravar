-- ============================================================
-- Migration 0045: زیردفتر چک (تخصیص به مطالبات/بدهی‌ها)
-- ============================================================
-- ثبت چک دریافتی/پرداختی در دفتر کل حساب ۱۲۰۱ (مشتریان) یا ۲۱۰۱
-- (تأمین‌کنندگان) را کاهش می‌دهد، ولی جدول‌های زیردفتر receivables/payables
-- فقط اسناد فروش/خرید/موجودی اولیه را می‌پذیرفتند؛ در نتیجه مانده طرف حساب
-- با دفتر کل ناهم‌خوان می‌شد. این Migration نوع سند «cheque» را مجاز می‌کند و
-- مقدار تخصیص‌یافته به زیردفتر را روی خود چک ذخیره می‌کند تا در برگشت چک
-- دقیقاً همان مقدار به مطالبات برگردد.
-- ============================================================

CREATE TABLE receivables_new (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL
        CHECK (source_document_type IN ('sale', 'opening_balance', 'cheque')),
    business_event_id TEXT NOT NULL,
    original_amount INTEGER NOT NULL,
    allocated_amount INTEGER NOT NULL DEFAULT 0,
    balance INTEGER NOT NULL,
    due_date TEXT,
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'partial', 'settled', 'written_off')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    CHECK (original_amount > 0),
    CHECK (allocated_amount >= 0),
    CHECK (allocated_amount <= original_amount),
    CHECK (balance = original_amount - allocated_amount)
) STRICT;

INSERT INTO receivables_new
 (id, contact_id, source_document_id, source_document_type, business_event_id,
  original_amount, allocated_amount, balance, due_date, status, created_at)
SELECT id, contact_id, source_document_id, source_document_type, business_event_id,
       original_amount, allocated_amount, balance, due_date, status, created_at
  FROM receivables;

DROP TABLE receivables;
ALTER TABLE receivables_new RENAME TO receivables;

CREATE TABLE payables_new (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL
        CHECK (source_document_type IN ('purchase', 'opening_balance', 'cheque')),
    business_event_id TEXT NOT NULL,
    original_amount INTEGER NOT NULL,
    allocated_amount INTEGER NOT NULL DEFAULT 0,
    balance INTEGER NOT NULL,
    due_date TEXT,
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'partial', 'settled', 'written_off')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    CHECK (original_amount > 0),
    CHECK (allocated_amount >= 0),
    CHECK (allocated_amount <= original_amount),
    CHECK (balance = original_amount - allocated_amount)
) STRICT;

INSERT INTO payables_new
 (id, contact_id, source_document_id, source_document_type, business_event_id,
  original_amount, allocated_amount, balance, due_date, status, created_at)
SELECT id, contact_id, source_document_id, source_document_type, business_event_id,
       original_amount, allocated_amount, balance, due_date, status, created_at
  FROM payables;

DROP TABLE payables;
ALTER TABLE payables_new RENAME TO payables;

CREATE INDEX idx_receivables_contact ON receivables(contact_id, status);
CREATE INDEX idx_receivables_source ON receivables(source_document_id);
CREATE INDEX idx_receivables_due ON receivables(due_date) WHERE status IN ('open', 'partial');
CREATE INDEX idx_payables_contact ON payables(contact_id, status);
CREATE INDEX idx_payables_source ON payables(source_document_id);
CREATE INDEX idx_payables_due ON payables(due_date) WHERE status IN ('open', 'partial');

-- مقدار تخصیص‌یافته به زیردفتر در زمان ایجاد چک (برای بازگردانی در برگشت چک)
ALTER TABLE cheques ADD COLUMN allocated_amount INTEGER NOT NULL DEFAULT 0;
