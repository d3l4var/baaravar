-- Persist the cash/bank channel selected for sales and purchases. Existing
-- posted documents remain NULL because their historical channel is unknown.
ALTER TABLE sales ADD COLUMN cash_account_id TEXT REFERENCES cash_accounts(id);
ALTER TABLE purchases ADD COLUMN cash_account_id TEXT REFERENCES cash_accounts(id);
