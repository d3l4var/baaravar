-- پورت P0 → شاخهٔ remediation: بخش باقی‌ماندهٔ 0051_invoice_discount → 0074_invoice_discount
-- بخش return_tax و backfill آن در Migration 0055 همین شاخه پورت شده است.
-- ============================================================
-- Migration 0074: تخفیف کل فاکتور خرید و فروش
-- ============================================================
-- تخفیف کل فاکتور به‌صورت مستقل نگهداری می‌شود و سهم هر قلم نیز برای
-- برگشت‌پذیری و ممیزی ذخیره می‌گردد. discount_total همچنان جمع تخفیف سطری و
-- تخفیف کل فاکتور باقی می‌ماند.
--
-- tax_input مبلغ مالیات صریح ورودی را برای محاسبه مجدد پیش‌نویس نگه می‌دارد؛
-- line_tax همچنان مبلغ نهایی قطعی‌شده مالیات هر قلم است. برای پیش‌نویس‌های
-- قدیمی مقدار موجود line_tax کپی می‌شود تا ویرایش آن‌ها مبلغ مالیات را
-- ناخواسته تغییر ندهد. اسناد قطعی تاریخی تغییر نمی‌کنند.
--
-- نرخ مالیات خودکار هر سطر به‌عنوان Snapshot نگهداری می‌شود تا تغییر تنظیمات
-- مالیاتی بعدی، پیش‌نویس قبلی را هنگام افزودن/حذف قلم به‌طور ناخواسته تغییر ندهد.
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

ALTER TABLE sale_items ADD COLUMN tax_rate_bp INTEGER NOT NULL DEFAULT 0;
ALTER TABLE purchase_items ADD COLUMN tax_rate_bp INTEGER NOT NULL DEFAULT 0;
