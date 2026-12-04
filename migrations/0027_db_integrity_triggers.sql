-- ============================================================
-- Migration 0027: تکمیل محافظت‌های سطح دیتابیس
-- ============================================================
-- یافته‌های ممیزی C4/C5/C6/H10:
--   C4: کنترل توازن فقط روی UPDATE وضعیت بود؛ درج مستقیم سند با
--       status='posted' از کنترل عبور می‌کرد.
--   C5: امکان افزودن خط به سند posted وجود داشت.
--   C6: هدر سند حسابداری (status/تاریخ/جمع‌ها) قابل تغییر بود.
--   H10: اسناد فروش/خرید/صندوق پس از قطعی‌شدن قابل تغییر بودند.
-- ============================================================

-- --- C4: کنترل توازن در زمان درج سند قطعی ---
CREATE TRIGGER trg_journal_balance_check_insert
AFTER INSERT ON journal_entries
FOR EACH ROW
WHEN NEW.status = 'posted'
BEGIN
    SELECT CASE
        WHEN (SELECT COALESCE(SUM(debit), 0) FROM journal_lines WHERE journal_entry_id = NEW.id)
          <> (SELECT COALESCE(SUM(credit), 0) FROM journal_lines WHERE journal_entry_id = NEW.id)
        THEN RAISE(ABORT, 'journal entry is not balanced — debit does not equal credit')
    END;
END;

-- --- C5: جلوگیری از افزودن خط به سند قطعی ---
CREATE TRIGGER trg_journal_lines_no_insert_posted
BEFORE INSERT ON journal_lines
FOR EACH ROW
WHEN EXISTS (
    SELECT 1 FROM journal_entries
    WHERE id = NEW.journal_entry_id AND status = 'posted'
)
BEGIN
    SELECT RAISE(ABORT, 'cannot add lines to posted journal entry');
END;

-- --- C6: تغییرناپذیری هدر سند قطعی ---
CREATE TRIGGER trg_journal_entries_no_update_posted
BEFORE UPDATE ON journal_entries
FOR EACH ROW
WHEN OLD.status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted journal entry is immutable');
END;

CREATE TRIGGER trg_journal_entries_no_delete_posted
BEFORE DELETE ON journal_entries
FOR EACH ROW
WHEN OLD.status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted journal entry cannot be deleted');
END;

-- --- H10: تغییرناپذیری اسناد عملیاتی قطعی ---
CREATE TRIGGER trg_sales_no_update_posted
BEFORE UPDATE ON sales
FOR EACH ROW
WHEN OLD.document_status = 'posted' AND NEW.document_status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted sale is immutable');
END;

CREATE TRIGGER trg_sales_no_delete_posted
BEFORE DELETE ON sales
FOR EACH ROW
WHEN OLD.document_status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted sale cannot be deleted');
END;

CREATE TRIGGER trg_purchases_no_update_posted
BEFORE UPDATE ON purchases
FOR EACH ROW
WHEN OLD.document_status = 'posted' AND NEW.document_status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted purchase is immutable');
END;

CREATE TRIGGER trg_purchases_no_delete_posted
BEFORE DELETE ON purchases
FOR EACH ROW
WHEN OLD.document_status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted purchase cannot be deleted');
END;

CREATE TRIGGER trg_cash_transactions_no_update
BEFORE UPDATE ON cash_transactions
FOR EACH ROW
WHEN OLD.status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted cash transaction is immutable');
END;

CREATE TRIGGER trg_cash_transactions_no_delete
BEFORE DELETE ON cash_transactions
FOR EACH ROW
WHEN OLD.status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted cash transaction cannot be deleted');
END;
