# گزارش عیب‌یابی و رفع ایرادات — بارآور

| فیلد | مقدار |
|------|--------|
| شناسه | DEBUG-001 |
| تاریخ | ۱۴۰۵/۰۹/۱۲ |
| وضعیت | رفع‌شده |
| دامنه | Migrationهای ۰۰۰۱ تا ۰۰۱۲ |

---

## خلاصه

در بازبینی سیستماتیک Migrationهای SQLite، **۵ عیب بحرانی و منطقی** شناسایی و رفع شد. تمام رفع‌ها با تست عملی در SQLite 3.53 تأیید شده‌اند.

| عیب | شدت | فایل‌های affected | وضعیت |
|------|------|-------------------|-------|
| BUG-001: BOOLEAN در STRICT tables | بحرانی | تمام ۱۲ Migration | رفع‌شده |
| BUG-002: Trigger stock_movements no_update | بالا | 0007 | رفع‌شده |
| BUG-003: Trigger توازن سند | بالا | 0009 | رفع‌شده |
| BUG-004: سلسله‌مراتب حساب‌ها | متوسط | 0005 | رفع‌شده |
| BUG-005: UNIQUE در business_events | بحرانی | 0002 | رفع‌شده |

---

## BUG-001: BOOLEAN در STRICT tables (بحرانی)

**تأثیر:** تمام Migrationها در زمان اجرا fail می‌شدند — هیچ جدولی ساخته نمی‌شد.

**علت:** SQLite STRICT tables فقط این نوع‌ها را می‌پذیرند: `INT`, `INTEGER`, `REAL`, `TEXT`, `BLOB`, `ANY`. نوع `BOOLEAN` پشتیبانی نمی‌شود.

**تأیید عملی:**
```
Python SQLite version: 3.53.1
Test: CREATE TABLE test (is_active BOOLEAN) STRICT
Result: FAILED: unknown datatype "BOOLEAN"
```

**رفع:** تمام `BOOLEAN` به `INTEGER` تغییر یافت (در ۷ فایل: 0001, 0002, 0003, 0004, 0005, 0008, 0010). فایل‌های 0006, 0007, 0009, 0011, 0012 اصلاً BOOLEAN نداشتند.

**فایل‌های اصلاح‌شده:** 0001, 0002, 0003, 0004, 0005, 0008, 0010

---

## BUG-002: Trigger stock_movements no_update (بالا)

**تأثیر:** Trigger فقط وقتی `id` تغییر می‌کرد abort می‌کرد — اما `id` هرگز تغییر نمی‌کند. نتیجه: تمام UPDATEها بی‌صورت از فیلتر عبور می‌کردند.

**کد قدیم (معیوب):**
```sql
WHEN NEW.id <> OLD.id THEN RAISE(ABORT, ...)
```

**تأیید عملی:**
```
UPDATE stock_movements SET qty = 999 WHERE id = 'sm-1'
Result: succeeded (BUG - should be blocked)
```

**رفع:**
```sql
CREATE TRIGGER trg_stock_movements_no_update
BEFORE UPDATE ON stock_movements FOR EACH ROW
BEGIN
    SELECT RAISE(ABORT, 'stock_movements rows are immutable');
END;
```

**تأیید پس از رفع:**
```
UPDATE blocked: OK
DELETE blocked: OK
```

**فایل اصلاح‌شده:** 0007

---

## BUG-003: Trigger توازن سند (بالا)

**تأثیر:** Trigger هیچ محافظتی ارائه نمی‌کرد. شرط `COUNT(*) = COUNT(*)` همیشه true بود، و مقایسه از فیلدهای `total_debit/total_credit` در `journal_entries` (که توسط Application تنظیم می‌شدند) انجام می‌شد، نه از `SUM(debit)` و `SUM(credit)` در `journal_lines`.

**مشکل اضافی:** Trigger بعد از INSERT هر خط اجرا می‌شد، پس در وسط ثبت (وقتی هنوز همه خطوط ثبت نشده‌اند) به‌اشتباه abort می‌کرد.

**رفع:**
- Trigger به `AFTER UPDATE OF status` تغییر یافت
- فقط وقتی `status` به `'posted'` تغییر می‌کند چک می‌کند
- مقایسه از `SUM(debit)` و `SUM(credit)` در `journal_lines` انجام می‌شود
- چک اضافی: سند بدون خطوط قطعی نشود

**تأیید پس از رفع:**
```
Unbalanced entry (100 debit, 80 credit) → blocked from posting: OK
Balanced entry (100 debit, 100 credit) → posted successfully: OK
Draft with partial lines → allowed (no premature block): OK
```

**فایل اصلاح‌شده:** 0009

---

## BUG-004: سلسله‌مراتب حساب‌ها (متوسط)

**تأثیر:** حساب `acc-4100` به‌اشتباه 'فروش کالا' نام‌گذاری شده بود (باید 'کاهنده‌های درآمد' باشد). حساب `acc-4101` با `parent_id='acc-4100'` (level 2) اما `level=2` تعریف شده بود (باید level 3 باشد).

**تضاد با سند:** `ACCOUNTING_RULES.md` بخش ۲ می‌گوید:
- ۴۱۰۰ = کاهنده‌های درآمد (contra revenue)
- ۴۱۰۰ شامل: تخفیف فروش، برگشت از فروش

**رفع:**
| قدیم | جدید |
|------|------|
| acc-4100 = 'فروش کالا' (revenue, level 2) | acc-4001 = 'فروش کالا' (revenue, level 2) — NEW |
| acc-4101 = 'برگشت از فروش' (level 2 — WRONG) | acc-4100 = 'کاهنده‌های درآمد' (contra_revenue, level 2) |
| — | acc-4101 = 'برگشت از فروش' (level 3) — FIXED |
| — | acc-4102 = 'تخفیف فروش' (level 3) — NEW |

**فایل اصلاح‌شده:** 0005

---

## BUG-005: UNIQUE در business_events (بحرانی)

**تأثیر:** `UNIQUE (source_document_id, source_document_type)` مانع از ایجاد رویداد `sale.reversed` برای سندی می‌شد که قبلاً رویداد `sale.posted` داشت. این یعنی معکوس کردن فروش غیرممکن بود!

**تأیید عملی:**
```
INSERT sale.posted for sale-001: OK
INSERT sale.reversed for sale-001: FAILED - UNIQUE constraint
```

**رفع:** `UNIQUE (source_document_id, source_document_type)` حذف شد. کنترل یکتایی از طریق `UNIQUE (idempotency_key)` انجام می‌شود که مختص هر عملیات است.

**تأیید پس از رفع:**
```
posted event for sale-001: OK
reversed event for sale-001: OK (no conflict)
```

**فایل اصلاح‌شده:** 0002

---

## تست جامع نهایی

تمام رفع‌ها در یک تست یکپارچه تأیید شدند:

```
=== Comprehensive Migration Fix Test ===

1. Migration 0001 (fixed)
   OK - tables created without BOOLEAN

2. Migration 0002 (fixed - no UNIQUE on source)
   OK - posted + reversed events for same sale allowed

3. Migration 0007 (fixed trigger)
   OK - UPDATE blocked (immutable)
   OK - DELETE blocked

4. Migration 0009 (fixed balance trigger)
   OK - unbalanced entry blocked from posting
   OK - balanced entry posted successfully

=== ALL CRITICAL BUGS FIXED ===
```

---

## نتیجه‌گیری

- **۵ عیب** شناسایی و رفع شد
- **۷ فایل Migration** به‌روزرسانی شد
- تمام رفع‌ها با **تست عملی SQLite 3.53** تأیید شدند
- Migrationها اکنون **قابل اجرا** هستند و منطق‌های محافظتی به‌درستی کار می‌کنند

---

*تاریخ بازبینی: ۱۴۰۵/۰۹/۱۲ — نسخه پس از رفع عیوب*

---

## دور دوم عیب‌یابی — شروع پیاده‌سازی P2

در اولین اجرای واقعی کد (build + migrate + test) شش ایراد شناسایی و رفع شد.
این‌ها با اجرای واقعی روی SQLite 3.45.1 (درایور modernc.org/sqlite) تأیید شده‌اند.

| عیب | شدت | فایل‌ها | وضعیت |
|------|------|---------|-------|
| BUG-006: خطای کامپایل در `money.Mul` | بحرانی | internal/core/money/money.go | رفع‌شده |
| BUG-007: دو منبع حقیقت برای دفتر Migration | بحرانی | adapters/database/sqlite/migrator.go + ۱۲ فایل Migration | رفع‌شده |
| BUG-008: `currentTimestamp` همیشه صفر | بالا | migrator.go | رفع‌شده |
| BUG-009: PRAGMA روی اتصال‌های جدید اعمال نمی‌شد | بالا | migrator.go (DSN) | رفع‌شده |
| BUG-010: نرخ موقت کسری پس از به‌روزرسانی میانگین صفر می‌شد | بالا | internal/costing/engine.go | رفع‌شده |
| BUG-011: مقدار تسویه‌شده کسری دوباره به موجودی اضافه می‌شد | بالا | internal/costing/engine.go | رفع‌شده |

### BUG-006: خطای کامپایل در `money.Mul`
مقایسه `Money` با `int64` در بررسی سرریز کامپایل نمی‌شد. رفع: مقایسه در دامنه `int64`
با متغیر واسط انجام می‌شود.

### BUG-007: دو منبع حقیقت برای دفتر Migration
هر فایل Migration خودش رکورد `schema_migrations` را با checksum جعلی
(`0001_checksum_placeholder`) درج می‌کرد و اجراکننده هم دوباره درج می‌کرد →
`UNIQUE constraint failed: schema_migrations.version`. رفع: درج رکورد فقط توسط
اجراکننده انجام می‌شود و checksum واقعی محتوا ذخیره می‌گردد؛ درج‌های داخل فایل‌های SQL
حذف شدند. اجراکننده اکنون تغییر محتوای Migration اجراشده را نیز تشخیص می‌دهد
(checksum drift detection).

### BUG-008: `currentTimestamp` همیشه صفر
تابع به‌صورت stub مقدار ۰ برمی‌گرداند؛ بنابراین `applied_at` همه Migrationها صفر
ثبت می‌شد. رفع: `time.Now().UTC().UnixMilli()`.

### BUG-009: PRAGMA روی اتصال‌های جدید
`PRAGMA foreign_keys` و `busy_timeout` فقط روی یک اتصال از pool اعمال می‌شدند.
رفع: تنظیم در DSN (`_pragma=...&_txlock=immediate`) + `SetMaxOpenConns(1)`.
نکته: `PRAGMA encoding(UTF-8)` در DSN قابل استفاده نیست، چون درایور مقدار
حاوی «-» را به‌عنوان عبارت SQL تفسیر می‌کند (`near "-": syntax error`).

### BUG-010: نرخ موقت کسری
در میانگین موزون، نرخ موقت پیش از به‌روزرسانی خوانده نمی‌شد؛ پس از خروج،
موجودی منفی و ارزش صفر می‌شد و کسری با بهای صفر ثبت می‌گردید (همان خطای
«سود غیرواقعی» که سند ACCOUNTING_RULES §7 هشدار داده است). رفع: نرخ از وضعیت
پیش از خروج محاسبه می‌شود.

### BUG-011: مقدار تسویه کسری در موجودی
هنگام ورود خرید پس از کسری، مقدار تسویه‌شده هم به موجودی اضافه می‌شد
(۱۸ عدد به‌جای ۲۰ عدد در محاسبه). رفع: مقدار کل ورود به موجودی اضافه می‌شود،
اما ارزش فقط برای بخش باقی‌مانده در انبار افزایش می‌یابد؛ بهای بخش تسویه‌شده
به تعدیل بهای فروش‌رفته می‌رود.

### نتیجه دور دوم
- `go build ./...` و `go vet ./...` بدون خطا
- `go test -race ./...` — تمام پکیج‌ها پاس (شامل سناریوی حیاتی فروش-منفی-خرید)
- `baravar migrate up` — ۱۳ Migration روی دیتابیس تازه
- `baravar health-check` — توازن دفتر کل، ۸ Trigger فعال، WAL و FK فعال

---

## دور سوم عیب‌یابی — لایه اسناد و گزارش‌ها

| عیب | شدت | فایل‌ها | وضعیت |
|------|------|---------|-------|
| BUG-012: پرداختنی/صندوق ناهماهنگ در خرید و فروش | بحرانی | internal/sales، internal/purchasing، Migration 0015 | رفع‌شده |
| BUG-013: بن‌بست گزارش موجودی با تک‌اتصال SQLite | بالا | internal/reporting/service.go | رفع‌شده |

### BUG-012: پرداختنی دائمی در خرید نقدی و صندوق بیش‌برآورد در فروش نسیه
ماتریس ثبت اولیه همیشه خرید را به پرداختنی و فروش نقدی را به صندوق می‌برد؛
نتیجه این بود که خرید نقدی یک پرداختنی حل‌نشده و فروش نسیه یک صندوق
غیرواقعی باقی می‌گذاشت (در اجرای نمایشی: پرداختنی ۲٬۶۰۰٬۰۰۰ ریال بدون هیچ
پرداختی). رفع: سه قاعده ثبت جدید در Migration 0015 —
`sale.credit_posted` (دریافتنی)، `sale.cash_received` (تبدیل دریافتنی به صندوق)
و `purchase.cash_paid` (تسویه پرداختنی از صندوق). اکنون مانده خالص پرداختنی
پس از خرید نقدی صفر است و فروش نسیه صندوق را تغییر نمی‌دهد.

### BUG-013: بن‌بست گزارش موجودی
`StockOnHand` داخل حلقه روی Cursor باز، کوئری ارزش هر کالا را اجرا می‌کرد؛
با `SetMaxOpenConns(1)` این کار بن‌بست کامل ایجاد می‌کرد (تست تا timeout hanged).
رفع: ابتدا همه ردیف‌ها خوانده و Cursor بسته می‌شود، سپس ارزش‌ها محاسبه می‌شوند.

### تأیید دور سوم
- `go test -race ./...` — ۱۰ پکیج پاس (accounting, events, money, quantity,
  costing, inventory, purchasing, reporting, sales, tests/accounting)
- `baravar migrate up` — ۱۵ Migration
- `go run ./scripts/demo` + `baravar report pnl|trial-balance|stock|low-stock`:
  سود ناخالص ۲۲۰٬۰۰۰ ریال، تراز بدهکار = بستانکار = ۴٬۷۸۰٬۰۰۰ ریال،
  ارزش انبار ۱٬۶۲۰٬۰۰۰ = مانده حساب ۱۳۰۱

---

## دور چهارم — کالا/بارکد و صندوق

| عیب | شدت | فایل‌ها | وضعیت |
|------|------|---------|-------|
| BUG-014: بازه قیمت معکوس در تاریخچه | متوسط | internal/products/service.go | رفع‌شده |
| BUG-015: نگاشت اشتباه شناسه واحد در جست‌وجوی بارکد | بالا | internal/products/service.go | رفع‌شده |

### BUG-014: بازه قیمت معکوس
ثبت قیمت جدید با زمان اعتبار قدیمی‌تر از قیمت فعلی، CHECK
`valid_until > valid_from` را نقض می‌کرد و پیام خطای خام دیتابیس به کاربر
می‌رسید. رفع: زمان اعتبار قیمت جدید با قیمت باز فعلی مقایسه و با خطای
دامنه‌ای روشن رد می‌شود.

### BUG-015: نگاشت شناسه واحد
در جست‌وجوی بارکد، شناسه ردیف `product_units` در فیلد `ProductID` اسکن
می‌شد و جست‌وجوی قیمت جاری با شناسه اشتباه انجام می‌گرفت. رفع: فیلد مستقل
`ProductUnitRowID` اضافه و اسکن اصلاح شد.

### تأیید دور چهارم
- `go test -race ./...` — ۱۲ پکیج پاس (شامل cash و products)
- `baravar migrate up` — ۱۶ Migration
- `baravar lookup 6260102345674` روی داده نمایشی: کالا، واحد و قیمت جاری

---

## دور پنجم — بستن دوره مالی

| عیب | شدت | فایل‌ها | وضعیت |
|------|------|---------|-------|
| BUG-016: وابستگی دوطرفه accounting ↔ fiscal | بالا | internal/accounting، internal/fiscal، internal/closing | رفع‌شده |
| BUG-017: صفر شدن صورت سود و زیان پس از بستن دوره | بالا | internal/reporting/service.go | رفع‌شده |

### BUG-016: چرخه وابستگی
سرویس بستن دوره هم به موتور ثبت (accounting) و هم به انواع دوره (fiscal)
نیاز داشت، در حالی که accounting خودش fiscal را import می‌کرد → import cycle.
رفع: سرویس بستن به بسته مستقل `internal/closing` منتقل شد؛ `fiscal` فقط
انواع و قواعد دوره را نگه می‌دارد و `accounting` موتور ثبت است.

### BUG-017: صفر شدن سود و زیان پس از بستن
سند اختتامیه حساب‌های درآمد/هزینه را صفر می‌کند؛ چون گزارش سود و زیان همه
اسناد قطعی را جمع می‌زد، بعد از بستن دوره نتیجه صفر نمایش داده می‌شد.
رفع: اسناد با `source_event_type = 'fiscal_period.closed'` از صورت سود و زیان
حذف می‌شوند (تراز آزمایشی همچنان شامل آن‌هاست).

### تأیید دور پنجم
- `go test -race ./...` — ۱۳ پکیج پاس (شامل closing)
- `baravar migrate up` — ۱۷ Migration
- `baravar period close --id fp-demo-1405` روی داده نمایشی: سند اختتامیه صادر،
  نتیجه دوره ۲۲۰٬۰۰۰ ریال، حساب‌های ۴۰۰۱ و ۵۰۰۱ صفر، ۳۰۰۲ بستانکار ۲۲۰٬۰۰۰،
  تراز ۵٬۹۸۰٬۰۰۰ = ۵٬۹۸۰٬۰۰۰

---

## دور ششم — پیش‌نویس سند و مهاجرت بازسازی جدول

| عیب | شدت | فایل‌ها | وضعیت |
|------|------|---------|-------|
| BUG-018: از دست رفتن کلید ایدمپوتنسی در بازآرایی فروش | بالا | internal/sales/service.go | رفع‌شده |
| محدودیت: Migration تراکنشی برای بازسازی جدول | بالا | adapters/database/sqlite/migrator.go | قابلیت اضافه شد |

### BUG-018: کلید ایدمپوتنسی
در جداسازی «پیش‌نویس» از «قطعی‌سازی»، کلید ایدمپوتنسی ورودی نادیده گرفته
می‌شد و هر فراخوانی کلید تازه می‌ساخت؛ نتیجه: ثبت دوباره همان عملیات با کلید
خارجی، به‌جای خطای تعارض، سند دوم می‌ساخت. رفع: کلید از درخواست به لایه
قطعی‌سازی منتقل می‌شود و تکرار آن خطای تعارض می‌دهد (بدون اثر مالی دوم).

### محدودیت: Migration تراکنشی
بازسازی جدول در SQLite (برای nullable کردن `business_event_id`) به
`PRAGMA foreign_keys=OFF` نیاز دارد که داخل تراکنش بی‌اثر است. اجراکننده
Migration حالا دستور `-- migrate:no-transaction` را می‌شناسد و آن فایل را
بدون پوشش تراکنش خودش اجرا می‌کند؛ اتمیک بودن با `BEGIN/COMMIT` داخل فایل
تأمین می‌شود و `PRAGMA foreign_key_check` پس از اجرا خالی بود.

### تأیید دور ششم
- `go test -race ./...` — ۱۳ پکیج پاس (شامل DRAFT-001..004)
- `baravar migrate up` — ۱۸ Migration؛ `PRAGMA foreign_key_check` بدون خطا
- پیش‌نویس: بدون گردش انبار، بدون سند دفتر کل، بدون رویداد کسب‌وکار
- قطعی‌سازی پیش‌نویس: خروج انبار، بهای تمام‌شده، درآمد و تراز دفتر کل

---

## دور هفتم — بازبینی کامل مراحل قبلی

بازبینی سیستماتیک تمام ماژول‌های P2 (build، vet، gofmt، پوشش تست، و آزمون‌های
یکپارچگی مالی) انجام شد. دو ایراد مالی واقعی و دو نقص عملیاتی یافت شد.

| عیب | شدت | فایل‌ها | وضعیت |
|------|------|---------|-------|
| BUG-019: بستن دوباره دوره پس از بازگشایی شکست می‌خورد | بحرانی | internal/closing/service.go | رفع‌شده |
| BUG-020: برگشت فروش نسیه صندوق را کاهش می‌داد | بحرانی | internal/sales/service.go، Migration 0019 | رفع‌شده |
| BUG-021: بازسازی Projection موجودی ردیف‌های گم‌شده را نمی‌ساخت | متوسط | internal/inventory/service.go | رفع‌شده |
| BUG-022: مانده صندوق قابل بازسازی و کنترل نبود | متوسط | internal/cash/service.go، cmd/baravar | رفع‌شده |

### BUG-019: بستن دوباره دوره
کلید ایدمپوتنسی سند اختتامیه فقط شناسه دوره بود؛ در چرخه «بستن → بازگشایی →
ثبت جدید → بستن دوباره» محتوای سند تغییر می‌کرد و سیستم خطای تعارض می‌داد،
یعنی عملاً دوره بازگشایی‌شده دوباره بسته نمی‌شد. رفع: کلید شامل شماره چرخه
است (`fiscal_period.closed:<period>:<cycle>`) و هر چرخه سند اختتامیه مستقل دارد.

### BUG-020: برگشت فروش نسیه
برگشت همیشه با قاعده `sale.returned` (بدهکار برگشت از فروش / بستانکار صندوق)
ثبت می‌شد؛ برای فروش نسیه این کار صندوق را بی‌دلیل کاهش می‌داد و مطالبه مشتری
باز می‌ماند. رفع: قاعده جدید `sale.returned_credit` (بستانکار دریافتنی) و
`customer.credit_balance` برای مازاد برگشت بیش از مانده مطالبه؛ مانده
`receivables` نیز متناسب کاهش می‌یابد.

### BUG-021 و BUG-022: بازسازی Projectionها
`RebuildBalances` موجودی فقط ردیف‌های موجود را به‌روز می‌کرد (ردیف گم‌شده
ساخته نمی‌شد) و مانده صندوق هیچ مسیر بازسازی/کنترل نداشت. هر دو اصلاح شد و
`health-check` اکنون مغایرت مانده صندوق و ارزش‌گذاری‌های معلق را گزارش می‌کند.

### نتیجه بازبینی
- `go build ./...`، `go vet ./...`، `gofmt -l .` — تمیز
- `go test -race ./...` — ۱۴ پکیج پاس (شامل مجموعه جدید `tests/review`)
- پوشش تست: accounting 56%، cash 73%، closing 70%، costing 64%، inventory 73%،
  products 71%، purchasing 71%، reporting 73%، sales 75%
- `baravar migrate up` — ۱۹ Migration؛ `health-check` بدون مغایرت
- آزمون‌های بازبینی: تراز هر سند، تراز کل، بازسازی Projection موجودی و صندوق،
  بستن دوباره دوره، برگشت فروش نسیه

---

## دور هشتم — پیش‌نویس سند خرید

پس از بازبینی دور هفتم، چرخه پیش‌نویس سند خرید هم‌ساخت با فروش پیاده شد.

- `CreateDraft` فقط سربرگ و اقلام را با Snapshot ذخیره می‌کند
  (`invoice_status='draft'`، `receipt_status='pending'`، `received_quantity=0`،
  بدون رویداد کسب‌وکار).
- `PostDraft` اثرات را در یک تراکنش اعمال می‌کند: ورود انبار، لایه بهای
  تمام‌شده و تسویه کسری‌های قبلی، سند خرید، پرداخت هم‌زمان، تعدیل ارزش‌گذاری
  و پرداختنی؛ سپس وضعیت به `posted/received` می‌رود.
- `DeleteDraft` فقط برای پیش‌نویس مجاز است.
- تست‌ها: PURD-001..004.

### تأیید
- `go test -race ./...` — ۱۴ پکیج پاس
- `baravar migrate up` — ۱۹ Migration؛ health-check بدون مغایرت
