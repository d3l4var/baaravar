# تطبیق قابلیت‌های فنی با طراحی و کاربرد روزمره

تاریخ بازبینی: ۲۰۲۶-۱۲-۲۶ · مبنای سنجش: `docs/01-product/PRODUCT_REQUIREMENTS.md`،
`docs/02-architecture/*`، `docs/03-accounting/*`، ADR-001..012

## روش
هر قابلیت PRD با سه شاهد بررسی شد: کد سرویس، مسیر API، و وجود صفحه/دستور در
رابط کاربری یا CLI. «جزئی» یعنی مسیر فنی هست ولی کاربر روزمره نمی‌تواند
کامل از آن استفاده کند. این نسخه جایگزین فهرست‌های کهنهٔ دورهای پیشین است؛
تاریخچهٔ کامل هر دور در `docs/DEBUG_REPORT.md` ثبت شده است.

## جدول تطبیق (وضعیت main در `664ed988`)

| قابلیت PRD | سرویس | API | رابط کاربری | وضعیت |
|---|---|---|---|---|
| داشبورد (فروش، سود، موجودی) | reporting | `/api/reports/pnl`, `/api/reports/low-stock` | داشبورد | ✅ پیاده |
| کالا: مشخصات، قیمت، بارکد | products | `/api/products` | کالاها | ✅ پیاده |
| کالا: دسته‌بندی | categories | `/api/categories`، فیلتر `/api/products?categoryId=` | کالاها | ✅ پیاده |
| واحد کالا و تبدیل | products | `/api/products/{id}/units` | انتخاب واحد در فروش/خرید | ✅ پیاده |
| بارکدخوان | products | `/api/products/barcode/{code}` | اسکن در فروش/خرید | ✅ پیاده |
| موجودی و هشدار کاهش | inventory/reporting | `/api/reports/low-stock` | داشبورد | ✅ پیاده |
| پیشنهاد تأمین‌کننده هنگام کمبود (PRD §4.4) | reporting/products | `/api/reports/low-stock` + `defaultSupplierId` | داشبورد و کالاها | ✅ پیاده |
| اعلان‌های کمبود موجودی (تاریخچه) | alerts | `/api/alerts/low-stock` (+sync/dismiss) | داشبورد | ✅ پیاده |
| موجودی اولیه و تعدیل انبار | stockadj | `/api/stock-adjustments` | کالاها | ✅ پیاده |
| انبارگردانی (مکان‌محور، سند تعدیل خودکار) | stocktake | `/api/stocktakes` | انبارگردانی | ✅ پیاده |
| انتقال بین مکان‌ها | stocktransfer | `/api/stock-transfers` | انبارگردانی | ✅ پیاده |
| گردش کالا (کارتکس) | reporting | `/api/products/{id}/movements` | کالاها → گردش کالا | ✅ پیاده |
| خرید، برگشت خرید | purchasing | `/api/purchases`, `/returns` | خریدها | ✅ پیاده |
| فروش، برگشت فروش | sales | `/api/sales`, `/returns` | فروش/فاکتورها | ✅ پیاده |
| پیش‌نویس سند | sales/purchasing | `drafts` | دکمه پیش‌نویس | ✅ پیاده |
| تخفیف سطری و تخفیف کل فاکتور | money/sales/purchasing | `invoiceDiscountTotal` | فروش/خرید | ✅ پیاده (Migration 0074) |
| مالیات قابل تنظیم (نرخ پایهٔ ۱/۱۰۰۰۰) | tax | `/api/settings` (`tax/*`) | تنظیمات + فروش/خرید | ✅ پیاده |
| هزینهٔ جانبی خرید (landed cost) | purchasing | `landedCost` | خرید | ✅ پیاده |
| صندوق/بانک/کارتخوان | cash | `/api/cash/*` | صندوق و بانک | ✅ پیاده |
| دریافت/پرداخت و تخصیص | cash | `/api/cash/receipts`, `/payments` | صندوق | ✅ پیاده |
| انتقال و تسویه کارتخوان | cash | `/transfers`, `/pos-settlements` | صندوق | ✅ پیاده |
| تعدیل دستی مانده حساب (سند تعدیل) | cash | `/api/cash/accounts/{id}/balance` | صندوق | ✅ پیاده |
| مغایرت‌گیری صورت‌حساب بانکی | reconcile | `/api/cash/accounts/{id}/reconcile` | صندوق و بانک | ✅ پیاده |
| چک و سفته (ثبت، وصول، برگشت، تسویه، سررسید) | cheques | `/api/cheques` | چک‌ها | ✅ پیاده |
| طرف حساب و مانده | contacts | `/api/contacts`, `/balance` | طرف حساب‌ها | ✅ پیاده |
| هزینه‌های جاری | expenses | `/api/expenses` | هزینه‌ها | ✅ پیاده |
| سود و زیان | reporting | `/api/reports/pnl` | گزارش‌ها | ✅ پیاده |
| تراز آزمایشی | reporting | `/api/reports/trial-balance` | گزارش‌ها | ✅ پیاده |
| ترازنامه | reporting | `/api/reports/balance-sheet` | گزارش‌ها | ✅ پیاده |
| صورت جریان نقدی | reporting | `/api/reports/cash-flow` | گزارش‌ها | ✅ پیاده |
| فروش به تفکیک کالا | reporting | `/api/reports/product-sales` | گزارش‌ها | ✅ پیاده |
| سود به تفکیک دسته | reporting | `/api/reports/profit-by-category` | گزارش‌ها | ✅ پیاده |
| مقایسه ماهانه (شمسی) | reporting + core/jalali | `/api/reports/monthly-sales` | گزارش‌ها | ✅ پیاده |
| فروش روزانه | reporting | `/api/reports/daily-sales` | گزارش‌ها | ✅ پیاده |
| گزارش پایان روز (Z-Report) | reporting | `/api/reports/z-report` | گزارش‌ها | ✅ پیاده |
| لیست سفارش/پیشنهاد خرید | reporting | `/api/reports/purchase-suggestions` | گزارش‌ها | ✅ پیاده |
| کالاهای نزدیک انقضا | reporting | `/api/reports/expiring` | داشبورد/کالاها | ✅ پیاده |
| دفتر کل / ریز حساب | reporting | `/api/reports/ledger`, `/api/accounts` | گزارش‌ها | ✅ پیاده |
| سند اصلاحی دستی (با Idempotency-Key) | journal | `/api/journal-entries` | گزارش‌ها | ✅ پیاده (Migration 0060) |
| دوره مالی و اختتامیه | fiscal/closing | `/api/fiscal/*`, `/api/periods` | تنظیمات | ✅ پیاده |
| نقطهٔ سفارش متمایز از حداقل موجودی | products/reporting | `reorderPoint` | کالاها | ✅ پیاده (Migration 0056) |
| نمایش ریال/تومان (سیستماتیک) | settings/reporting | `ui/currency_display` | تنظیمات + همهٔ صفحات | ✅ پیاده (Migration 0057) |
| ایمپورت دسته‌ای کالا (CSV) | products | `/api/products/import` | کالاها | ✅ پیاده |
| ورود گروهی اقلام خرید (اکسل/CSV) | purchasing | `/api/purchases/import` | خرید | ✅ پیاده |
| ایدِمپوتنسی سطح درخواست (R23) | core/idempotency | هدر `Idempotency-Key` روی همهٔ POSTهای اثرگذار | api.ts | ✅ پیاده |
| پشتیبان‌گیری/بازیابی | backup | `/api/backup` | تنظیمات + CLI | ✅ پیاده |
| شناسهٔ نصب (WA-01) | identity | `/api/installation` | — (CLI/health-check) | ✅ پیاده (Migration 0045) |
| سطح شریک — snapshot کاتالوگ/قیمت (WA-02) | partner | `/api/partner/*` | — (CLI اعتبارنامه) | ✅ پیاده (Migration 0046) |
| پوستهٔ دسکتاپ (Wails/WebKitGTK) | desktop | — | پنجرهٔ دسکتاپ | ✅ پیاده و در CI با Xvfb آزموده می‌شود |
| آزمون مرورگری و CI | — | — | Playwright + Xvfb + بسته‌سازی | ✅ پیاده |

## شکاف‌های واقعی باقی‌مانده (صادقانه، ۲۰۲۶-۱۲-۲۶)

- **رمزنگاری دادهٔ در حال سکون** — پیاده نشده؛ ADR-012 پیشنهادی و منتظر تصمیم مالک (پیشنهاد: رمزنگاری دیسک سیستم‌عامل + Runbook).
- **انطباق سامانهٔ مؤدیان / صورت‌حساب الکترونیکی** — پیاده نشده؛ ADR-011 پیشنهادی و منتظر تصمیم مالک (فاز ۰ تحقیق).
- **آزمون روی ویندوز واقعی** — CI فقط لینوکس است؛ پوستهٔ دسکتاپ با Xvfb آزموده می‌شود ولی ویندوز ۱۰/۱۱ واقعی باقی است (R-11).
- **پذیرش فیزیکی** — بارکدخوان USB واقعی، بازیابی پس از قطع برق و آزمون با دادهٔ واقعی مغازه باقی است.
- **افزودن/حذف قلم پیش‌نویس از API** (`POST/DELETE /api/sales/{id}/items`) — مسیر پشتیبان دارد ولی UI پیش‌نویس را یک‌جا با اقلام می‌سازد؛ شکاف کاربری نیست.
- **موبایل** — خارج از دامنهٔ محصول؛ حداقل عرض پشتیبانی‌شده ۱۰۲۴ CSS px است (تصمیم محصول در PR #13).

## تاریخچه
بخش‌های قدیمی این سند (دورهای ۳۴، ۴۰، ۴۶) با وضعیت واقعی کد هم‌راستا شدند؛
شکاف‌هایی که در آن‌ها «پیاده‌نشده» فهرست شده بود (مغایرت‌گیری بانکی، ایمپورت
CSV، تخفیف کل فاکتور، نمایش تومان، نقطهٔ سفارش، سند اصلاحی دستی) همگی در
main پیاده و آزموده شده‌اند. شرح هر دور در `docs/DEBUG_REPORT.md` است.
