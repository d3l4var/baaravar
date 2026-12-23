# برنامه آزمون اتصال مرجع بارآور به خواب‌آور

| فیلد | مقدار |
|---|---|
| شناسه | DOC-B-008 |
| نسخه | 1.0 |
| تاریخ | 2026-12-23 |
| وضعیت | برنامه پذیرش؛ API و runtime اتصال هنوز اثبات نشده |
| مرتبط | DOC-B-007، ADR-008، Keyavar KEY-INT-001 |

## 1. هدف

Khabavar نخستین فروشگاه مرجع برای اثبات اتصال اختیاری Baaravar به فروشگاه آنلاین و سپس Marketplace ایرانی است. این برنامه هیچ وابستگی جدیدی به فروشگاه یا سرویس ابری در Core بارآور ایجاد نمی‌کند.

## 2. مرجع داده

- Baaravar مالک کالا/variant پایه، قیمت پایه، موجودی فیزیکی، رزرو معتبر و اسناد مالی است.
- Khabavar مالک محتوای فروشگاه، انتشار، صفحه محصول، سفارش آنلاین و کمپین است.
- Khabavar نباید مستقیماً به SQLite بارآور وصل شود.
- اتصال فقط از طریق Connector رسمی، API نسخه‌دار، credential scoped و event/snapshot انجام می‌شود.
- قیمت کمپین باید در Khabavar نگهداری شود اما قیمت پایه و نسخه منبع آن قابل ردیابی بماند.

## 3. مسیر مرحله‌ای

### B2C-0 — قرارداد و identity
- organization binding، installation_id، connection_id و actor.
- scopes تفکیک‌شده برای catalog.read، price.read، availability.read و order.import/reservation.* در صورت تصویب.
- credential encryption، rotation، revoke و audit.
- idempotency/correlation IDs و versioned schema.

### B2C-1 — Catalog و Price Snapshot
- فقط داده انتشار مجاز: external_product_ref، variant، SKU مجاز، عنوان، دسته، قیمت پایه، currency، media reference و source_version.
- بهای تمام‌شده، margin، supplier، حساب‌ها و سند مالی هرگز صادر نشوند.
- mapping و sync idempotent باشد؛ خطای sync به عملیات فروش محلی آسیب نزند.

### B2C-2 — Availability
- physical stock خام از API عمومی خارج نشود.
- مقدار قابل عرضه فقط پس از رزرو و safety stock معتبر منتشر شود.
- observed_at، source_version و freshness_status الزامی باشد.
- stale/offline به‌عنوان نامطمئن نمایش داده شود و مجوز تأیید قطعی سفارش ایجاد نکند.

### B2C-3 — Reservation و Order Import
قبل از کدنویسی باید مرز تراکنش SQLite، lock/concurrency، idempotency، expiry/release، crash recovery و وضعیت سفارش نامعلوم مشخص شوند. رزرو باید در یک transaction معتبر و با قید یکتایی درخواست انجام شود. تکرار command همان نتیجه قبلی را بدهد.

### B2C-4 — Marketplace
یک provider ایرانی فقط پس از انتخاب مالک و دسترسی sandbox/API رسمی انتخاب می‌شود. MarketplaceAdapter از provider جدا باشد. Feed صرفاً catalog discovery است و جایگزین رزرو یا ingest سفارش نیست.

## 4. سناریوهای آزمون اجباری

| ID | سناریو | نتیجه لازم |
|---|---|---|
| BAAR-KH-01 | Baaravar بدون اینترنت | فروش/خرید/حسابداری محلی ادامه یابد |
| BAAR-KH-02 | connector خاموش | هیچ worker/polling و مصرف منابع بی‌مورد |
| BAAR-KH-03 | sync تکراری | mapping و snapshot duplicate نسازد |
| BAAR-KH-04 | stock snapshot stale | مقدار قطعی تلقی نشود |
| BAAR-KH-05 | دو سفارش برای آخرین واحد | فقط یک رزرو موفق |
| BAAR-KH-06 | command پس از timeout تکرار شود | یک اثر عملیاتی/مالی |
| BAAR-KH-07 | disconnect/revoke | دسترسی و jobهای اتصال متوقف، داده محلی حفظ |
| BAAR-KH-08 | Commerce unavailable | تراکنش‌های محلی rollback یا block نشوند |
| BAAR-KH-09 | Marketplace order duplicate | یک سفارش عملیاتی |
| BAAR-KH-10 | اشتراک منقضی | فقط اتصال اختیاری متوقف شود |

## 5. معیارهای منابع و آفلاین

- connector به‌صورت lazy و opt-in فعال شود.
- jobهای اتصال صف جدا، timeout، backoff و concurrency محدود داشته باشند.
- هیچ شبکه یا marketplace call در transaction فروش محلی اجرا نشود.
- lockهای SQLite کوتاه بمانند؛ sync حجیم batch شود.
- RAM/CPU/disk/network و queue growth اندازه‌گیری شود.
- خاموشی، crash و restart باعث گم‌شدن یا تکرار اثر نشوند.

## 6. وضعیت

این سند برنامه آزمون است؛ وجود Extension Plane در اسناد یا ساختار کد، وجود API رزرو، connector فروشگاه یا Marketplace را اثبات نمی‌کند. تا سبز شدن آزمون‌های contract و E2E، اتصال به Khabavar فقط هدف توسعه است و Core بارآور مستقل می‌ماند.
