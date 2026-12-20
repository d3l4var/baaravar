# بارآور | Baravar

**نرم‌افزار حسابداری و مدیریت فروشگاه — تک‌کاربره، آفلاین، فارسی و راست‌به‌چپ**

حسابداری دوطرفه، انبارداری با بهای تمام‌شده، فروش و خرید، صندوق و بانک،
مالیات، گزارش‌های مالی و پشتیبان‌گیری — همه در یک برنامهٔ محلی روی رایانهٔ
خود فروشگاه. بدون سرور، بدون اینترنت، بدون اشتراک.

[![CI](https://github.com/d3l4var/baaravar/actions/workflows/ci.yml/badge.svg)](https://github.com/d3l4var/baaravar/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/d3l4var/baaravar?label=release)](https://github.com/d3l4var/baaravar/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?logo=go&logoColor=white)](go.mod)
[![SQLite](https://img.shields.io/badge/SQLite-STRICT%20%2B%20WAL-003B57?logo=sqlite&logoColor=white)](migrations/)

---

## نگاه سریع

| داشبورد | فروش |
|---|---|
| ![داشبورد](docs/screenshots/dashboard.png) | ![فروش](docs/screenshots/sales.png) |
| **کالاها و انبار** | **گزارش‌ها** |
| ![کالاها](docs/screenshots/products.png) | ![گزارش‌ها](docs/screenshots/reports.png) |
| **صندوق و بانک** | **طرف حساب‌ها** |
| ![صندوق](docs/screenshots/cash.png) | ![طرف حساب‌ها](docs/screenshots/contacts.png) |

---

## چرا بارآور

فروشگاه کوچک به نرم‌افزاری نیاز دارد که **عددهایش درست باشد**، نه به داشبورد
شلوغ. بارآور با همین معیار ساخته شده:

- **هر سند مالی در یک تراکنش اتمیک** ثبت می‌شود؛ سند ناتوازن اصلاً ساخته نمی‌شود
  (Triggerهای سطح دیتابیس، نه فقط کد).
- **ارزش انبار همیشه برابر ماندهٔ حساب ۱۳۰۱** است و در هر اجرا بررسی می‌شود
  (`baravar health-check`).
- **گردش انبار تغییرناپذیر** است؛ UPDATE/DELETE روی `stock_movements` توسط
  Trigger مسدود می‌شود.
- **بهای تمام‌شده** با میانگین موزون متحرک و FIFO، شامل سرشکن هزینهٔ جانبی خرید.
- **آفلاین واقعی**: تنها وابستگی دیتابیس `modernc.org/sqlite` است (خالص Go، بدون CGo).

---

## قابلیت‌ها

### پیاده‌شده و آزمون‌شده

| حوزه | قابلیت |
|------|--------|
| **کالا** | چند واحد با ضریب کسر، چند بارکد، دسته‌بندی، حداقل موجودی، تاریخچهٔ قیمت، **ایمپورت دسته‌ای CSV** |
| **خرید** | فاکتور خرید نقدی/نسیه، تخفیف سطری و **تخفیف سطح فاکتور**، مالیات خرید، **هزینهٔ جانبی (حمل/بیمه) با سرشکن به بهای تمام‌شده**، برگشت به تأمین‌کننده (API) |
| **فروش** | فروش نقدی/نسیه/ترکیبی، اسکن بارکد، چند واحد، تخفیف سطری و **تخفیف سطح فاکتور**، مالیات فروش، برگشت جزئی و کامل (API)، چاپ فاکتور، **میان‌بر کیبورد صندوق** (F2/F9/Esc/+/−/Delete) |
| **مالیات** | نرخ قابل تنظیم (پایهٔ یک‌ده‌هزارم)، محاسبهٔ خودکار یا مبلغ صریح سطر، حساب ۲۲۰۰ |
| **انبار** | موجودی اولیه، اضافه‌شمارش، کسری، ضایعات، موجودی منفی با ارزش‌گذاری موقت، **انبارگردانی با سند تعدیل خودکار** |
| **بهای تمام‌شده** | میانگین موزون متحرک + FIFO، بازیافت بهای برگشت، تسویهٔ کسری |
| **حسابداری** | دفتر روزنامه/کل، تراز آزمایشی، ترازنامه، سود و زیان، **صورت جریان نقدی**، دفتر معین طرف حساب |
| **صندوق و بانک** | دریافت/پرداخت، تخصیص به مطالبات/بدهی‌ها، پیش‌دریافت/پیش‌پرداخت، انتقال، تسویهٔ کارت‌خوان |
| **هزینه‌ها** | ثبت هزینه با سند حسابداری و کسر از صندوق، شماره‌گذاری اتمیک |
| **دوره مالی** | سال مالی شمسی (خودکار برای نصب تازه)، بستن/بازگشایی با سند اختتامیه |
| **ممیزی** | `audit_logs` برای همهٔ عملیات مالی، رویداد تغییرناپذیر با idempotency |
| **گزارش پایان روز** | Z-Report یک‌کلیکی: تعداد فاکتور، نقدی/نسیه، برگشت، سود روز، مانده صندوق، کالاهای کم — قابل چاپ |
| **لیست سفارش** | کالاهای زیر حداقل با مقدار پیشنهادی، آخرین قیمت خرید و تأمین‌کننده — قابل چاپ |
| **جست‌وجوی سریع** | جست‌وجوی کالا با نام/کد/بارکد در فروش و خرید با پیشنهاد درون‌پنل |
| **ورود اکسل** | درج اقلام خرید با چسباندن سطرهای اکسل یا فایل CSV/TSV |
| **مدیریت کالا** | کارت کالا، پنل جزئیات کامل، ویرایش، حذف، فیلتر و حذف دسته‌بندی، صفحه‌کلید عددی |
| **تاریخ انقضا** | فیلد انقضا روی کالا، گزارش کالاهای نزدیک انقضا (۷ روز + منقضی)، رنگ‌بندی در فهرست و هشدار داشبورد |
| **صندوق و بانک** | مدیریت کامل حساب‌ها (شماره حساب، بانک، شعبه، شبا، کارت، توضیحات؛ غیرفعال‌سازی/حذف)، دریافت، پرداخت، انتقال |
| **چک و سفته** | ثبت چک دریافتی/پرداختی، وصول، برگشت، تسویه، هشدار سررسید در داشبورد |
| **راهنمای کاربر** | راهنمای گام‌به‌گام درون هر ۱۲ بخش با کلید حبابی کنار خودش |
| **عملیات** | پشتیبان‌گیری خودکار/دستی، بازیابی، health-check، بستهٔ نصب tar.gz/zip/deb |

### هنوز پیاده نشده (صادقانه)

- رابط کاربری برگشت فروش و برگشت خرید (مسیر API و سرویس کامل است؛ صفحهٔ UI ندارد)
- رابط کاربری ساخت/ویرایش دورهٔ مالی سفارشی (API `POST/PUT /api/periods` هست؛ فرم UI فقط بستن/بازگشایی دارد)
- مغایرت‌گیری صندوق/بانک (reconciliation)
- رمزنگاری فایل SQLite
- اجرای CI روی ویندوز (فعلاً فقط لینوکس)
- نمایش سیستماتیک تومان (ذخیره و نمایش ریال است)
- نقطهٔ سفارش مستقل از حداقل موجودی
- سند اصلاحی مستقل (فعلاً فقط برگشت)
- پذیرش فیزیکی: بارکدخوان USB واقعی، سیستم ۴GB RAM، نصب/بازیابی روی ویندوز و ماشین مستقل

فهرست کامل با شاهد آزمون: [FEATURE_AUDIT](docs/05-management/FEATURE_AUDIT.md)

---

## امنیت

- سرور به‌صورت پیش‌فرض فقط روی `127.0.0.1` گوش می‌دهد؛ دادهٔ مالی از شبکه در دسترس نیست.
- اجرای روی آدرس غیرمحلی بدون کد دسترسی **رد می‌شود**:

  ```bash
  baravar serve --host 0.0.0.0 --token "یک-کد-دست‌کم-۱۶-نویسه‌ای"
  # یا: BARAVAR_TOKEN=... baravar serve --host 0.0.0.0
  ```

  در این حالت همهٔ `/api/*` هدر `Authorization: Bearer <token>` می‌خواهند و
  رابط کاربری صفحهٔ ورود کد نشان می‌دهد.
- فایل پایگاه‌داده رمزنگاری نشده است؛ برای محافظت، از حساب کاربری محافظت‌شده و
  رمزنگاری دیسک سیستم‌عامل استفاده کنید.

## نصب

بسته‌های آماده در [Releases](https://github.com/d3l4var/baaravar/releases):

| سیستم | فایل | نصب |
|-------|------|-----|
| لینوکس amd64/arm64 | `baaravar-<ver>-linux-<arch>.tar.gz` | `tar xzf ...` سپس `./baravar migrate up` و `./baravar serve --web web` |
| Debian/Ubuntu | `baaravar_<ver>_amd64.deb` | `sudo dpkg -i ...` سپس `sudo systemctl enable --now baaravar` |
| ویندوز | `baaravar-<ver>-windows-amd64.zip` | استخراج، `baravar.exe migrate up`، `baravar.exe serve --web web` |

سپس مرورگر را روی <http://127.0.0.1:8080> باز کنید. دورهٔ مالی سال جاری
شمسی در نخستین اجرا خودکار ساخته می‌شود.

### ساخت از سورس

```bash
git clone https://github.com/d3l4var/baaravar.git
cd baaravar
cd frontend && npm ci && npm run build && cd ..
go build -o bin/baravar ./cmd/baravar
./bin/baravar migrate up
./bin/baravar serve --web frontend/dist
```

ساخت بستهٔ نصب: `VERSION=0.2.7 ./scripts/package.sh` (خروجی در `dist/`).

---

## دستورهای خط فرمان

```bash
baravar migrate up|status|down     # اجرای Migrationها
baravar serve --port 8080 --web web
baravar health-check               # توازن دفتر، ارزش انبار، مانده صندوق‌ها
baravar report --type pnl|balance-sheet|stock
baravar period list|close|reopen
baravar backup | restore
baravar lookup --barcode 6260000000001
```

---

## معماری

**Modular Monolith، Local-First** (ADR-001) — یک باینری Go، یک فایل SQLite،
یک رابط وب که با Wails هم به‌صورت پنجرهٔ دسکتاپ اجرا می‌شود.

```
cmd/baravar            نقطهٔ ورود CLI و سرور
internal/
  accounting           موتور ثبت سند دوطرفه (قواعد نسخه‌گذاری‌شده)
  costing              میانگین موزون متحرک + FIFO
  inventory            گردش انبار و مانده‌ها (تغییرناپذیر)
  sales, purchasing    اسناد فروش و خرید (پیش‌نویس → قطعی)
  cash, expenses       صندوق/بانک و هزینه‌ها
  stockadj, categories موجودی اولیه، تعدیل، دسته‌بندی
  tax                  نرخ مالیات و محاسبهٔ سطر
  reporting            سود و زیان، ترازنامه، جریان نقدی، دفتر کل
  closing, fiscal      دورهٔ مالی و بستن حساب‌ها
  audit, core/events   ممیزی، رویداد ایدمپوتنت، پول و تاریخ جلالی
adapters/database/sqlite   Migration runner با checksum SHA-256
frontend/                  React + TypeScript (RTL، تقویم شمسی)
migrations/                ۵۴ Migration (STRICT، WAL، Triggerهای یکپارچگی)
tests/                     آزمون‌های سناریوی واقعی و مرور (REVIEW-xxx)
```

تصمیم‌های معماری در [ADRها](docs/05-management/adr/) ثبت شده‌اند.

---

## آزمون و کیفیت

```bash
go test -race -count=1 -timeout 30m ./...   # ۲۱ پکیج، شامل آزمون‌های مرور و سناریو
cd frontend && npx playwright test # ۴۹ آزمون مرورگری روی UI واقعی
./bin/baravar health-check        # بررسی یکپارچگی داده روی دیتابیس
```

CI در هر push سه کار را اجرا می‌کند: Go (gofmt/vet/`-race`)، رابط کاربری
(build + Playwright)، و پنجرهٔ دسکتاپ با Xvfb؛ به‌علاوه ساخت بستهٔ نصب.

آزمون‌های کلیدی: سناریوی کامل چرخهٔ اقتصادی، نامتغیر «ارزش انبار = ۱۳۰۱» در
هر گام، رد سند در دورهٔ بسته‌شده، تغییرناپذیری اسناد قطعی، و آزمون‌های
REVIEW-001…079 که هر یافتهٔ ممیزی را به یک آزمون پایدار تبدیل کرده‌اند.

---

## تغییرات نسخه‌ها

فهرست کامل تغییرات و راهنمای ارتقا: [CHANGELOG.md](./CHANGELOG.md)

## مستندات

| گروه | سند |
|------|-----|
| محصول | [چشم‌انداز](docs/01-product/PRODUCT_VISION.md) · [PRD](docs/01-product/PRODUCT_REQUIREMENTS.md) |
| معماری | [SAD](docs/02-architecture/ARCHITECTURE.md) · [ERD](docs/02-architecture/ERD.md) · [قواعد حسابداری](docs/02-architecture/ACCOUNTING_RULES.md) · [قرارداد ماژول‌ها](docs/02-architecture/MODULE_CONTRACTS.md) |
| مهندسی | [ساختار مخزن](docs/03-engineering/REPOSITORY_STRUCTURE.md) · [امنیت](docs/03-engineering/SECURITY_AUDIT.md) |
| عملیات | [راه‌اندازی توسعه](docs/04-runbook/DEVELOPMENT_SETUP.md) · [ساخت و پشتیبان](docs/04-runbook/BUILD_MIGRATION_BACKUP.md) |
| مدیریت | [وضعیت پروژه](docs/05-management/PROJECT_STATE.md) · [نقشه راه](docs/05-management/ROADMAP_AND_RISKS.md) · [ممیزی قابلیت‌ها](docs/05-management/FEATURE_AUDIT.md) · [گزارش عیب‌یابی](docs/DEBUG_REPORT.md) |

---

## اصول بنیادین

| اصل | تعریف |
|------|-------|
| **Financial Integrity** | هیچ سند قطعی بدون ثبت متوازن پذیرفته نمی‌شود |
| **Inventory Traceability** | موجودی از گردش‌های ثبت‌شده قابل بازسازی است |
| **Modular Architecture** | مرز ماژول‌ها با قرارداد مشخص است |
| **Local-First** | قطع اینترنت عملیات فروشگاه را متوقف نمی‌کند |
| **Auditability** | هر اصلاح مهم قابل ردیابی است |

---

## مجوز

[MIT](LICENSE) © 2026 d3l4var
