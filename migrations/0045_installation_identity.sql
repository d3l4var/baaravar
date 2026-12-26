-- ============================================================
-- Migration 0045: شناسهٔ نصب (installation identity)
-- ============================================================
-- مرجع: KEY-SPEC-BAARAVAR-ID-001 (Keyavar) §4 — مدل داده و محافظت‌ها
-- این Migration تنها طرح‌واره (schema) است و مقدار شناسه را نمی‌سازد؛
-- Bootstrap در زمان اجرا (internal/identity) شناسه را یک‌بار ایجاد می‌کند.
-- شمارهٔ 0045 در زمان PR دوباره بررسی شد: main@1166fce1 آخرین Migration را
-- 0044 دارد؛ شاخهٔ ‏fix/p0-financial-integrity (Draft PR #5) شماره‌های
-- 0045 تا 0060 را دارد و در صورت ادغام زودتر، این Migration باید شماره‌گذاری
-- مجدد شود (0061).
-- ============================================================

-- --- جدول کنترل پنجرهٔ بازکلیدزنی (تک‌ردیفی، فقط داخل یک تراکنش اتمیک) ---
CREATE TABLE IF NOT EXISTS installation_rekey_control (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

-- --- رویدادنگاری محلی هویت (فقط‌افزودنی؛ پس از بازکلیدزنی هم می‌ماند) ---
CREATE TABLE IF NOT EXISTS installation_events (
    id TEXT PRIMARY KEY,
    event TEXT NOT NULL CHECK (event IN ('identity_created', 'identity_rekeyed')),
    old_id TEXT,
    new_id TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

-- --- محافظ تغییرناپذیری شناسهٔ نصب در سطح پایگاه‌داده ---
-- مقدار settings/general/installation_id تنها زمانی قابل تغییر است که ردیف
-- کنترل بازکلیدزنی در همان تراکنش درج شده باشد؛ هر UPDATE/DELETE مستقیم
-- بیرون از آن پنجره با ABORT رد می‌شود.
CREATE TRIGGER IF NOT EXISTS trg_settings_installation_id_update_guard
BEFORE UPDATE ON settings
WHEN OLD.category = 'general' AND OLD.key = 'installation_id'
     AND (SELECT COUNT(*) FROM installation_rekey_control) = 0
BEGIN
    SELECT RAISE(ABORT, 'installation_id is immutable; use the re-key procedure');
END;

CREATE TRIGGER IF NOT EXISTS trg_settings_installation_id_delete_guard
BEFORE DELETE ON settings
WHEN OLD.category = 'general' AND OLD.key = 'installation_id'
     AND (SELECT COUNT(*) FROM installation_rekey_control) = 0
BEGIN
    SELECT RAISE(ABORT, 'installation_id is immutable; use the re-key procedure');
END;
