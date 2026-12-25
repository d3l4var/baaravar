-- ============================================================
-- Migration 0055: بازسازی دقیق مالیات برگشت‌های تاریخی (پورت P0-0052)
-- ============================================================
-- پورت P0-0051 (بخش لازم) + P0-0052: ستون purchase_return_items.return_tax
-- اضافه می‌شود (sales_return_items.return_tax از Migration 0049 وجود دارد) و سپس
-- مالیات برگشت هر دو نوع سند با تابع بدون سرریز baravar_mul_div_floor بازمحاسبه
-- می‌شود؛ بدین ترتیب داده‌های تاریخی با محاسبهٔ REAL/سرریز بازنویسی نمی‌شوند.
-- این migration باید از Migrator برنامه اجرا شود (تابع در آداپتور SQLite ثبت شده
-- است)؛ اجرای مستقیم با sqlite3 عمداً با no such function متوقف می‌شود.
-- ============================================================

ALTER TABLE purchase_return_items ADD COLUMN return_tax INTEGER NOT NULL DEFAULT 0;

WITH ordered AS (
    SELECT pri.id AS id,
           pri.return_quantity AS return_quantity,
           COALESCE(pi.line_tax, 0) AS line_tax,
           pi.quantity AS quantity,
           SUM(pri.return_quantity) OVER (
               PARTITION BY pri.original_purchase_item_id
               ORDER BY pr.created_at, pr.document_no, pri.id
               ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW
           ) AS cum_qty
      FROM purchase_return_items pri
      JOIN purchase_items pi ON pi.id = pri.original_purchase_item_id
      JOIN purchase_returns pr ON pr.id = pri.purchase_return_id
)
UPDATE purchase_return_items
   SET return_tax = (
       SELECT baravar_mul_div_floor(o.line_tax, o.cum_qty, o.quantity)
            - baravar_mul_div_floor(o.line_tax, o.cum_qty - o.return_quantity, o.quantity)
         FROM ordered o
        WHERE o.id = purchase_return_items.id
   );

WITH ordered AS (
    SELECT sri.id AS id,
           sri.return_quantity AS return_quantity,
           COALESCE(si.line_tax, 0) AS line_tax,
           si.quantity AS quantity,
           SUM(sri.return_quantity) OVER (
               PARTITION BY sri.original_sale_item_id
               ORDER BY sr.created_at, sr.document_no, sri.id
               ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW
           ) AS cum_qty
      FROM sales_return_items sri
      JOIN sale_items si ON si.id = sri.original_sale_item_id
      JOIN sales_returns sr ON sr.id = sri.sales_return_id
)
UPDATE sales_return_items
   SET return_tax = (
       SELECT baravar_mul_div_floor(o.line_tax, o.cum_qty, o.quantity)
            - baravar_mul_div_floor(o.line_tax, o.cum_qty - o.return_quantity, o.quantity)
         FROM ordered o
        WHERE o.id = sales_return_items.id
   );
