-- Persist the selected cash/bank channel on sales and purchases. Existing
-- posted documents remain NULL because their historical channel is unknown.
ALTER TABLE sales ADD COLUMN cash_account_id TEXT REFERENCES cash_accounts(id);
ALTER TABLE purchases ADD COLUMN cash_account_id TEXT REFERENCES cash_accounts(id);

-- Client-generated draft idempotency key: a lost create response must not
-- create a second invoice when the cashier retries F9.
ALTER TABLE sales ADD COLUMN create_idempotency_key TEXT;
ALTER TABLE sales ADD COLUMN create_request_hash TEXT;
CREATE UNIQUE INDEX ux_sales_create_idempotency_key
    ON sales(create_idempotency_key)
    WHERE create_idempotency_key IS NOT NULL;
