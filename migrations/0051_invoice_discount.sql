-- ============================================================
-- Migration 0051: تخفیف کل فاکتور خرید و فروش
-- ============================================================
-- تخفیف کل فاکتور به‌صورت مستقل نگهداری می‌شود و سهم هر قلم نیز برای
-- برگشت‌پذیری و ممیزی ذخیره می‌گردد. discount_total قدیمی همچنان جمع
-- تخفیف سطری و تخفیف کل فاکتور باقی می‌ماند.
--
-- tax_input مبلغ مالیات صریح ورودی را برای محاسبه مجدد پیش‌نویس نگه می‌دارد؛
-- line_tax همچنان مبلغ نهایی قطعی‌شده مالیات هر قلم است. برای پیش‌نویس‌های
-- قدیمی مقدار موجود line_tax کپی می‌شود تا ویرایش آن‌ها مبلغ مالیات را
-- ناخواسته تغییر ندهد. اسناد قطعی تاریخی تغییر نمی‌کنند.
-- ============================================================

ALTER TABLE sales ADD COLUMN invoice_discount_total INTEGER NOT NULL DEFAULT 0;
ALTER TABLE purchases ADD COLUMN invoice_discount_total INTEGER NOT NULL DEFAULT 0;

ALTER TABLE sale_items ADD COLUMN invoice_discount_allocated INTEGER NOT NULL DEFAULT 0;
ALTER TABLE purchase_items ADD COLUMN invoice_discount_allocated INTEGER NOT NULL DEFAULT 0;

ALTER TABLE sale_items ADD COLUMN tax_input INTEGER NOT NULL DEFAULT 0;
ALTER TABLE purchase_items ADD COLUMN tax_input INTEGER NOT NULL DEFAULT 0;

UPDATE sale_items
   SET tax_input = COALESCE(line_tax, 0)
 WHERE sale_id IN (SELECT id FROM sales WHERE document_status = 'draft');

UPDATE purchase_items
   SET tax_input = COALESCE(line_tax, 0)
 WHERE purchase_id IN (SELECT id FROM purchases WHERE invoice_status = 'draft');

-- مالیات برگشت خرید نیز باید از سند مبدأ ثبت و قابل ممیزی باشد.
ALTER TABLE purchase_return_items ADD COLUMN return_tax INTEGER NOT NULL DEFAULT 0;

-- بازسازی مالیات برگشت‌های تاریخی با ترتیب سند برگشت؛ document_no ترتیب
-- قطعی اسناد را حفظ می‌کند، حتی اگر چند برگشت در یک میلی‌ثانیه ثبت شده باشند.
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
       SELECT (o.line_tax * o.cum_qty / o.quantity)
            - (o.line_tax * (o.cum_qty - o.return_quantity) / o.quantity)
         FROM ordered o
        WHERE o.id = purchase_return_items.id
   );

-- یکسان‌سازی ترتیب backfill مالیات برگشت فروش با ترتیب قطعی اسناد.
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
       SELECT (o.line_tax * o.cum_qty / o.quantity)
            - (o.line_tax * (o.cum_qty - o.return_quantity) / o.quantity)
         FROM ordered o
        WHERE o.id = sales_return_items.id
   );

-- نرخ مالیات خودکار هر سطر به‌عنوان Snapshot نگهداری می‌شود تا تغییر تنظیمات
-- مالیاتی بعدی، پیش‌نویس قبلی را هنگام افزودن/حذف قلم به‌طور ناخواسته تغییر ندهد.
ALTER TABLE sale_items ADD COLUMN tax_rate_bp INTEGER NOT NULL DEFAULT 0;
ALTER TABLE purchase_items ADD COLUMN tax_rate_bp INTEGER NOT NULL DEFAULT 0;
