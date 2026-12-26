-- پورت P0 → شاخهٔ remediation: 0057_manual_journal → 0060_p0_manual_journal
-- SQL پایین عیناً از شاخهٔ P0 گرفته شده است.
-- migrate:no-transaction
-- ============================================================
-- Migration 0060: سند اصلاحی دستی (journal.adjustment) — پورت P0-0057
-- ============================================================
-- افزودن نوع رویداد «journal.adjustment» به انواع رویداد حسابداری و افزودن
-- «journal_entry» به انواع سند مبدأ رویداد کسب‌وکار. چون CHECK ستون
-- source_document_type با ALTER قابل تغییر نیست، جدول business_events
-- بازسازی می‌شود؛ بازسازی نیاز به خاموش‌کردن موقت کلید خارجی دارد و خارج از
-- تراکنش اجرا می‌شود.
-- ============================================================

INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES ('aet-manual-journal', 'journal.adjustment', 'سند اصلاحی دستی', 1, 1, strftime('%s','now')*1000);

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
            'fiscal_period', 'expense', 'cheque', 'journal_entry'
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
