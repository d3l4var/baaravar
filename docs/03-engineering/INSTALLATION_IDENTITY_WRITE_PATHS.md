# کنترل مسیرهای نوشتن شناسهٔ نصب — چک‌لیست بررسی‌شده

| فیلد | مقدار |
|------|--------|
| شناسه سند | DOC-C-003 |
| نسخه | 1.0 |
| تاریخ | 2026-12-24 |
| وضعیت | همراه PR بستهٔ WA-01 برای بررسی |
| مرجع | KEY-SPEC-BAARAVAR-ID-001 §6 (Keyavar) |

این سند چک‌لیست §6 سند مشخصات است: تمام مسیرهای نوشتن روی جدول `settings` که
می‌توانند به ردیف شناسهٔ نصب (`general` / `installation_id`) برسند، بررسی شدند و
هر کدام یا به سرویس محافظت‌شدهٔ تنظیمات مسیر می‌دهند یا در سطح پایگاه‌داده با
تریگر مسدود می‌شوند.

## چک‌لیست مسیرهای نوشتن

| مسیر | محل | وضعیت در این PR |
|---|---|---|
| سرویس تنظیمات (Set) | `internal/settings/service.go` | رد می‌کند: کلید `general/installation_id` خطای اعتبارسنجی برمی‌گرداند؛ ردیف شناسه از `List` حذف می‌شود |
| سرویس تنظیمات (حذف) | — | متد حذف در سرویس وجود ندارد؛ تریگر DELETE مستقیم را مسدود می‌کند |
| HTTP settings handlers | `internal/api/server.go` (`GET/PUT /api/settings`) | از سرویس محافظت‌شده عبور می‌کند؛ `PUT` با 4xx رد می‌شود؛ `GET` ردیف شناسه را برنمی‌گرداند |
| UI تنظیمات دسکتاپ/وب | `frontend/` | فقط از `PUT /api/settings` استفاده می‌کند؛ مسیر دیگری برای نوشتن `settings` ندارد |
| ابزارهای import/restore | `internal/backup/service.go` | restore فایل پایگاه‌داده را جایگزین می‌کند (شناسه حفظ می‌شود)؛ هیچ SQL ای روی `settings` نمی‌زند |
| CLI مدیریتی | `cmd/baravar/main.go` | `baravar migrate` فقط Migration اجرا می‌کند؛ Bootstrap شناسه در `serve` و `desktop/main.go` پس از Migration و پیش از سرو اجرا می‌شود |
| نوشتن مستقیم SQL | هر جای دیگر | تریگرهای `trg_settings_installation_id_update_guard` و `trg_settings_installation_id_delete_guard` (Migration 0045) بیرون از پنجرهٔ `installation_rekey_control` را ABORT می‌کنند |

## انحراف آگاهانه از قاعدهٔ عام §6 (نیاز به تصمیم مالک)

بند §6 سند مشخصات می‌گوید سرویس محافظت‌شده باید تغییر/حذف **هر** ردیف
`is_system = 1` را رد کند. در محصول فعلی بارآور، چند تنظیم سیستمی به‌طور عمدی
توسط کاربر قابل ویرایش‌اند (`ui/calendar`، `ui/language`، `general/shop_name`،
`backup/*`، `tax/*`) و تست موجود `API-010` (`TestSettingsEndpoints`) ویرایش
`ui/calendar` را با ۲۰۰ تأیید می‌کند؛ اعمال قاعدهٔ عام، UI تنظیمات و آن تست را
می‌شکند.

در این PR محافظت **مبتنی بر کلید** پیاده شده است: سرویس، کلید
`general/installation_id` را رد/حذف از فهرست می‌کند و تریگرها تغییر مستقیم همان
ردیف را می‌بندند. برای رفع کامل اختلاف، سند مشخصات باید یا استثناهای محصول را
فهرست کند یا قاعدهٔ عام را به «کلیدهای غیرقابل‌تغییر» تغییر دهد — تصمیم با
مالک است (در Keyavar ثبت شده).

## آزمون‌های مرتبط

- `internal/identity/identity_test.go` — T1، T2، T7، T8، T9 و رفتار fail-closed
- `internal/settings/guard_test.go` — T5 در سطح سرویس (شامل رگرسیون تنظیمات قابل‌ویرایش)
- `internal/api/installation_identity_test.go` — T5 در سطح HTTP
