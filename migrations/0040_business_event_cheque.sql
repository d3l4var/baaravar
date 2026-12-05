-- migrate:no-transaction
-- ============================================================
-- Migration 0040: افزودن «cheque» به انواع سند مبدأ رویداد
-- ============================================================
-- business_events.source_document_type یک CHECK ثابت دارد و SQLite امکان
-- تغییر CHECK را با ALTER نمی‌دهد؛ بنابراین جدول بازسازی می‌شود. چون
-- بازسازی به خاموش‌کردن موقت کلید خارجی نیاز دارد، این Migration خارج از
-- تراکنش اجرا می‌شود.
-- ============================================================

PRAGMA foreign_keys = OFF;

CREATE TABLE business_events_new (
    id TEXT PRIMARY KEY,
    event_type TEXT NOT NULL
        REFERENCES accounting_event_types(event_type_code),
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL
        CHECK (source_document_type IN (
            'sale', 'purchase', 'stock_document',
            'cash_transaction', 'cost_revaluation',
            'fiscal_period', 'expense', 'cheque'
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
) STRICT;

INSERT INTO business_events_new
 (id, event_type, source_document_id, source_document_type, occurred_at,
  financial_date, fiscal_period_id, idempotency_key, content_hash, status,
  reversed_by_event_id, metadata, created_at)
SELECT id, event_type, source_document_id, source_document_type, occurred_at,
       financial_date, fiscal_period_id, idempotency_key, content_hash, status,
       reversed_by_event_id, metadata, created_at
  FROM business_events;

DROP TABLE business_events;
ALTER TABLE business_events_new RENAME TO business_events;

CREATE INDEX idx_business_events_type ON business_events(event_type);
CREATE INDEX idx_business_events_source ON business_events(source_document_id, source_document_type);
CREATE INDEX idx_business_events_period ON business_events(fiscal_period_id);
CREATE INDEX idx_business_events_date ON business_events(financial_date);
CREATE INDEX idx_business_events_status ON business_events(status);

PRAGMA foreign_keys = ON;
