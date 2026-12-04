-- ============================================================
-- Migration 0026: مشخصات فروشگاه برای سربرگ فاکتور چاپی
-- ============================================================

INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
VALUES
('set-shop-name',    'general', 'shop_name',    'فروشگاه من', 'text', 'نام فروشگاه روی فاکتور', 1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('set-shop-phone',   'general', 'shop_phone',   '',           'text', 'تلفن فروشگاه',           1, strftime('%s','now')*1000, strftime('%s','now')*1000),
('set-shop-address', 'general', 'shop_address', '',           'text', 'آدرس فروشگاه',           1, strftime('%s','now')*1000, strftime('%s','now')*1000);
