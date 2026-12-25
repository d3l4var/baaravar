-- ============================================================
-- Migration 0071: ستون‌های برگشت در کسری‌های مکان‌محور
-- ============================================================
-- جدول valuation_shortfalls (Migration 0070) برای انتقال منطق کسری موجودی
-- (شامل ردیابی برگشت‌های کالای کسری، Migration 0058/0059) نیاز به همان
-- ستون‌های returned_quantity / waste_returned_quantity / settled_returned_quantity
-- دارد.
-- ============================================================

ALTER TABLE valuation_shortfalls ADD COLUMN returned_quantity INTEGER NOT NULL DEFAULT 0;
ALTER TABLE valuation_shortfalls ADD COLUMN waste_returned_quantity INTEGER NOT NULL DEFAULT 0;
ALTER TABLE valuation_shortfalls ADD COLUMN settled_returned_quantity INTEGER NOT NULL DEFAULT 0;
