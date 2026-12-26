-- پورت P0 → شاخهٔ remediation: 0056_currency_display_setting → 0057_p0_currency_display_setting
-- SQL پایین عیناً از شاخهٔ P0 گرفته شده است.

-- ============================================================
-- Migration 0057: تنظیم واحد نمایش مبالغ (ریال / تومان) (پورت P0-0056)
-- ============================================================
-- ذخیره‌سازی همهٔ مبالغ همیشه به ریال (INTEGER) است؛ این تنظیم فقط نحوهٔ
-- نمایش در رابط کاربری را عوض می‌کند: «rial» (پیش‌فرض) یا «toman» (تقسیم
-- بر ۱۰ برای نمایش، با حفظ یک رقم اعشار در صورت باقی‌مانده). هیچ دادهٔ
-- مالی تغییر نمی‌کند.
-- ============================================================

INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES ('set-currency-display', 'ui', 'currency_display', 'rial', 'text',
        'واحد نمایش مبالغ (rial=ریال، toman=تومان)', 1,
        strftime('%s','now')*1000, strftime('%s','now')*1000);
