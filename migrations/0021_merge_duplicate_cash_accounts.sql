-- ============================================================
-- Migration 0021: یکپارچه‌سازی حساب‌های نقدی تکراری
-- ============================================================
-- Migration 0010 صندوق‌های پیش‌فرض را با شناسه‌های ca-cash-main و
-- ca-pos-main ساخت و Migration 0016 بعداً cash-main و pos-main را با همان
-- کد حساب (۱۱۰۱ و ۱۱۰۳) اضافه کرد. نتیجه: دو ردیف برای یک صندوق واقعی،
-- مانده‌های تقسیم‌شده و گزارش صندوق نادرست.
-- این Migration تراکنش‌ها و مانده‌ها را روی شناسه‌های متعارف (cash-main،
-- pos-main) جمع می‌کند، ردیف‌های تکراری را حذف می‌کند و یکتایی کد حساب را
-- تضمین می‌کند.
-- ============================================================

-- --- صندوق نقدی: ca-cash-main → cash-main ---
UPDATE cash_transactions SET cash_account_id = 'cash-main' WHERE cash_account_id = 'ca-cash-main';
UPDATE cash_ledger_entries SET cash_account_id = 'cash-main' WHERE cash_account_id = 'ca-cash-main';
UPDATE bank_accounts SET cash_account_id = 'cash-main' WHERE cash_account_id = 'ca-cash-main';

UPDATE cash_accounts
   SET current_balance = current_balance
       + COALESCE((SELECT d.current_balance FROM cash_accounts d WHERE d.id = 'ca-cash-main'), 0),
       updated_at = strftime('%s','now') * 1000
 WHERE id = 'cash-main';

DELETE FROM cash_accounts WHERE id = 'ca-cash-main';

-- --- کارت‌خوان: ca-pos-main → pos-main ---
UPDATE cash_transactions SET cash_account_id = 'pos-main' WHERE cash_account_id = 'ca-pos-main';
UPDATE cash_ledger_entries SET cash_account_id = 'pos-main' WHERE cash_account_id = 'ca-pos-main';
UPDATE bank_accounts SET cash_account_id = 'pos-main' WHERE cash_account_id = 'ca-pos-main';

UPDATE cash_accounts
   SET current_balance = current_balance
       + COALESCE((SELECT d.current_balance FROM cash_accounts d WHERE d.id = 'ca-pos-main'), 0),
       updated_at = strftime('%s','now') * 1000
 WHERE id = 'pos-main';

DELETE FROM cash_accounts WHERE id = 'ca-pos-main';

-- هر کد حساب دفتر کل باید فقط به یک صندوق/حساب بانکی اشاره کند.
CREATE UNIQUE INDEX ux_cash_accounts_code ON cash_accounts(account_code);
