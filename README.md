# بارآور | Baravar

> نرم‌افزار هوشمند حسابداری و مدیریت فروشگاه — ویژه سوپرمارکت‌ها، خواربارفروشی‌ها و مغازه‌های کوچک ایرانی

**تک‌کاربره · ماژولار · مخصوص بازار ایران · سبک و سریع · Local-First**

[![CI](https://github.com/d3l4var/baaravar/actions/workflows/ci.yml/badge.svg)](https://github.com/d3l4var/baaravar/actions/workflows/ci.yml)

---

## معرفی

بارآور یک نرم‌افزار حسابداری و مدیریت فروشگاه یکپارچه است که چرخه اقتصادی کامل یک فروشگاه — از خرید کالا تا انبارداری، فروش، حسابداری دوطرفه، مدیریت مالی و تحلیل سود و زیان — را در یک محیط آفلاین و قابل اعتماد مدیریت می‌کند.

این مخزن شامل **مجموعه اسناد مهندسی، مستندات اجرایی و Runbook** پروژه بارآور است.

---

## وضعیت پروژه

| بخش | وضعیت |
|------|-------|
| تحلیل محصول (P0) | تکمیل‌شده |
| معماری و طراحی فنی (P1) | تکمیل‌شده (۷ ADR) |
| بازبینی و رفع عیوب | تکمیل‌شده (۵۶+ عیب رفع شد) |
| پیاده‌سازی هسته (P2) | تکمیل‌شده — ۱۸ ماژول، ۳۴ Migration |
| رابط کاربری وب | تکمیل‌شده — ۱۰ صفحه، ۲۱ آزمون مرورگری |
| پوسته دسکتاپ (Wails) | تکمیل‌شده — آزمون پنجره در CI با Xvfb |
| CI | سه کار: Go (vet/gofmt/test -race)، رابط کاربری (Playwright)، دسکتاپ |
| بسته‌بندی نصب (P3) | تکمیل‌شده — tar.gz/zip/deb در Release v0.2.0 |

**وضعیت فعلی:** نرم‌افزار روی میزبان اجرا می‌شود (`baravar serve` یا پوسته
دسکتاپ)، ۲۶ قابلیت PRD نسخه اول پیاده شده و آزمون‌های مالی (توازن دفتر کل،
برابری ارزش انبار با حساب ۱۳۰۱، تغییرناپذیری گردش انبار) در هر اجرا بررسی
می‌شوند. جزئیات: [FEATURE_AUDIT](docs/05-management/FEATURE_AUDIT.md) و
[PROJECT_STATE](docs/05-management/PROJECT_STATE.md).

> معیار پیشرفت بارآور تعداد فایل‌ها و خطوط کد نیست؛ معیار، **صحت عملیات واقعی فروشگاه و قابل اعتماد بودن اعداد مالی** است.

---

## نصب

بسته‌های آماده در [Releases](https://github.com/d3l4var/baaravar/releases) قرار می‌گیرند:

| سیستم | فایل | نصب |
|-------|------|-----|
| لینوکس (amd64/arm64) | `baaravar-<ver>-linux-<arch>.tar.gz` | استخراج و اجرای `./baravar migrate up` سپس `./baravar serve --web web` |
| لینوکس Debian/Ubuntu | `baaravar_<ver>_amd64.deb` | `sudo dpkg -i baaravar_<ver>_amd64.deb` سپس `sudo systemctl enable --now baaravar` |
| ویندوز | `baaravar-<ver>-windows-amd64.zip` | استخراج و اجرای `baravar.exe migrate up` سپس `baravar.exe serve --web web` |

ساخت بسته از سورس: `VERSION=0.2.0 ./scripts/package.sh` (خروجی در `dist/`).

---

## ساختار مستندات

این مستندات در پنج گروه سازمان‌دهی شده‌اند:

### گروه A — اسناد محصول و کسب‌وکار
[اسناد محصول](docs/01-product/)

| سند | توضیح |
|------|-------|
| [PRODUCT_VISION.md](docs/01-product/PRODUCT_VISION.md) | چشم‌انداز و معرفی محصول |
| [PRODUCT_REQUIREMENTS.md](docs/01-product/PRODUCT_REQUIREMENTS.md) | سند نیازمندی‌های محصول (PRD) |

### گروه B — اسناد معماری و طراحی فنی
[اسناد معماری](docs/02-architecture/)

| سند | توضیح |
|------|-------|
| [ARCHITECTURE.md](docs/02-architecture/ARCHITECTURE.md) | سند معماری نرم‌افزار (SAD) |
| [ERD.md](docs/02-architecture/ERD.md) | نمودار ارتباط موجودیت‌ها و مدل داده |
| [ACCOUNTING_RULES.md](docs/02-architecture/ACCOUNTING_RULES.md) | قواعد حسابداری، کدینگ و موتور بهای تمام‌شده |
| [MODULE_CONTRACTS.md](docs/02-architecture/MODULE_CONTRACTS.md) | قراردادهای ماژول‌ها و APIها |

### گروه C — اسناد توسعه و مهندسی
[اسناد مهندسی](docs/03-engineering/)

| سند | توضیح |
|------|-------|
| [REPOSITORY_STRUCTURE.md](docs/03-engineering/REPOSITORY_STRUCTURE.md) | ساختار مخزن، استاندارد کد، استراتژی تست |
| [SECURITY_AUDIT.md](docs/03-engineering/SECURITY_AUDIT.md) | امنیت، ممیزی و کیفیت داده |

### گروه D — Runbook و عملیات
[اسناد عملیاتی](docs/04-runbook/)

| سند | توضیح |
|------|-------|
| [DEVELOPMENT_SETUP.md](docs/04-runbook/DEVELOPMENT_SETUP.md) | راه‌اندازی محیط توسعه |
| [BUILD_MIGRATION_BACKUP.md](docs/04-runbook/BUILD_MIGRATION_BACKUP.md) | ساخت نسخه، Migration، پشتیبان‌گیری، عیب‌یابی |

### گروه E — مدیریت و تحویل پروژه
[اسناد مدیریت](docs/05-management/)

| سند | توضیح |
|------|-------|
| [PROJECT_STATE.md](docs/05-management/PROJECT_STATE.md) | وضعیت فعلی پروژه و نقشه راه |
| [ROADMAP_AND_RISKS.md](docs/05-management/ROADMAP_AND_RISKS.md) | نقشه راه تفصیلی و فهرست ریسک‌ها |
| [adr/](docs/05-management/adr/) | تصمیمات معماری ثبت‌شده (ADR) |

### سند بازبینی
| سند | توضیح |
|------|-------|
| [REVIEW_AND_FIXES.md](docs/REVIEW_AND_FIXES.md) | بازبینی اصولی اسناد و رفع ۲۵ عیب شناسایی‌شده |

### فهرست رسمی اسناد
| سند | توضیح |
|------|-------|
| [DOCUMENT_REGISTER.md](docs/DOCUMENT_REGISTER.md) | فهرست رسمی تمام اسناد با شناسه، نسخه و وضعیت |

---

## اصول بنیادین بارآور

پنج اصل باید در تمام مراحل توسعه رعایت شوند:

| اصل | تعریف |
|------|-------|
| **Financial Integrity** | هیچ سند مالی قطعی بدون ثبت متوازن در دفتر حسابداری پذیرفته نمی‌شود |
| **Inventory Traceability** | موجودی باید از گردش‌های ثبت‌شده قابل بازسازی باشد |
| **Modular Architecture** | هیچ ماژولی نباید مستقیماً منطق داخلی ماژول دیگر را تغییر دهد |
| **Local-First** | قطع اینترنت نباید عملیات اصلی فروشگاه را متوقف کند |
| **Auditability** | تمام اصلاحات مهم باید قابل ردیابی باشند |

---

## پشته فناوری

| لایه | فناوری |
|------|--------|
| Backend | Go |
| Frontend | React + TypeScript |
| Database | SQLite 3.37+ (STRICT, WAL) |
| Desktop | Wails (پیشنهاد اولیه، نیازمند نمونه فنی) |
| API | REST |
| Testing | Go Test + Playwright |
| پلتفرم | Windows و Linux |

---

## تعهد اجرایی پروژه

| اصل | تعهد |
|------|------|
| اصل اول | هیچ قابلیت مالی بدون تعریف قاعده و تست محاسباتی وارد محصول نمی‌شود |
| اصل دوم | هیچ تصمیم معماری مهمی بدون ثبت در ADR تغییر نمی‌کند |
| اصل سوم | مستندات باید با واقعیت کد هماهنگ باشند |
| اصل چهارم | تحویل نهایی شامل اسناد اولیه، نقشه معماری، راهنمای توسعه و Runbook عملیاتی خواهد بود |

> بارآور بدون مجموعه اسناد مهندسی، مستندات اجرایی و Runbook تحویل‌شده، پروژه تکمیل‌شده محسوب نمی‌شود.

---

## شروع سریع

برای شروع توسعه، به این اسناد مراجعه کنید:

1. [چشم‌انداز محصول](docs/01-product/PRODUCT_VISION.md) — درک هدف
2. [PRD](docs/01-product/PRODUCT_REQUIREMENTS.md) — نیازمندی‌ها
3. [معماری](docs/02-architecture/ARCHITECTURE.md) — طراحی فنی
4. [بازبینی و رفع عیوب](docs/REVIEW_AND_FIXES.md) — نتایج بازبینی اصولی
5. [راه‌اندازی محیط توسعه](docs/04-runbook/DEVELOPMENT_SETUP.md) — شروع کدنویسی

---

## مجوز

[MIT](LICENSE) © 2026 d3l4var
