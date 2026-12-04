-- ============================================================
-- Migration 0029: تکمیل Trigger توازن در زمان درج
-- ============================================================
-- Trigger ساخته‌شده در 0027 فقط جمع خطوط را با هم مقایسه می‌کرد؛ سندی که
-- بدون هیچ خطی با status='posted' درج شود (جمع ۰ = جمع ۰) از کنترل عبور
-- می‌کرد. این Migration کنترل «حداقل یک خط» و «هم‌خوانی جمع سربرگ با خطوط»
-- را هم اضافه می‌کند.
-- ============================================================

DROP TRIGGER IF EXISTS trg_journal_balance_check_insert;

CREATE TRIGGER trg_journal_balance_check_insert
AFTER INSERT ON journal_entries
FOR EACH ROW
WHEN NEW.status = 'posted'
BEGIN
    SELECT CASE
        WHEN (SELECT COUNT(*) FROM journal_lines WHERE journal_entry_id = NEW.id) = 0
        THEN RAISE(ABORT, 'posted journal entry has no lines')
        WHEN (SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE journal_entry_id = NEW.id)
          <> (SELECT COALESCE(SUM(credit), 0) FROM journal_lines WHERE journal_entry_id = NEW.id)
        THEN RAISE(ABORT, 'journal entry is not balanced — debit does not equal credit')
        WHEN (SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE journal_entry_id = NEW.id)
          <> NEW.total_debit
        THEN RAISE(ABORT, 'journal entry header total does not match its lines')
    END;
END;
