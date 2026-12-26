-- پورت P0 → شاخهٔ remediation: 0046_perf_indexes → 0051_p0_perf_indexes
-- SQL پایین عیناً از شاخهٔ P0 گرفته شده است.
-- ============================================================
-- Migration 0046 (پورت‌شده از شاخهٔ P0 به جایگاه 0051 شاخهٔ جاری): ایندکس‌های عملکردی گزارش‌ها و دفتر کل
-- ============================================================
-- بنچمارک ۱۰٬۰۰۰ کالا / ۵۰٬۰۰۰ سند نشان داد گزارش‌های سود و زیان، ترازنامه و
-- تراز آزمایشی چند ثانیه طول می‌کشند، چون خطوط دفتر کل بر اساس account_code
-- فیلتر می‌شوند ولی ایندکسی روی account_code نبود (فقط account_id).
-- ============================================================

CREATE INDEX idx_journal_lines_account_code ON journal_lines(account_code);
CREATE INDEX idx_journal_lines_code_entry ON journal_lines(account_code, journal_entry_id);
CREATE INDEX idx_journal_entries_date_status ON journal_entries(financial_date, status);
CREATE INDEX idx_sales_date_status ON sales(financial_date, document_status);
CREATE INDEX idx_sale_items_product_sale ON sale_items(product_id, sale_id);
CREATE INDEX idx_cash_transactions_account_date ON cash_transactions(cash_account_id, transaction_date);
CREATE INDEX idx_stock_movements_product_location ON stock_movements(product_id, stock_location_id);
