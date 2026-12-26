-- ============================================================
-- Migration 0069: کلید idempotency در سطح ایجاد فاکتور خرید
-- ============================================================
-- یافتهٔ ۰۴ (تکرار ارسال/retry): فروش از Migration 0048 کلید
-- create_idempotency_key و هش درخواست را ذخیره می‌کند و retry همان کلید،
-- سند قبلی را برمی‌گرداند؛ خرید چنین ستونی نداشت و retry با همان
-- IdempotencyKey در زمان ثبت رویداد به conflict می‌خورد. این ستون‌ها همان
-- قرارداد replay اتمیک را برای خرید فراهم می‌کنند.
-- ============================================================

ALTER TABLE purchases ADD COLUMN create_idempotency_key TEXT;
ALTER TABLE purchases ADD COLUMN create_request_hash TEXT;

CREATE UNIQUE INDEX ux_purchases_create_idempotency_key
    ON purchases(create_idempotency_key)
    WHERE create_idempotency_key IS NOT NULL;
