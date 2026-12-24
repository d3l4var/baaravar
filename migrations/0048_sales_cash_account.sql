-- Preserve the selected cash/bank channel on a sales draft so posting can
-- update the correct cash subledger and GL control account atomically.
ALTER TABLE sales ADD COLUMN cash_account_id TEXT REFERENCES cash_accounts(id);
