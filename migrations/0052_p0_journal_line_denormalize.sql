-- پورت P0 → شاخهٔ remediation: 0047_journal_line_denormalize → 0052_p0_journal_line_denormalize
-- SQL پایین عیناً از شاخهٔ P0 گرفته شده است.
-- ============================================================
-- Migration 0047 (پورت‌شده از شاخهٔ P0 به جایگاه 0052 شاخهٔ جاری): تاریخ مالی و نوع رویداد روی خطوط دفتر کل
-- ============================================================
-- بنچمارک ۵۰٬۰۰۰ سند نشان داد گزارش‌های سود و زیان/ترازنامه/تراز آزمایشی
-- چند ثانیه طول می‌کشند چون برای هر خط دفتر کل باید به journal_entries
-- JOIN می‌شد (صدهزار lookup تصادفی در SQLite). چون خطوط دفتر کل فقط برای
-- اسناد قطعی ایجاد می‌شوند و سند قطعی تغییرناپذیر است، تاریخ مالی و نوع
-- رویداد روی خود خط ذخیره می‌شود تا گزارش‌ها بدون JOIN اجرا شوند.
--
-- برای پرکردن ستون‌های جدید روی خطوط قدیمی، Trigger تغییرناپذیری موقتاً
-- برداشته و بلافاصله بازسازی می‌شود.
-- ============================================================

DROP TRIGGER IF EXISTS trg_journal_lines_no_update_posted;

ALTER TABLE journal_lines ADD COLUMN financial_date TEXT NOT NULL DEFAULT '';
ALTER TABLE journal_lines ADD COLUMN source_event_type TEXT NOT NULL DEFAULT '';

UPDATE journal_lines
   SET financial_date = COALESCE((SELECT je.financial_date FROM journal_entries je WHERE je.id = journal_lines.journal_entry_id), ''),
       source_event_type = COALESCE((SELECT je.source_event_type FROM journal_entries je WHERE je.id = journal_lines.journal_entry_id), '');

CREATE INDEX IF NOT EXISTS idx_journal_lines_date_code ON journal_lines(financial_date, account_code);
CREATE INDEX IF NOT EXISTS idx_journal_lines_code_date ON journal_lines(account_code, financial_date);

CREATE TRIGGER trg_journal_lines_no_update_posted
BEFORE UPDATE ON journal_lines
FOR EACH ROW
WHEN EXISTS (
    SELECT 1 FROM journal_entries
    WHERE id = OLD.journal_entry_id AND status = 'posted'
)
BEGIN
    SELECT RAISE(ABORT, 'cannot modify lines of posted journal entry');
END;
