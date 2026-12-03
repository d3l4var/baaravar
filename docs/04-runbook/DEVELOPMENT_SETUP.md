# Runbook: راه‌اندازی محیط توسعه — بارآور

| فیلد | مقدار |
|------|--------|
| شناسه سند | DOC-D-001 |
| نسخه | 1.0 |
| تاریخ | ۱۴۰۵/۰۹/۱۲ |
| وضعیت | پیش‌نویس |
| مخاطب | توسعه‌دهنده |

---

## ۱. پیش‌نیازهای سیستم

### ۱.۱. سیستم‌عامل

| سیستم‌عامل | نسخه موردنیاز |
|-------------|----------------|
| Windows | 10 یا 11 (64-bit) |
| Linux | Ubuntu 20.04+ یا معادل |

### ۱.۲. سخت‌افزار حداقل

| منبع | حداقل | توصیه‌شده |
|------|-------|-----------|
| RAM | ۲ گیگابایت | ۴ گیگابایت |
| دیسک | ۵۰۰ مگابایت | ۲ گیگابایت |
| CPU | دو هسته | چهار هسته |

---

## ۲. نصب ابزارهای توسعه

### ۲.۱. Go

- نسخه موردنیاز: Go 1.22 یا بالاتر
- نصب از: https://go.dev/dl/
- بررسی: `go version`

### ۲.۲. Node.js و npm

- نسخه موردنیاز: Node.js 20 LTS یا بالاتر
- نصب از: https://nodejs.org/
- بررسی: `node --version` و `npm --version`

### ۲.۳. Wails

- نصب: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- بررسی: `wails version`
- مستندات: https://wails.io/

> **نکته:** Wails نیازمند وابستگی‌های سیستم‌عامل است (CGo و WebKit). راهنمای نصب رسمی Wails را برای سیستم‌عامل خود مطالعه کنید.

### ۲.۴. SQLite

- نسخه موردنیاز: 3.37 یا بالاتر (پشتیبانی STRICT tables)
- معمولاً با کتابخانه Go (modernc.org/sqlite یا mattn/go-sqlite3) همراه است
- بررسی نسخه: در صورت نیاز `sqlite3 --version`

### ۲.۵. ابزارهای کمکی

| ابزار | کاربرد |
|-------|--------|
| git | کنترل نسخه |
| make | اتوماسیون build |
| docker (اختیاری) | محیط ایزوله |
| gh | GitHub CLI |

---

## ۳. کلون مخزن و راه‌اندازی

### ۳.۱. کلون مخزن

```bash
git clone https://github.com/d3l4var/baaravar.git
cd baaravar
```

### ۳.۲. ساختار پروژه

```
baravar/
├── cmd/baravar/         # نقطه ورود
├── internal/            # ماژول‌های داخلی
├── adapters/            # آداپتورها (SQLite, Barcode, ...)
├── api/                 # API handlers
├── frontend/            # React frontend
├── migrations/          # SQL migrations
├── tests/               # تست‌ها
├── docs/                # مستندات
├── scripts/             # اسکریپت‌ها
├── go.mod
├── Makefile
└── README.md
```

### ۳.۳. نصب وابستگی‌های Go

```bash
go mod download
```

### ۳.۴. نصب وابستگی‌های Frontend

```bash
cd frontend
npm install --registry=https://registry.npmmirror.com   # از ایران registry.npmjs.org کند/مسدود است
npm run build                                            # tsc --noEmit + vite build → dist/
cd ..
```

> خروجی ساخت در `frontend/dist` قرار می‌گیرد و سرور Go آن را سرو می‌کند:
> `baravar serve --port 8080 --web frontend/dist`
> در حالت توسعه، `npm run dev` روی پورت ۵۱۷۳ اجرا می‌شود و `/api` را به
> `127.0.0.1:8080` پروکسی می‌کند.

---

## ۴. اجرای برنامه در محیط توسعه

### ۴.۱. اجرای بک‌اند (Go)

```bash
go run cmd/baravar/main.go
```

### ۴.۲. اجرای فرانت‌اند (React)

```bash
cd frontend
npm run dev
```

### ۴.۳. اجرای کامل با Wails

```bash
wails dev
```

> این دستور همزمان بک‌اند Go و فرانت‌اند React را اجرا می‌کند و پنجره دسکتاپ را نمایش می‌دهد.

---

## ۵. تنظیمات محیط توسعه

### ۵.۱. متغیرهای محیطی

| متغیر | مقدار پیش‌فرض | توضیح |
|-------|---------------|-------|
| BARAVAR_DB_PATH | ./data/baravar.db | مسیر فایل دیتابیس |
| BARAVAR_LOG_LEVEL | info | سطح لاگ |
| BARAVAR_PORT | 8080 | پورت API محلی |
| BARAVAR_ENV | development | محیط اجرا |

### ۵.۲. فایل تنظیمات

فایل `baravar.config.json` در پوشه اجرا:

```json
{
  "database": {
    "path": "./data/baravar.db",
    "wal_mode": true,
    "busy_timeout": 5000
  },
  "logging": {
    "level": "info",
    "file": "./logs/baravar.log"
  },
  "backup": {
    "auto_enabled": true,
    "interval_hours": 24,
    "max_versions": 7
  }
}
```

---

## ۶. Migration پایگاه داده

### ۶.۱. اجرای Migration

```bash
go run cmd/baravar/main.go migrate up
```

### ۶.۲. بررسی وضعیت Migration

```bash
go run cmd/baravar/main.go migrate status
```

### ۶.۳. بازگردانی Migration

```bash
go run cmd/baravar/main.go migrate down --steps=1
```

### ۶.۴. ترتیب Migrationها

| Migration | موضوع |
|-----------|-------|
| 0001 | تنظیمات، واحدها، دوره مالی |
| 0002 | رویدادهای تجاری و Idempotency |
| 0003 | کالا، دسته‌بندی، واحد و بارکد |
| 0004 | اشخاص و نقش‌ها |
| 0005 | حساب‌ها و ساختار کدینگ |
| 0006 | اسناد خرید و فروش |
| 0007 | انبار و گردش موجودی |
| 0008 | ارزش‌گذاری و بهای تمام‌شده |
| 0009 | دفتر کل و ثبت‌های حسابداری |
| 0010 | صندوق، بانک، دریافت و پرداخت |
| 0011 | تخصیص تسویه و برگشت‌ها |
| 0012 | Audit، گزارش و Projectionها |

---

## ۷. اجرای تست‌ها

### ۷.۱. تست واحد و یکپارچگی

```bash
go test ./...
```

### ۷.۲. تست حسابداری

```bash
go test ./tests/accounting/...
```

### ۷.۳. تست موجودی

```bash
go test ./tests/inventory/...
```

### ۷.۴. تست پذیرش (Acceptance)

```bash
go test ./tests/acceptance/...
```

### ۷.۵. تست UI (Playwright)

```bash
cd frontend
npx playwright test
```

### ۷.۶. اجرای سناریوی حیاتی فروش-منفی-خرید

```bash
go test ./tests/accounting/ -run TestNegativeInventoryScenario
```

---

## ۸. ابزارهای کمکی توسعه

### ۸.۱. بررسی کد (Lint)

```bash
go vet ./...
golangci-lint run
```

### ۸.۲. فرمت کد

```bash
gofmt -w .
go mod tidy
```

### ۸.۳. بررسی پوشش تست

```bash
go test -cover ./...
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

---

## ۹. عیب‌یابی رایج در محیط توسعه

| مشکل | راه‌حل |
|------|--------|
| خطای CGo در Wails | نصب ابزار build سیستم‌عامل (gcc در لینوکس، Build Tools در ویندوز) |
| خطای WebKit در لینوکس | `sudo apt install libgtk-3-dev libwebkit2gtk-4.0-dev` |
| خطای ports in use | تغییر BARAVAR_PORT یا بستن فرآیند اشغال‌کننده |
| خطای Migration | بررسی فایل SQL و وابستگی Foreign Key |
| کندی در اجرای تست | استفاده از `-short` یا کاهش داده تست |

---

*اسناد مرتبط:*
- *[BUILD_MIGRATION_BACKUP.md](./BUILD_MIGRATION_BACKUP.md) — ساخت نسخه، Migration و پشتیبان‌گیری*
- *[../03-engineering/REPOSITORY_STRUCTURE.md](../03-engineering/REPOSITORY_STRUCTURE.md) — ساختار مخزن*