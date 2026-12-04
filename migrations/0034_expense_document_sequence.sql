-- ============================================================
-- Migration 0034: پشتیبانی از شماره‌گذاری اتمیک هزینه‌ها
-- ============================================================
-- شماره سند هزینه با MAX+1 محاسبه می‌شد که در ثبت هم‌زمان، شماره تکراری
-- تولید می‌کرد. برای استفاده از audit.NextDocumentNo، نوع «expense» باید
-- در CHECK جدول document_sequences مجاز باشد.
-- ============================================================

CREATE TABLE document_sequences_new (
    id TEXT PRIMARY KEY,
    document_type TEXT NOT NULL
        CHECK (document_type IN ('sale', 'purchase', 'receipt', 'payment', 'journal', 'stock_doc', 'return', 'expense')),
    fiscal_period_id TEXT NOT NULL,
    prefix TEXT NOT NULL,
    next_number INTEGER NOT NULL DEFAULT 1,
    padding INTEGER NOT NULL DEFAULT 6,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id),
    UNIQUE (document_type, fiscal_period_id)
) STRICT;

INSERT INTO document_sequences_new
 (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
SELECT id, document_type, fiscal_period_id, prefix, next_number, padding, created_at
  FROM document_sequences;

DROP TABLE document_sequences;

ALTER TABLE document_sequences_new RENAME TO document_sequences;

-- --- همگام‌سازی شمارنده با شماره‌های موجود ---
-- بدون این کار، شماره‌گذاری از ۱ شروع می‌شد و با هزینه‌های قبلی تکراری می‌شد.
INSERT INTO document_sequences
 (id, document_type, fiscal_period_id, prefix, next_number, padding, created_at)
SELECT 'ds-expense-' || fp.id, 'expense', fp.id,
       'EX-' || substr(fp.start_date, 1, 4),
       COALESCE((
           SELECT MAX(CAST(substr(e.document_no, length('EX-' || substr(fp.start_date, 1, 4)) + 2) AS INTEGER))
             FROM expenses e WHERE e.fiscal_period_id = fp.id
       ), 0) + 1,
       6, strftime('%s','now')*1000
  FROM fiscal_periods fp
 WHERE EXISTS (SELECT 1 FROM expenses e WHERE e.fiscal_period_id = fp.id);
