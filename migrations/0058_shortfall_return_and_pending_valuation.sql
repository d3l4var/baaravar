-- 0058: Return-aware negative-stock shortfalls and explicit pending-valuation linkage.
--
-- returned_quantity: shortfall units returned to an asset location; these units
-- no longer need a future purchase to settle the negative stock.
-- waste_returned_quantity: units returned as waste; they remain an asset-stock
-- shortfall and must still be settled by a later receipt.
ALTER TABLE negative_stock_shortfalls
    ADD COLUMN returned_quantity INTEGER NOT NULL DEFAULT 0;

ALTER TABLE negative_stock_shortfalls
    ADD COLUMN waste_returned_quantity INTEGER NOT NULL DEFAULT 0;

-- Rebuild to add a nullable FK to the exact shortfall and track partial resolution.
CREATE TABLE pending_valuations_new (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL REFERENCES products(id),
    shortfall_id TEXT REFERENCES negative_stock_shortfalls(id),
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    resolved_quantity INTEGER NOT NULL DEFAULT 0
        CHECK (resolved_quantity >= 0 AND resolved_quantity <= quantity),
    status TEXT NOT NULL
        CHECK (status IN ('pending', 'valued', 'blocked', 'cancelled')),
    created_at TEXT NOT NULL,
    resolved_at TEXT
);

INSERT INTO pending_valuations_new (
    id, product_id, shortfall_id, source_document_id, source_document_type,
    quantity, resolved_quantity, status, created_at, resolved_at
)
SELECT
    id, product_id, NULL, source_document_id, source_document_type,
    quantity,
    CASE WHEN status = 'valued' THEN quantity ELSE 0 END,
    status, created_at, resolved_at
FROM pending_valuations;

DROP TABLE pending_valuations;
ALTER TABLE pending_valuations_new RENAME TO pending_valuations;

CREATE INDEX idx_pending_valuations_product
    ON pending_valuations(product_id, status);
CREATE UNIQUE INDEX idx_pending_valuations_shortfall_unique
    ON pending_valuations(shortfall_id)
    WHERE shortfall_id IS NOT NULL;
CREATE INDEX idx_negative_stock_shortfalls_sale_item
    ON negative_stock_shortfalls(sale_item_id, status);

-- Backfill only when both sides are unambiguous: exactly one pending valuation
-- and exactly one candidate shortfall for this product and sale document.
UPDATE pending_valuations
   SET shortfall_id = (
       SELECT MIN(s.id)
         FROM negative_stock_shortfalls s
         JOIN sale_items si ON si.id = s.sale_item_id
        WHERE si.sale_id = pending_valuations.source_document_id
          AND s.product_id = pending_valuations.product_id
          AND s.status IN ('pending', 'partial')
       HAVING COUNT(*) = 1
          AND (
              SELECT COUNT(*)
                FROM pending_valuations pv
               WHERE pv.product_id = pending_valuations.product_id
                 AND pv.source_document_id = pending_valuations.source_document_id
                 AND pv.source_document_type = pending_valuations.source_document_type
                 AND pv.status = 'pending'
          ) = 1
   )
 WHERE status = 'pending'
   AND source_document_type = 'sale';

-- Never silently attach an ambiguous legacy valuation to the wrong sale item.
UPDATE pending_valuations
   SET status = 'blocked'
 WHERE status = 'pending'
   AND source_document_type = 'sale'
   AND shortfall_id IS NULL;
