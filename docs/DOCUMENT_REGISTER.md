# فهرست رسمی اسناد بارآور (Document Register)

| فیلد | مقدار |
|------|--------|
| شناسه سند | DOC-REG-001 |
| نسخه | 1.0 |
| تاریخ | ۱۴۰۵/۰۹/۱۲ |
| وضعیت | فعال |

---

## قواعد مدیریت اسناد

- هر سند دارای شناسه یکتا، نسخه، تاریخ و وضعیت تأیید است
- تصمیم‌های تأییدنشده از تصمیم‌های قطعی جدا می‌مانند
- مستندات باید با واقعیت کد هماهنگ باشند
- تغییرات سند در تاریخچه ثبت می‌شوند
- اسناد مرتبط به هم ارجاع می‌دهند

---

## فهرست اسناد

### گروه A — اسناد محصول و کسب‌وکار

| شناسه | نام سند | نسخه | وضعیت | مسیر |
|-------|---------|------|-------|------|
| DOC-A-001 | چشم‌انداز محصول | 1.0 | تأیید اولیه | docs/01-product/PRODUCT_VISION.md |
| DOC-A-002 | نیازمندی‌های محصول (PRD) | 1.0 | پیش‌نویس تأییدشده | docs/01-product/PRODUCT_REQUIREMENTS.md |

### گروه B — اسناد معماری و طراحی فنی

| شناسه | نام سند | نسخه | وضعیت | مسیر |
|-------|---------|------|-------|------|
| DOC-B-001 | معماری نرم‌افزار (SAD) | 1.0 | طراحی تفصیلی | docs/02-architecture/ARCHITECTURE.md |
| DOC-B-002 | ERD و مدل داده | 1.0 | طراحی تفصیلی | docs/02-architecture/ERD.md |
| DOC-B-003 | قواعد حسابداری و موتور بهای تمام‌شده | 1.0 | طراحی تفصیلی | docs/02-architecture/ACCOUNTING_RULES.md |
| DOC-B-004 | قراردادهای ماژول‌ها | 1.0 | طراحی تفصیلی | docs/02-architecture/MODULE_CONTRACTS.md |

### گروه C — اسناد توسعه و مهندسی

| شناسه | نام سند | نسخه | وضعیت | مسیر |
|-------|---------|------|-------|------|
| DOC-C-001 | ساختار مخزن و استاندارد کد | 1.0 | پیش‌نویس تأییدشده | docs/03-engineering/REPOSITORY_STRUCTURE.md |
| DOC-C-002 | امنیت، ممیزی و کیفیت | 1.0 | پیش‌نویس | docs/03-engineering/SECURITY_AUDIT.md |
| DOC-C-003 | کنترل مسیرهای نوشتن شناسهٔ نصب | 1.0 | پذیرفته‌شده برای اجرا (PR #7) | docs/03-engineering/INSTALLATION_IDENTITY_WRITE_PATHS.md |
| DOC-C-004 | هم‌راستایی با استانداردهای اکوسیستم Keyavar | 0.1 | پیش‌نویس همراه PR الحاق | docs/ecosystem/KEYAVAR_ALIGNMENT.md |

### گروه D — Runbook و عملیات

| شناسه | نام سند | نسخه | وضعیت | مسیر |
|-------|---------|------|-------|------|
| DOC-D-001 | راه‌اندازی محیط توسعه | 1.0 | پیش‌نویس | docs/04-runbook/DEVELOPMENT_SETUP.md |
| DOC-D-002 | ساخت نسخه، Migration و پشتیبان‌گیری | 1.0 | پیش‌نویس | docs/04-runbook/BUILD_MIGRATION_BACKUP.md |
| DOC-D-003 | Runbook یکپارچگی شریک: Snapshot کاتالوگ/قیمت پایه | 0.1 | آماده برای dry-run (WA-02) | docs/04-runbook/PARTNER_SNAPSHOT_INTEGRATION.md |

### سند بازبینی و رفع عیوب

| شناسه | نام سند | نسخه | وضعیت | مسیر |
|-------|---------|------|-------|------|
| DOC-REVIEW-001 | بازبینی و رفع عیوب اسناد | 1.0 | تأییدشده | docs/REVIEW_AND_FIXES.md |

### گروه E — مدیریت و تحویل پروژه

| شناسه | نام سند | نسخه | وضعیت | مسیر |
|-------|---------|------|-------|------|
| DOC-E-001 | وضعیت پروژه و نقشه راه | 1.0 | در حال توسعه | docs/05-management/PROJECT_STATE.md |
| DOC-E-002 | نقشه راه و ریسک‌ها | 1.0 | پیش‌نویس تأییدشده | docs/05-management/ROADMAP_AND_RISKS.md |
| ADR-001 | Modular Monolith + Local-First | 1.0 | تأییدشده | docs/05-management/adr/ADR-001-modular-monolith-local-first.md |
| ADR-002 | Go + React + SQLite + Wails | 1.0 | تأیید مشروط | docs/05-management/adr/ADR-002-go-react-sqlite-wails.md |
| ADR-003 | Moving Average + FIFO | 1.0 | تأییدشده | docs/05-management/adr/ADR-003-cost-method-moving-average-fifo.md |
| ADR-004 | موجودی منفی و ارزش‌گذاری موقت | 1.0 | تأییدشده | docs/05-management/adr/ADR-004-negative-inventory-provisional-valuation.md |
| ADR-005 | تقویم شمسی در نمایش | 1.0 | تأییدشده | docs/05-management/adr/ADR-005-jalali-calendar-display.md |
| ADR-006 | مبلغ INTEGER ریال | 1.0 | تأییدشده | docs/05-management/adr/ADR-006-integer-money-rial.md |
| ADR-007 | رویداد محور و Idempotency | 1.0 | تأییدشده | docs/05-management/adr/ADR-007-event-driven-idempotency.md |
| ADR-009 | شناسهٔ نصب (Installation Identity) | 0.1 | پذیرفته‌شده برای اجرا (PR #7) | docs/05-management/adr/ADR-009-installation-identity.md |
| ADR-011 | انطباق سامانهٔ مؤدیان و صورت‌حساب الکترونیکی | 0.1 | پیشنهادی — در انتظار تصمیم مالک | docs/05-management/adr/ADR-011-tax-authority-compliance.md |
| ADR-012 | رمزنگاری دادهٔ در حال سکون | 0.1 | پیشنهادی — در انتظار تصمیم مالک | docs/05-management/adr/ADR-012-encryption-at-rest.md |

---

## اسناد برنامه‌ریزی‌شده برای آینده

| شناسه | نام سند | وضعیت | زمان تدوین |
|-------|---------|-------|------------|
| DOC-B-005 | طراحی فیزیکی SQLite (DDL) | در انتظار | P2 |
| DOC-B-006 | مشخصات API | در انتظار | P2 |
| DOC-C-003 | راهنمای توسعه‌دهنده | در انتظار | P2 |
| DOC-D-003 | عیب‌یابی تفصیلی | در انتظار | P2 |
| DOC-D-004 | راهنمای کاربر نهایی | در انتظار | P3 |

---

## وضعیت‌های سند

| وضعیت | تعریف |
|-------|-------|
| پیش‌نویس | در حال تدوین، ممکن است تغییر کند |
| پیش‌نویس تأییدشده | محتوای اولیه تأیید شده، قابل توسعه |
| طراحی تفصیلی | طراحی کامل، آماده برای پیاده‌سازی |
| تأییدشده | قطعی، تغییر نیازمند ADR |
| تأیید مشروط | قطعی مشروط به بررسی فنی |
| در حال توسعه | در حال تکمیل |
| در انتظار | هنوز تدوین نشده |

---

## فایل‌های همراه (تحویل آینده)

علاوه بر این اسناد، فایل‌های زیر نیز تحویل خواهند شد:

- نمودارهای معماری و گردش عملیات (Mermaid در اسناد)
- نمودار ERD با قابلیت ویرایش (Mermaid در ERD.md)
- فایل SQL ایجاد ساختار اولیه پایگاه داده (در migrations/)
- نمونه تنظیمات محیط توسعه (در baravar.config.json)
- اسکریپت‌های راه‌اندازی و تست (در scripts/)
- چک‌لیست انتشار نسخه (در BUILD_MIGRATION_BACKUP.md)
- چک‌لیست تحویل و کنترل کیفیت (در ROADMAP_AND_RISKS.md)