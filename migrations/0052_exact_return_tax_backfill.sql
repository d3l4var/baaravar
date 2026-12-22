-- ============================================================
-- Migration 0052: بازسازی دقیق مالیات برگشت‌های تاریخی
-- ============================================================
-- Migrationهای 0050 و 0051 حاصل‌ضرب INTEGER را پیش از تقسیم انجام می‌دادند.
-- SQLite در صورت سرریز حاصل‌ضرب میانی ممکن است آن را به REAL تبدیل کند.
-- تابع baravar_mul_div_floor در آداپتور SQLite با math/big ثبت شده است و
-- floor(a*b/c) را بدون ممیز شناور و بدون سرریز میانی محاسبه می‌کند.
--
-- این Migration باید از طریق Migrator برنامه اجرا شود؛ اجرای مستقیم SQL
-- با sqlite3 یا ابزار فاقد تابع ثبت‌شده، عمداً با خطای no such function
-- متوقف می‌شود تا هیچ داده‌ای با محاسبه تقریبی بازنویسی نشود.
-- ============================================================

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
