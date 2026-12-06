-- ============================================================
-- Migration 0042: جزئیات حساب صندوق/بانک
-- ============================================================
-- شماره حساب، نام بانک، شعبه، شبا، شماره کارت و توضیحات؛ همه اختیاری.
-- ============================================================

ALTER TABLE cash_accounts ADD COLUMN account_no TEXT;
ALTER TABLE cash_accounts ADD COLUMN bank_name TEXT;
ALTER TABLE cash_accounts ADD COLUMN branch TEXT;
ALTER TABLE cash_accounts ADD COLUMN iban TEXT;
ALTER TABLE cash_accounts ADD COLUMN card_no TEXT;
ALTER TABLE cash_accounts ADD COLUMN notes TEXT;
