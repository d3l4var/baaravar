-- ============================================================
-- Migration 0058: رفع کسری با برگشت فروش و چرخهٔ عمر ارزش‌گذاری معلق
-- ============================================================
-- ۱) negative_stock_shortfalls.returned_quantity: مقداری از کسری که با برگشت
--    کالای همان قلم فروش رفع شده است (متمایز از settled_quantity که با خرید
--    تسویه می‌شود). بدون این ستون، برگشت فروش کسری را می‌بست یا در خرید بعدی
--    دوباره تسویه می‌شد.
-- ۲) pending_valuations: پیوند صریح به کسری (shortfall_id)، مقدار حل‌شده
--    (resolved_quantity) و وضعیت cancelled برای کسری‌هایی که با برگشت کالا
--    رفع می‌شوند. ردیف‌های قدیمی با تطبیق امن کالا و سند فروش backfill می‌شوند.
-- ============================================================

ALTER TABLE negative_stock_shortfalls
    ADD COLUMN returned_quantity INTEGER NOT NULL DEFAULT 0;

CREATE TABLE pending_valuations_new (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    shortfall_id TEXT,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL,
    quantity INTEGER NOT NULL,
    resolved_quantity INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'valued', 'blocked', 'cancelled')),
    created_at INTEGER NOT NULL,
    resolved_at INTEGER,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (shortfall_id) REFERENCES negative_stock_shortfalls(id)
) STRICT;

INSERT INTO pending_valuations_new
 (id, product_id, shortfall_id, source_document_id, source_document_type, quantity,
  resolved_quantity, status, created_at, resolved_at)
SELECT id, product_id, NULL, source_document_id, source_document_type, quantity,
       CASE WHEN status = 'valued' THEN quantity ELSE 0 END, status, created_at, resolved_at
  FROM pending_valuations;

DROP TABLE pending_valuations;

ALTER TABLE pending_valuations_new RENAME TO pending_valuations;

CREATE INDEX idx_pending_valuations_product ON pending_valuations(product_id, status);
CREATE INDEX idx_pending_valuations_shortfall ON pending_valuations(shortfall_id);

-- Backfill امن رکوردهای معلق قدیمی: تطبیق کالا + سند فروش از طریق قلم فروش.
-- هر رکورد معلق به قدیمی‌ترین کسری باز همان کالا در همان سند فروش متصل
-- می‌شود؛ رکوردهای بدون تطبیق (shortfall_id NULL) دست‌نخورده می‌مانند تا
-- هیچ داده‌ای به اشتباه به کسری دیگری نسبت داده نشود.
UPDATE pending_valuations
   SET shortfall_id = (
       SELECT s.id
         FROM negative_stock_shortfalls s
         JOIN sale_items si ON si.id = s.sale_item_id
        WHERE s.product_id = pending_valuations.product_id
          AND si.sale_id = pending_valuations.source_document_id
          AND s.status IN ('pending', 'partial')
        ORDER BY s.created_at, s.id
        LIMIT 1)
 WHERE shortfall_id IS NULL
   AND status = 'pending'
   AND source_document_type = 'sale';
