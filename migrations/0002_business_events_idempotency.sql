-- ============================================================
-- Migration 0002: رویدادهای تجاری، Idempotency و لاگ تلاش‌ها
-- ============================================================
-- FIX BUG-001: BOOLEAN → INTEGER
-- FIX BUG-005: حذف UNIQUE(source_document_id, source_document_type) —
--   یک سند می‌تواند چند رویداد داشته باشد (مثلاً sale.posted + sale.reversed)
--   کنترل یکتایی از طریق idempotency_key انجام می‌شود
-- ============================================================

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
    occurred_at INTEGER NOT NULL,
    financial_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'posted'
        CHECK (status IN ('posted', 'reversed')),
    reversed_by_event_id TEXT,
    metadata TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    UNIQUE (idempotency_key)
    -- BUG-005 FIX: UNIQUE (source_document_id, source_document_type) حذف شد
    -- یک سند می‌تواند هم posted و هم reversed رویداد داشته باشد
) STRICT;

CREATE TABLE operation_idempotency (
    id TEXT PRIMARY KEY,
    idempotency_key TEXT NOT NULL UNIQUE,
    content_hash TEXT NOT NULL,
    event_id TEXT,
    result TEXT,
    processed_at INTEGER NOT NULL,
    FOREIGN KEY (event_id)
        REFERENCES business_events(id)
) STRICT;

CREATE TABLE operation_attempt_logs (
    id TEXT PRIMARY KEY,
    idempotency_key TEXT NOT NULL,
    operation_type TEXT NOT NULL,
    attempt_at INTEGER NOT NULL,
    success INTEGER NOT NULL,
    error_code TEXT,
    error_message TEXT,
    content_hash TEXT NOT NULL,
    duration_ms INTEGER
) STRICT;

CREATE INDEX idx_business_events_type ON business_events(event_type);
CREATE INDEX idx_business_events_source ON business_events(source_document_id, source_document_type);
CREATE INDEX idx_business_events_period ON business_events(fiscal_period_id);
CREATE INDEX idx_business_events_date ON business_events(financial_date);
CREATE INDEX idx_business_events_status ON business_events(status);
CREATE INDEX idx_operation_attempts_key ON operation_attempt_logs(idempotency_key);
CREATE INDEX idx_operation_attempts_time ON operation_attempt_logs(attempt_at);

INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (2, 'business_events_idempotency', strftime('%s', 'now') * 1000, '0002_checksum_placeholder');
