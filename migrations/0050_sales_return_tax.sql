-- ============================================================
-- Migration 0050: مالیات برگشت فروش در اقلام برگشت
-- ============================================================
-- گزارش‌های سود کالا/دسته/ماهانه قبلاً line_total را درآمد می‌گرفتند که شامل
-- مالیات فروش است؛ مالیات خروجی درآمد فروشگاه نیست. برای کسر درست مالیات از
-- درآمد برگشت‌ها، مالیات هر قلم برگشت با همان قاعدهٔ تخصیص تجمعی عملیات برگشت
-- ذخیره می‌شود. ردیف‌های تاریخی با همان فرمول بازمحاسبه می‌شوند.
-- ============================================================

ALTER TABLE sales_return_items ADD COLUMN return_tax INTEGER NOT NULL DEFAULT 0;

WITH ordered AS (
    SELECT sri.id AS id,
           sri.return_quantity AS return_quantity,
           COALESCE(si.line_tax, 0) AS line_tax,
           si.quantity AS quantity,
           SUM(sri.return_quantity) OVER (
               PARTITION BY sri.original_sale_item_id
               ORDER BY sri.created_at, sri.id
               ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW
           ) AS cum_qty
      FROM sales_return_items sri
      JOIN sale_items si ON si.id = sri.original_sale_item_id
)
UPDATE sales_return_items
   SET return_tax = (
       SELECT (o.line_tax * o.cum_qty / o.quantity)
            - (o.line_tax * (o.cum_qty - o.return_quantity) / o.quantity)
         FROM ordered o
        WHERE o.id = sales_return_items.id
   );
