# Runbook — یکپارچگی شریک: Snapshot کاتالوگ/قیمت پایه (مسیر A)

| فیلد | مقدار |
|------|--------|
| شناسه سند | DOC-D-003 |
| نسخه | 0.1 |
| تاریخ | 2026-12-24 |
| وضعیت | آماده برای dry-run؛ همراه PR بستهٔ WA-02 |
| مرجع | KEY-INT-001 / قرارداد Catalog & Price Snapshot v0.2 (Keyavar)، KEY-RUN-001 §3–§5، KEY-EXEC-001 WA-02 |

این سند رویه‌های عملیاتی سمت **تولیدکننده (بارآور)** را برای سطح شریک
`/partner/v1` تعریف می‌کند: راه‌اندازی، صدور/چرخش/ابطال اعتبارنامه، عملیات
snapshot، پایش و ابطال/بازگشت. هیچ رازی در این سند یا در لاگ‌ها نیست؛ توکن فقط
در لحظهٔ صدور روی خروجی CLI یک‌بار نمایش داده می‌شود.

## ۱. پیش‌نیازها

1. Migration 0045 (شناسهٔ نصب) و 0046 (جداول شریک) اجرا شده باشند:
   `baravar migrate up`
2. Bootstrap شناسهٔ نصب سالم باشد (در `baravar serve` یا `desktop` پس از
   Migration خودکار اجرا می‌شود؛ در صورت خطا، سطح شریک fail-closed است: 503).
3. اعتبارنامهٔ شریک برای یک `integration` (مثلاً `khabavar`) با scopeهای
   `catalog:read,price:read` صادر شده باشد.
4. TLS در مرز استقرار (قرارداد §7)؛ در اثبات اول می‌توان روی شبکهٔ محلی/استیجینگ
   محدود با TLS ترمینیتور اجرا کرد.

## ۲. صدور اعتبارنامهٔ شریک

```bash
baravar partner-credential issue --integration khabavar --scopes catalog:read,price:read
```

خروجی: شناسهٔ اعتبارنامه (`pc-...`)، یکپارچگی، scopeها و توکن (`pcred_...`) که
**فقط همین یک‌بار** نمایش داده می‌شود. توکن را از کانال امن (نه چت، نه مخزن)
به مصرف‌کننده بدهید. در پایگاه‌داده فقط `sha256` توکن ذخیره می‌شود.

بررسی: `SELECT id, installation_id, integration_id, scopes, revoked_at FROM partner_credentials;`

## ۳. چرخش اعتبارنامه (بدون قطعی طولانی)

```bash
baravar partner-credential rotate --id <credential-id>
```

توکن قبلی بلافاصله نامعتبر می‌شود و توکن جدید یک‌بار چاپ می‌شود؛ پیکربندی
مصرف‌کننده را به‌روزرسانی کنید. snapshotها و cursorهای صادرشده با scopeهای
همان اعتبارنامه معتبر می‌مانند مگر scope اعتبارنامه تغییر کند (cursor به scopes
گره خورده است).

## ۴. ابطال فوری

```bash
baravar partner-credential revoke --id <credential-id>
```

اعتبارنامه در همان لحظه از احراز هویت خارج می‌شود (401). هستهٔ محلی بارآور و
کالا/قیمت/حسابداری دست‌نخورده می‌مانند. برای بازگشت کامل یکپارچگی، علاوه بر
ابطال، مصرف‌کننده را هم غیرفعال کنید (KEY-RUN-001 §8).

## ۵. عملیات snapshot (سمت تولیدکننده)

1. مصرف‌کننده `POST /partner/v1/catalog/snapshots` با
   `Authorization: Bearer pcred_...`، هدر `Idempotency-Key` و بدنهٔ
   `{"include_inactive":true,"page_size":200}` می‌زند.
2. پاسخ `201` با صفحهٔ اول، هدر `Location` و `Idempotency-Replayed: false`؛
   تکرار همان کلید/بدنه `200` با `Idempotency-Replayed: true` و همان snapshot.
3. صفحات بعدی: `GET /partner/v1/catalog/snapshots/{snapshot_id}/pages?cursor=...`
   با همان cursor دریافتی (بدون تغییر). صفحهٔ پایانی `next_cursor: null` دارد.
4. انقضا: عمر snapshot حداقل ۲۴ ساعت است؛ پس از آن `410 snapshot_expired` —
   مصرف‌کننده باید snapshot جدید بسازد، نه cursor را دست‌کاری کند.
5. سقف‌ها: `page_size` در بازهٔ ۱–۵۰۰ (پیش‌فرض ۲۰۰)؛ سقف ۱۰۰٬۰۰۰ قلم در هر
   snapshot (`422 snapshot_limit_exceeded` پیش از ساخت هر فراداده).
6. محدودیت نرخ: پیش‌فرض ۱۲۰ درخواست در دقیقه برای هر اعتبارنامه
   (`429 rate_limited` با `Retry-After`).

snapshot از یک خواندن تراکنشی سازگار ماده‌ای‌سازی می‌شود و پس از آن تغییرناپذیر
است (تریگرهای پایگاه‌داده هم UPDATE/DELETE را مسدود می‌کنند)؛ تغییرات بعدی
کالا/قیمت فقط در snapshotهای جدید دیده می‌شوند.

## ۶. پایش و عیب‌یابی

| نشانه | بررسی | اقدام |
|---|---|---|
| `401 unauthenticated` | اعتبارنامه ابطال/چرخش یافته یا هدر Authorization غایب | توکن درست را از کانال امن بدهید؛ در صورت افشا، revoke + rotate |
| `403 insufficient_scope` | scopeهای اعتبارنامه | اعتبارنامهٔ جدید با `catalog:read,price:read` صادر کنید |
| `410 snapshot_expired` | `expires_at` در `partner_snapshots` | snapshot جدید بسازید |
| `422 snapshot_limit_exceeded` | `COUNT(*)` اقلام (کالا×واحد) | محدودسازی export در نسخهٔ بعدی قرارداد/اقدام اپراتور |
| `503 temporarily_unavailable` | سلامت شناسه: `SELECT value FROM settings WHERE category='general' AND key='installation_id'` | شناسه نامتعارف/مفقود است؛ رویهٔ تعمیر (بازکلیدزنی، PR-2) — بدون بازتولید خاموش |
| `429 rate_limited` | `Retry-After` | انتظار با jitter؛ بررسی حلقهٔ مصرف‌کننده |

رویدادهای ممیزی: `SELECT timestamp, event, outcome, snapshot_id, actor_id, integration_id, installation_id, trace_id, item_count FROM partner_audit_events ORDER BY timestamp DESC LIMIT 50;`
(رویدادهای `catalog_snapshot_created`، `catalog_snapshot_page_served`،
`catalog_snapshot_expired`، `catalog_snapshot_rejected`؛ هرگز راز یا cursor در آن
نیست). `X-Trace-Id` پاسخ را می‌توان در `trace_id` ردیف‌های ممیزی ردیابی کرد.

## ۷. بازگشت/غیرفعال‌سازی

1. `partner-credential revoke` (یا توقف `serve`)؛ سطح شریک بلافاصله بسته می‌شود.
2. `DELETE FROM partner_credentials ...` مجاز نیست؛ ردیف ابطال‌شده بماند (سابقه).
3. برای پاک‌سازی snapshotهای آزمون: جدول‌های `partner_snapshot*` با تریگر محافظت
   می‌شوند؛ پاک‌سازی فقط با حذف کنترل‌شدهٔ تریگرها در محیط آزمون یا بازیابی
   پشتیبان انجام می‌شود (در استیجینگ، نه تولید).
4. هستهٔ موجودی/فروش/حسابداری هیچ وابستگی‌ای به سطح شریک ندارد؛ غیرفعال‌سازی آن
   روی عملیات محلی اثری ندارد.

## ۸. تاریخچهٔ تغییر

- 2026-12-24 — نسخهٔ 0.1 همراه PR بستهٔ WA-02 (پیاده‌سازی سطح شریک در بارآور)؛
  رویه‌ها هنوز dry-run نشده‌اند و در چک‌لیست KEY-RUN-001 §9 ثبت می‌شوند.
