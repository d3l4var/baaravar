-- ============================================================
-- Migration 0060: مقدار پایهٔ اقلام برگشت از فروش
-- ============================================================
-- گزارش‌های فروش/سود به تفکیک کالا و دسته، مقدار فروش را در واحد پایه
-- (sale_items.quantity_base) جمع می‌زدند اما مقدار برگشت را در واحد انتخابی
-- (sales_return_items.return_quantity) کم می‌کردند؛ برای واحدهای بسته‌ای
-- (مثلاً بستهٔ ۹۰۰ گرمی) مقدار خالص گزارش نادرست می‌شد و QuantitySold در
-- گزارش کالا اصلاً برگشت را کم نمی‌کرد. این ستون مقدار پایهٔ هر قلم برگشت
-- را نگه می‌دارد و ردیف‌های قدیمی با همان نسبت قلم فروش backfill می‌شوند.
-- ============================================================

ALTER TABLE sales_return_items
    ADD COLUMN return_quantity_base INTEGER NOT NULL DEFAULT 0;

UPDATE sales_return_items
   SET return_quantity_base = COALESCE((
        SELECT (sales_return_items.return_quantity * si.quantity_base) / si.quantity
          FROM sale_items si
         WHERE si.id = sales_return_items.original_sale_item_id), 0)
 WHERE return_quantity_base = 0;
