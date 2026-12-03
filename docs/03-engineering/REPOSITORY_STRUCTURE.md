# سند ساختار مخزن و استاندارد کدنویسی — بارآور

| فیلد | مقدار |
|------|--------|
| شناسه سند | DOC-C-001 |
| نسخه | 1.0 |
| تاریخ | ۱۴۰۵/۰۹/۱۲ |
| وضعیت | پیش‌نویس تأییدشده |
| مرحله | P1 — استاندارد توسعه |

---

## ۱. ساختار مخزن کد

```mermaid
flowchart TB
    ROOT["baravar/"]
    ROOT --> CMD["cmd/"]
    ROOT --> INTERNAL["internal/"]
    ROOT --> ADAPTERS["adapters/"]
    ROOT --> API["api/"]
    ROOT --> FRONTEND["frontend/"]
    ROOT --> MIGRATIONS["migrations/"]
    ROOT --> TESTS["tests/"]
    ROOT --> DOCS["docs/"]
    ROOT --> SCRIPTS["scripts/"]

    CMD --> CMDMAIN["baravar/main.go"]
    INTERNAL --> APP["app/"]
    INTERNAL --> CORE["core/"]
    INTERNAL --> MOD1["products/ inventory/ costing/"]
    INTERNAL --> MOD2["sales/ purchasing/ accounting/"]
    INTERNAL --> MOD3["contacts/ cash/ reporting/"]
    INTERNAL --> MOD4["barcode/ backup/ fiscal/ audit/ extensions/"]

    CORE --> COREMOD["money/ quantity/ errors/ events/"]

    ADAPTERS --> ADPDB["database/sqlite/"]
    ADAPTERS --> ADPBAR["barcode/"]
    ADAPTERS --> ADPBACK["backup/"]
    ADAPTERS --> ADPDESK["desktop/"]

    API --> APIHAND["handlers/ middleware/ routes/"]

    FRONTEND --> FESRC["src/ app/ modules/ components/ layouts/ hooks/ services/"]
    FRONTEND --> FETEST["tests/"]

    TESTS --> TESTUNIT["unit/ integration/"]
    TESTS --> TESTACC["accounting/ inventory/ acceptance/"]
```

### ساختار کامل پوشه‌ها

```
baravar/
├── cmd/
│   └── baravar/
│       └── main.go
├── internal/
│   ├── app/
│   ├── core/
│   │   ├── money/
│   │   ├── quantity/
│   │   ├── errors/
│   │   └── events/
│   ├── products/
│   ├── inventory/
│   ├── costing/
│   ├── sales/
│   ├── purchasing/
│   ├── accounting/
│   ├── contacts/
│   ├── cash/
│   ├── reporting/
│   ├── barcode/
│   ├── backup/
│   ├── fiscal/
│   ├── audit/
│   └── extensions/
├── adapters/
│   ├── database/
│   │   └── sqlite/
│   ├── barcode/
│   ├── backup/
│   └── desktop/
├── api/
│   ├── handlers/
│   ├── middleware/
│   └── routes/
├── frontend/
│   ├── src/
│   │   ├── app/
│   │   ├── modules/
│   │   ├── components/
│   │   ├── layouts/
│   │   ├── hooks/
│   │   └── services/
│   └── tests/
├── migrations/
├── tests/
│   ├── unit/
│   ├── integration/
│   ├── accounting/
│   ├── inventory/
│   └── acceptance/
├── docs/
├── scripts/
├── go.mod
├── Makefile
└── README.md
```

> این ساختار پیشنهادی است؛ هنوز مخزن واقعی ساخته نشده و نباید آن را با کد پیاده‌سازی‌شده اشتباه بگیریم.

---

## ۲. اصول کدنویسی

### ۲.۱. اصول کلی Go

| اصل | توضیح |
|-----|-------|
| Clean Architecture | لایه‌های domain، usecase و adapter جدا |
| Interface-first | قراردادها قبل از پیاده‌سازی تعریف می‌شوند |
| Small packages | هر ماژول کوچک و متمرکز |
| Error wrapping | با `fmt.Errorf` و `%w` |
| Context propagation | تمام متدها ctx دریافت می‌کنند |
| No global state | وابستگی تزریق می‌شود |

### ۲.۲. قواعد دامنه‌ای

| قاعده | توضیح |
|-------|-------|
| Money به‌صورت int64 | هرگز float برای مبلغ |
| Quantity با Scale | مقدار و مقیاس جدا |
| UUID به‌صورت TEXT | نه INTEGER |
| تاریخ میلادی در ذخیره | شمسی در لایه نمایش |
| تراکنش اتمیک | تمام عملیات مرتبط در یک tx |
| Read-only به جداول سایر ماژول‌ها | دسترسی از طریق قرارداد |

---

## ۳. استراتژی Git و نسخه‌گذاری

### ۳.۱. مدل شاخه‌ها

| شاخه | هدف |
|------|------|
| main | نسخه‌های پایدار منتشرشده |
| develop | ادغام ویژگی‌های کامل |
| feature/* | توسعه یک ویژگی |
| fix/* | رفع باگ |
| release/* | آماده‌سازی انتشار |

### ۳.۲. قواعد Commit

- پیام commit به‌صورت معنادار و خلاصه
- فرمت پیشنهادی: `type(scope): description`
- انواع: feat, fix, docs, refactor, test, chore, migration
- هر commit یک کار منطقی انجام می‌دهد

### ۳.۳. نسخه‌گذاری

- Semantic Versioning: `MAJOR.MINOR.PATCH`
- قبل از نسخه 1.0: `0.x.y` (توسعه اولیه)
- پس از نسخه 1.0: تغییرات ناسازگار = MAJOR، ویژگی جدید = MINOR، رفع باگ = PATCH

---

## ۴. مدیریت خطا و Logging

### ۴.۱. سلسله‌مراتب خطا

| سطح | مثال | رفتار |
|-----|------|-------|
| Domain Error | موجودی ناکافی، سند نامتوازن | بازگشت به کاربر با پیام فارسی |
| Infrastructure Error | خطای دیتابیس، فایل | بازگشت + لاگ |
| Panic | خطای غیرمنتظره | بازیابی + لاگ + هشدار |

### ۴.۲. Logging

| سطح | کاربرد |
|-----|--------|
| ERROR | خطاهای نیاز به توجه |
| WARN | وضعیت‌های غیرعادی اما قابل ادامه |
| INFO | رویدادهای مهم کسب‌وکار (قطعی فروش، بستن دوره) |
| DEBUG | اطلاعات ردیابی برای توسعه |

### ۴.۳. Audit Log

تمام اصلاحات مهم در `audit_logs` ثبت می‌شوند:

| فیلد | توضیح |
|------|-------|
| user | کاربر انجام‌دهنده |
| action | نوع عملیات |
| entity_type | نوع موجودیت |
| entity_id | شناسه موجودیت |
| before | وضعیت قبل (JSON) |
| after | وضعیت بعد (JSON) |
| timestamp | زمان (UTC) |

---

## ۵. استراتژی تست

برای بارآور تست معمولی کافی نیست. باید یک مجموعه آزمون مالی و انبارداری داشته باشیم که اشتباهات محاسباتی را کشف کند.

### ۵.۱. سطوح تست

| سطح | محتوا | ابزار |
|------|-------|-------|
| Unit | منطق Money، Quantity، الگوریتم‌های هزینه | Go Test |
| Integration | تعامل ماژول‌ها با SQLite واقعی | Go Test + SQLite |
| Accounting | سناریوهای مالی کامل | Go Test |
| Inventory | سناریوهای موجودی و ارزش‌گذاری | Go Test |
| Acceptance | سناریوهای کسب‌وکار end-to-end | Go Test + Playwright |
| UI | رابط کاربری | Playwright |

### ۵.۲. آزمون‌های ضروری ویژه بارآور

| شناسه | آزمون | شرط قبولی |
|-------|-------|------------|
| ACC-001 | توازن سند حسابداری | بدهکار = بستانکار |
| ACC-002 | فروش نقدی | ثبت صحیح درآمد و صندوق |
| ACC-003 | فروش نسیه | ثبت صحیح دریافتنی |
| ACC-004 | برگشت از فروش | اصلاح صحیح درآمد و بهای تمام‌شده |
| INV-001 | ورود کالا | افزایش صحیح موجودی |
| INV-002 | خروج کالا | کاهش صحیح موجودی |
| INV-003 | موجودی منفی | ثبت کسری و بهای موقت |
| COST-001 | میانگین موزون | محاسبه صحیح پس از خرید |
| COST-002 | FIFO | مصرف صحیح لایه‌ها |
| COST-003 | تسویه کسری | تعدیل صحیح بهای تمام‌شده |
| TXN-001 | تراکنش اتمیک | rollback هنگام خطا |
| IDMP-001 | Idempotency | جلوگیری از اثر تکراری |

### ۵.۳. سناریوی تست حیاتی

این سناریو باید بدون خطا اجرا شود:

1. موجودی اولیه ۱۰ عدد
2. فروش ۱۲ عدد (موجودی منفی ۲)
3. خرید بعدی ۲۰ عدد
4. تعیین بهای واقعی دو عدد کسری
5. اصلاح ارزش‌گذاری
6. بررسی سود فروش
7. بررسی تراز دفتر کل

> اگر این سناریو درست اجرا نشود، موتور مالی و انبارداری هنوز قابل انتشار نیست.

### ۵.۴. سناریوهای تست پذیرش

| سناریو | نتیجه مورد انتظار |
|--------|-------------------|
| سند با بدهکار و بستانکار نامساوی | رد ثبت |
| ثبت دوباره یک فروش | جلوگیری از اثر مالی تکراری |
| فروش با موجودی ناکافی | ثبت با هشدار و ارزش‌گذاری موقت |
| خرید بعد از فروش منفی | تسویه کسری و تعدیل بهای تمام‌شده |
| اصلاح سند قطعی | سند معکوس و سند اصلاحی |
| ثبت در دوره بسته | رد ثبت |
| برگشت بخشی از فروش | اصلاح متناسب مبلغ و موجودی |
| اختلاف دفتر مشتریان با حساب کنترل | هشدار مغایرت |
| تغییر روش قیمت‌گذاری کالا | حفظ تاریخچه و اعمال از تاریخ اثرگذاری |

---

## ۶. بسته‌های توسعه (Epics)

برای اینکه توسعه کنترل‌شده باشد، کار را به بسته‌های اجرایی تقسیم می‌کنیم:

| بسته | خروجی | معیار پایان |
|------|-------|-------------|
| P1-A | مدل داده | ERD و Migration معتبر |
| P1-B | موتور مالی | قواعد و تست‌های حسابداری |
| P1-C | موتور موجودی | گردش و ارزش‌گذاری |
| P1-D | قراردادها | API و مرزهای ماژول |
| P1-E | نمونه فنی | اجرای دسکتاپ و وب محلی |
| P1-F | مستندات | اسناد و Runbook کامل |
| P2 | هسته اجرایی | پیاده‌سازی و تست |

> این تقسیم‌بندی مانع از آن می‌شود که قبل از مشخص شدن رفتار واقعی سیستم، حجم زیادی کد تولید کنیم.

---

## ۷. معیارهای پذیرش کد

| معیار | شرط |
|-------|-----|
| پوشش تست | حداقل ۸۰٪ برای core/accounting/costing |
| lint | بدون خطا |
| تست حسابداری | تمام سناریوهای ACC-* پاس |
| تست موجودی | تمام سناریوهای INV-* پاس |
| سناریوی فروش-منفی-خرید | صحیح |
| build | بدون خطا در ویندوز و لینوکس |
| مستندات | هماهنگ با کد |

---

*اسناد مرتبط:*
- *[ARCHITECTURE.md](../02-architecture/ARCHITECTURE.md) — معماری*
- *[SECURITY_AUDIT.md](./SECURITY_AUDIT.md) — امنیت و ممیزی*
- *[../04-runbook/DEVELOPMENT_SETUP.md](../04-runbook/DEVELOPMENT_SETUP.md) — راه‌اندازی محیط توسعه*