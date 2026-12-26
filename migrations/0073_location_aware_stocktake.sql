-- migrate:no-transaction
-- ============================================================
-- Migration 0073: انبارگردانی مکان‌محور (ADR-005، قلم ۶)
-- ============================================================
-- stocktake_items از حالت کالا-محور به (کالا، مکان) تبدیل می‌شود تا شمارش فیزیکی
-- هر مکان دارایی (انبار اصلی و قرنطینه) جداگانه ثبت و مغایرت هر مکان به همان مکان
-- ثبت شود. چون UNIQUE(stocktake_id, product_id) با ALTER قابل تغییر نیست، جدول
-- بازسازی می‌شود؛ ردیف‌های تاریخی (که همگی به loc-main ثبت می‌شدند) با مقدار
-- پیش‌فرض loc-main کپی می‌شوند. loc-waste مکان دارایی نیست و در شمارش نمی‌آید.
-- ============================================================

PRAGMA foreign_keys = OFF;

CREATE TABLE stocktake_items_new (
    id TEXT PRIMARY KEY,
    stocktake_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL DEFAULT 'loc-main',
    expected_qty INTEGER NOT NULL,
    counted_qty INTEGER NOT NULL,
    unit_cost INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    counted_at INTEGER,
    snapshot_movement_seq INTEGER,
    counted_movement_seq INTEGER,
    FOREIGN KEY (stocktake_id) REFERENCES stocktakes(id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id),
    UNIQUE (stocktake_id, product_id, stock_location_id)
) STRICT;

INSERT INTO stocktake_items_new
 (id, stocktake_id, product_id, stock_location_id, expected_qty, counted_qty,
  unit_cost, created_at, counted_at, snapshot_movement_seq, counted_movement_seq)
SELECT id, stocktake_id, product_id, 'loc-main', expected_qty, counted_qty,
       unit_cost, created_at, counted_at, snapshot_movement_seq, counted_movement_seq
  FROM stocktake_items;

DROP TABLE stocktake_items;
ALTER TABLE stocktake_items_new RENAME TO stocktake_items;

CREATE INDEX idx_stocktake_items_take ON stocktake_items(stocktake_id);
CREATE INDEX idx_stocktake_items_location ON stocktake_items(stocktake_id, stock_location_id);

PRAGMA foreign_keys = ON;
