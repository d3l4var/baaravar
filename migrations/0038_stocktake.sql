-- ============================================================
-- Migration 0038: انبارگردانی (شمارش فیزیکی)
-- ============================================================
-- سند شمارش به‌صورت پیش‌نویس ساخته می‌شود، کاربر مقادیر شمارش‌شده را وارد
-- می‌کند و سپس با «قطعی‌سازی» برای هر مغایرت یک سند تعدیل انبار (in/out)
-- در همان تراکنش صادر می‌شود. پیش‌نویس هیچ اثر انبار/حسابداری ندارد.
-- ============================================================

CREATE TABLE stocktakes (
    id TEXT PRIMARY KEY,
    document_no TEXT NOT NULL,
    financial_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'posted')),
    notes TEXT,
    created_at INTEGER NOT NULL,
    posted_at INTEGER,
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id)
) STRICT;

CREATE TABLE stocktake_items (
    id TEXT PRIMARY KEY,
    stocktake_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    expected_qty INTEGER NOT NULL,
    counted_qty INTEGER NOT NULL,
    unit_cost INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (stocktake_id) REFERENCES stocktakes(id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    UNIQUE (stocktake_id, product_id)
) STRICT;

CREATE INDEX idx_stocktake_items_take ON stocktake_items(stocktake_id);
CREATE INDEX idx_stocktakes_date ON stocktakes(financial_date);
