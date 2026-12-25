-- 0059: Track returns of shortfall units that were already settled by purchases.
ALTER TABLE negative_stock_shortfalls
    ADD COLUMN settled_returned_quantity INTEGER NOT NULL DEFAULT 0;
