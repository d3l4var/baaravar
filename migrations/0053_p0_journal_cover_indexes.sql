-- پورت P0 → شاخهٔ remediation: 0048_journal_cover_indexes → 0053_p0_journal_cover_indexes
-- SQL پایین عیناً از شاخهٔ P0 گرفته شده است.
-- ============================================================
-- Migration 0048 (پورت‌شده از شاخهٔ P0 به جایگاه 0053 شاخهٔ جاری): ایندکس‌های پوشا برای خطوط دفتر کل
-- ============================================================
-- گزارش‌های تراز آزمایشی/ترازنامه/سود و زیان فقط debit و credit خطوط را
-- جمع می‌زنند. ایندکس پوشا (کد حساب، تاریخ مالی، بدهکار، بستانکار) اجازه
-- می‌دهد جمع‌گیری بدون مراجعه به جدول اصلی انجام شود و زمان گزارش‌ها را
-- حدود نصف می‌کند. ایندکس‌های غیرپوشای قبلی که زیرمجموعه همین‌ها هستند
-- حذف می‌شوند تا حجم پایگاه‌داده بی‌دلیل بزرگ نشود.
-- ============================================================

DROP INDEX IF EXISTS idx_journal_lines_account_code;
DROP INDEX IF EXISTS idx_journal_lines_code_entry;
DROP INDEX IF EXISTS idx_journal_lines_date_code;
DROP INDEX IF EXISTS idx_journal_lines_code_date;

CREATE INDEX idx_journal_lines_code_date_cover ON journal_lines(account_code, financial_date, debit, credit);
CREATE INDEX idx_journal_lines_date_code_cover ON journal_lines(financial_date, account_code, debit, credit);
