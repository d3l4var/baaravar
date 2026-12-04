-- ============================================================
-- Migration 0028: اصلاح Triggerهای خرید (ستون invoice_status)
-- ============================================================
-- در 0027 برای purchases از ستون document_status استفاده شده بود که در این
-- جدول وجود ندارد (ستون‌های واقعی: invoice_status و receipt_status)؛ نتیجه:
-- هر ثبت خرید با خطای «no such column: OLD.document_status» شکست می‌خورد.
-- این Migration Triggerهای معیوب را حذف و نسخه درست را می‌سازد.
-- ============================================================

DROP TRIGGER IF EXISTS trg_purchases_no_update_posted;
DROP TRIGGER IF EXISTS trg_purchases_no_delete_posted;

CREATE TRIGGER trg_purchases_no_update_posted
BEFORE UPDATE ON purchases
FOR EACH ROW
WHEN OLD.invoice_status = 'posted' AND NEW.invoice_status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted purchase is immutable');
END;

CREATE TRIGGER trg_purchases_no_delete_posted
BEFORE DELETE ON purchases
FOR EACH ROW
WHEN OLD.invoice_status = 'posted'
BEGIN
    SELECT RAISE(ABORT, 'posted purchase cannot be deleted');
END;
