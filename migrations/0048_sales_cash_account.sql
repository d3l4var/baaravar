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

-- Preserve base-unit quantities for partial returns. The entered quantity is
-- still retained for invoice display and over-return validation.
ALTER TABLE sale_items ADD COLUMN returned_quantity_base INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sales_return_items ADD COLUMN return_quantity_base INTEGER NOT NULL DEFAULT 0;
ALTER TABLE purchase_items ADD COLUMN returned_quantity_base INTEGER NOT NULL DEFAULT 0;
ALTER TABLE purchase_return_items ADD COLUMN return_quantity_base INTEGER NOT NULL DEFAULT 0;

-- Backfill historical returns using the conversion ratio snapshotted on the
-- original invoice line, not the product's potentially changed current unit.
UPDATE sale_items
   SET returned_quantity_base = CASE
       WHEN quantity > 0 THEN CAST(returned_quantity * quantity_base / quantity AS INTEGER)
       ELSE 0 END;

UPDATE sales_return_items
   SET return_quantity_base = COALESCE((
       SELECT CAST(sales_return_items.return_quantity * si.quantity_base / si.quantity AS INTEGER)
         FROM sale_items si
        WHERE si.id = sales_return_items.original_sale_item_id AND si.quantity > 0
   ), 0);

UPDATE purchase_items
   SET returned_quantity_base = CASE
       WHEN quantity > 0 THEN CAST(returned_quantity * quantity_base / quantity AS INTEGER)
       ELSE 0 END;

UPDATE purchase_return_items
   SET return_quantity_base = COALESCE((
       SELECT CAST(purchase_return_items.return_quantity * pi.quantity_base / pi.quantity AS INTEGER)
         FROM purchase_items pi
        WHERE pi.id = purchase_return_items.original_purchase_item_id AND pi.quantity > 0
   ), 0);
