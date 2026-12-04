-- ============================================================
-- Migration 0033: انتقال موجودی‌های اولیه قدیمی از ۵۴۰۱ به ۳۰۰۱
-- ============================================================
-- BUG-059 (رفع‌شده در کد) موجودی اولیه را از «تعدیل/درآمد» به «سرمایه»
-- منتقل کرد، اما اسناد ثبت‌شده پیش از آن همچنان ۵۴۰۱ را بستانکار کرده‌اند.
-- چون سند قطعی تغییرناپذیر است (ADR-008)، اصلاح با «سند تجدید طبقه‌بندی»
-- انجام می‌شود: بدهکار ۵۴۰۱ / بستانکار ۳۰۰۱ به اندازه جمع همان اسناد در
-- هر دوره مالی.
-- ============================================================

-- --- نوع رویداد و قاعده ثبت ---
INSERT INTO accounting_event_types (id, event_type_code, description, posting_rule_version, is_active, created_at)
VALUES ('aet-25', 'inventory.opening_reclassified',
        'تجدید طبقه‌بندی موجودی اولیه (تعدیل → سرمایه)', 1, 1, strftime('%s','now')*1000);

INSERT INTO posting_rules (id, event_type_code, version, effective_from, effective_until, is_active, created_at)
VALUES ('pr-opening-reclass-v1', 'inventory.opening_reclassified', 1, '2000-01-01', NULL, 1, strftime('%s','now')*1000);

INSERT INTO posting_rule_lines (id, posting_rule_id, line_order, account_code, entry_type, amount_source, amount_factor, dimension_type, created_at)
VALUES
('prl-orc-1', 'pr-opening-reclass-v1', 1, '5401', 'debit',  'event_amount', 100, NULL, strftime('%s','now')*1000),
('prl-orc-2', 'pr-opening-reclass-v1', 2, '3001', 'credit', 'event_amount', 100, NULL, strftime('%s','now')*1000);

-- --- جمع مبلغ قابل انتقال به تفکیک دوره ---
CREATE TEMP TABLE _opening_reclass AS
SELECT je.fiscal_period_id                AS period_id,
       MIN(je.financial_date)             AS fin_date,
       SUM(jl.credit) - SUM(jl.debit)     AS amount
  FROM journal_lines jl
  JOIN journal_entries je ON je.id = jl.journal_entry_id
  JOIN business_events be ON be.id = je.business_event_id
  JOIN stock_documents sd ON sd.business_event_id = be.id
 WHERE jl.account_code = '5401'
   AND sd.document_type = 'opening_balance'
   AND je.status = 'posted'
 GROUP BY je.fiscal_period_id
HAVING SUM(jl.credit) - SUM(jl.debit) > 0;

-- --- رویداد کسب‌وکار ---
INSERT INTO business_events
 (id, event_type, source_document_id, source_document_type, occurred_at,
  financial_date, fiscal_period_id, idempotency_key, content_hash, status, created_at)
SELECT 'ev-orc-' || period_id, 'inventory.opening_reclassified', 'orc-' || period_id,
       'stock_document', strftime('%s','now')*1000, fin_date, period_id,
       'opening.reclassified:' || period_id,
       'reclass-' || period_id, 'posted', strftime('%s','now')*1000
  FROM _opening_reclass;

-- --- سند دفتر کل (ابتدا draft تا خطوط اضافه شوند) ---
INSERT INTO journal_entries
 (id, business_event_id, document_no, fiscal_period_id, financial_date, description,
  total_debit, total_credit, status, source_event_type, posting_rule_version, created_at)
SELECT 'je-orc-' || period_id, 'ev-orc-' || period_id, 'J-ORC-' || period_id,
       period_id, fin_date, 'تجدید طبقه‌بندی موجودی اولیه به سرمایه',
       amount, amount, 'draft', 'inventory.opening_reclassified', 1,
       strftime('%s','now')*1000
  FROM _opening_reclass;

INSERT INTO journal_lines
 (id, journal_entry_id, line_order, account_id, account_code, debit, credit, description, created_at)
SELECT 'jl-orc-d-' || period_id, 'je-orc-' || period_id, 1, 'acc-5401', '5401',
       amount, 0, 'تجدید طبقه‌بندی موجودی اولیه', strftime('%s','now')*1000
  FROM _opening_reclass;

INSERT INTO journal_lines
 (id, journal_entry_id, line_order, account_id, account_code, debit, credit, description, created_at)
SELECT 'jl-orc-c-' || period_id, 'je-orc-' || period_id, 2, 'acc-3001', '3001',
       0, amount, 'تجدید طبقه‌بندی موجودی اولیه', strftime('%s','now')*1000
  FROM _opening_reclass;

-- --- قطعی‌سازی (Trigger توازن همین‌جا اجرا می‌شود) ---
UPDATE journal_entries
   SET status = 'posted', posted_at = strftime('%s','now')*1000
 WHERE id LIKE 'je-orc-%' AND status = 'draft';

DROP TABLE _opening_reclass;
