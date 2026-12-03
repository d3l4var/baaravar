-- ============================================================
-- Migration 0002: رویدادهای تجاری، Idempotency و لاگ تلاش‌ها
-- ============================================================
-- این Migration هسته رویدادهای کسب‌وکار را ایجاد می‌کند.
-- هر عملیات تجاری یک هویت مرکزی دارد (ADR-007).
-- وابستگی: 0001 (settings, fiscal_periods)
-- ============================================================

-- --- جدول business_events ---
-- هسته رویدادهای کسب‌وکار
-- هر عملیات تجاری (فروش، خرید، برگشت، اصلاح انبار) یک رکورد ایجاد می‌کند.
CREATE TABLE business_events (
    id TEXT PRIMARY KEY,
    event_type TEXT NOT NULL
        CHECK (event_type IN (
            'sale.posted',
            'sale.reversed',
            'purchase.posted',
            'purchase.received',
            'purchase.returned',
            'stock.adjusted',
            'cash.received',
            'cash.paid',
            'inventory.revalued',
            'cost.method_changed',
            'fiscal_period.closed'
        )),
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL
        CHECK (source_document_type IN (
            'sale', 'purchase', 'stock_document',
            'cash_transaction', 'cost_revaluation',
            'fiscal_period'
        )),
    occurred_at INTEGER NOT NULL,        -- UTC milliseconds
    financial_date TEXT NOT NULL,        -- ISO-8601
    fiscal_period_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    content_hash TEXT NOT NULL,          -- SHA256 of request content (REV-010)
    status TEXT NOT NULL DEFAULT 'posted'
        CHECK (status IN ('posted', 'reversed')),
    reversed_by_event_id TEXT,
    metadata TEXT,                       -- JSON برای اطلاعات اضافی
    created_at INTEGER NOT NULL,
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    UNIQUE (idempotency_key),            -- جلوگیری از اثر تکراری
    UNIQUE (source_document_id, source_document_type) -- هر سند فقط یک رویداد
) STRICT;

-- --- جدول operation_idempotency ---
-- رکورد یکتایی عملیات برای جلوگیری از اثر تکراری
CREATE TABLE operation_idempotency (
    id TEXT PRIMARY KEY,
    idempotency_key TEXT NOT NULL UNIQUE,
    content_hash TEXT NOT NULL,
    event_id TEXT,                       -- شناسه رویداد ایجادشده (در صورت موفقیت)
    result TEXT,                         -- نتیجه سریالی‌شده (JSON)
    processed_at INTEGER NOT NULL,
    FOREIGN KEY (event_id)
        REFERENCES business_events(id)
) STRICT;

-- --- جدول operation_attempt_logs ---
-- لاگ تلاش‌های ناموفق (نه رویداد ناقص)
-- قاعده حیاتی: وضعیت processing نباید در دیتابیس ذخیره شود.
-- اگر عملیات شکست بخورد، تراکنش Rollback می‌شود (REV-010).
CREATE TABLE operation_attempt_logs (
    id TEXT PRIMARY KEY,
    idempotency_key TEXT NOT NULL,
    operation_type TEXT NOT NULL,
    attempt_at INTEGER NOT NULL,
    success BOOLEAN NOT NULL,
    error_code TEXT,
    error_message TEXT,
    content_hash TEXT NOT NULL,
    duration_ms INTEGER
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_business_events_type ON business_events(event_type);
CREATE INDEX idx_business_events_source ON business_events(source_document_id, source_document_type);
CREATE INDEX idx_business_events_period ON business_events(fiscal_period_id);
CREATE INDEX idx_business_events_date ON business_events(financial_date);
CREATE INDEX idx_business_events_status ON business_events(status);
CREATE INDEX idx_operation_attempts_key ON operation_attempt_logs(idempotency_key);
CREATE INDEX idx_operation_attempts_time ON operation_attempt_logs(attempt_at);

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (2, 'business_events_idempotency', strftime('%s', 'now') * 1000, '0002_checksum_placeholder');
