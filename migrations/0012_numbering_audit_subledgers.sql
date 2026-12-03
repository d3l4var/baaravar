-- ============================================================
-- Migration 0012: شماره‌گذاری، Audit، دفترهای فرعی (Projection) و گزارش‌ها
-- ============================================================
-- جداول نهایی: شماره‌گذاری اسناد، Audit Log، دفترهای فرعی Projection.
-- وابستگی: تمام Migrationهای قبلی
-- ============================================================

-- --- جدول document_sequences ---
-- شماره‌گذاری یکتا در دوره
CREATE TABLE document_sequences (
    id TEXT PRIMARY KEY,
    document_type TEXT NOT NULL
        CHECK (document_type IN ('sale', 'purchase', 'receipt', 'payment', 'journal', 'stock_doc', 'return')),
    fiscal_period_id TEXT NOT NULL,
    prefix TEXT NOT NULL,                -- پیشوند (S, P, R, PAY, J, ...)
    next_number INTEGER NOT NULL DEFAULT 1,
    padding INTEGER NOT NULL DEFAULT 6,  -- تعداد ارقام دنباله
    created_at INTEGER NOT NULL,
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    UNIQUE (document_type, fiscal_period_id)
) STRICT;

-- --- جدول document_revisions ---
-- تاریخچه اصلاحات اسناد
CREATE TABLE document_revisions (
    id TEXT PRIMARY KEY,
    document_id TEXT NOT NULL,
    document_type TEXT NOT NULL,
    revision_sequence INTEGER NOT NULL,
    revision_type TEXT NOT NULL
        CHECK (revision_type IN ('reverse', 'revise', 'reopen')),
    reason TEXT NOT NULL,
    performed_by TEXT,                   -- کاربر
    revision_data TEXT,                  -- JSON تغییرات
    created_at INTEGER NOT NULL,
    UNIQUE (document_id, revision_sequence)
) STRICT;

-- --- جدول audit_logs ---
-- ردپای تغییرات
CREATE TABLE audit_logs (
    id TEXT PRIMARY KEY,
    timestamp INTEGER NOT NULL,
    user_id TEXT,
    user_name TEXT,
    action TEXT NOT NULL
        CHECK (action IN ('create', 'update', 'delete', 'post', 'reverse', 'revise', 'reopen', 'setting_change', 'migrate')),
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    before_value TEXT,                   -- JSON
    after_value TEXT,                    -- JSON
    reason TEXT,
    created_at INTEGER NOT NULL
) STRICT;

-- --- جدول contact_ledger_entries ---
-- دفتر فرعی اشخاص (Projection از journal_lines + allocations)
-- قاعده حیاتی: این جدول مرجع مستقل نیست. دفتر کل مرجع قطعی است.
CREATE TABLE contact_ledger_entries (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    journal_line_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL,
    entry_date TEXT NOT NULL,
    debit INTEGER NOT NULL DEFAULT 0,
    credit INTEGER NOT NULL DEFAULT 0,
    running_balance INTEGER NOT NULL,    -- مانده پس از این گردش
    description TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id),
    FOREIGN KEY (journal_line_id)
        REFERENCES journal_lines(id),
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id)
) STRICT;

-- --- جدول inventory_ledger_entries ---
-- دفتر فرعی موجودی (Projection از stock_movements + cost_allocations)
CREATE TABLE inventory_ledger_entries (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    stock_movement_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    entry_date TEXT NOT NULL,
    quantity_delta INTEGER NOT NULL,
    quantity_balance INTEGER NOT NULL,   -- مانده مقداری پس از این گردش
    unit_cost INTEGER,
    value_delta INTEGER NOT NULL DEFAULT 0,
    value_balance INTEGER NOT NULL DEFAULT 0, -- مانده ریالی
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (stock_movement_id)
        REFERENCES stock_movements(id),
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id)
) STRICT;

-- --- جدول cash_ledger_entries ---
-- دفتر فرعی صندوق و بانک (Projection)
CREATE TABLE cash_ledger_entries (
    id TEXT PRIMARY KEY,
    cash_account_id TEXT NOT NULL,
    cash_transaction_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    entry_date TEXT NOT NULL,
    amount_delta INTEGER NOT NULL,       -- مثبت = دریافت، منفی = پرداخت
    running_balance INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (cash_account_id)
        REFERENCES cash_accounts(id),
    FOREIGN KEY (cash_transaction_id)
        REFERENCES cash_transactions(id),
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id)
) STRICT;

-- --- جدول low_stock_alerts ---
-- هشدارهای کاهش موجودی
CREATE TABLE low_stock_alerts (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    current_stock INTEGER NOT NULL,
    min_stock INTEGER NOT NULL,
    suggested_supplier_id TEXT,          -- تأمین‌کننده پیشنهادی
    suggested_marketer_phone TEXT,       -- شماره بازاریاب
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'dismissed', 'resolved')),
    created_at INTEGER NOT NULL,
    resolved_at INTEGER,
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (suggested_supplier_id)
        REFERENCES contacts(id)
) STRICT;

-- --- جدول backups ---
-- رکورد پشتیبان‌گیری
CREATE TABLE backups (
    id TEXT PRIMARY KEY,
    file_path TEXT NOT NULL,
    file_size INTEGER NOT NULL,
    backup_type TEXT NOT NULL
        CHECK (backup_type IN ('auto', 'manual', 'pre_migration', 'pre_close')),
    schema_version INTEGER NOT NULL,
    checksum TEXT,
    created_at INTEGER NOT NULL
) STRICT;

-- --- جدول extension_registry ---
-- ثبت افزونه‌ها
CREATE TABLE extension_registry (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    extension_type TEXT NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT 0,
    config TEXT,                         -- JSON
    installed_at INTEGER NOT NULL,
    UNIQUE (name, version)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_document_seq_type_period ON document_sequences(document_type, fiscal_period_id);
CREATE INDEX idx_document_revisions_doc ON document_revisions(document_id);
CREATE INDEX idx_audit_logs_entity ON audit_logs(entity_type, entity_id);
CREATE INDEX idx_audit_logs_time ON audit_logs(timestamp);
CREATE INDEX idx_audit_logs_user ON audit_logs(user_id);
CREATE INDEX idx_contact_ledger_contact ON contact_ledger_entries(contact_id, entry_date);
CREATE INDEX idx_inventory_ledger_product ON inventory_ledger_entries(product_id, entry_date);
CREATE INDEX idx_cash_ledger_account ON cash_ledger_entries(cash_account_id, entry_date);
CREATE INDEX idx_low_stock_alerts_active ON low_stock_alerts(status, product_id) WHERE status = 'active';
CREATE INDEX idx_backups_created ON backups(created_at);

-- --- داده‌های اولیه: توالی اسناد ---
-- برای دوره فعلی (اگر وجود دارد)
INSERT INTO document_sequences (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
SELECT 'seq-sale-' || id, 'sale', id, 'S', 1, 6, strftime('%s','now')*1000
FROM fiscal_periods WHERE is_current = 1;

INSERT INTO document_sequences (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
SELECT 'seq-purchase-' || id, 'purchase', id, 'P', 1, 6, strftime('%s','now')*1000
FROM fiscal_periods WHERE is_current = 1;

INSERT INTO document_sequences (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
SELECT 'seq-receipt-' || id, 'receipt', id, 'R', 1, 6, strftime('%s','now')*1000
FROM fiscal_periods WHERE is_current = 1;

INSERT INTO document_sequences (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
SELECT 'seq-payment-' || id, 'payment', id, 'PAY', 1, 6, strftime('%s','now')*1000
FROM fiscal_periods WHERE is_current = 1;

INSERT INTO document_sequences (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
SELECT 'seq-journal-' || id, 'journal', id, 'J', 1, 6, strftime('%s','now')*1000
FROM fiscal_periods WHERE is_current = 1;

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (12, 'numbering_audit_subledgers_reports', strftime('%s', 'now') * 1000, '0012_checksum_placeholder');
