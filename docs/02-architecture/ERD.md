# سند ERD و مدل داده — بارآور

| فیلد | مقدار |
|------|--------|
| شناسه سند | DOC-B-002 |
| نسخه | 1.0 |
| تاریخ | ۱۴۰۵/۰۹/۱۲ |
| وضعیت | طراحی تفصیلی |
| مرحله | P1 — طراحی پایگاه داده |

---

## ۱. معماری داده

مدل داده بارآور به هفت حوزه تقسیم می‌شود:

1. اطلاعات پایه و کالا
2. موجودی و گردش انبار
3. خرید و فروش
4. طرف حساب‌ها
5. حسابداری
6. صندوق و بانک
7. تنظیمات، ممیزی و پشتیبان‌گیری

> **اصلاح معماری مهم:** در نسخه قبلی، بعضی جداول مانده و گردش به‌صورت هم‌زمان پیشنهاد شده بودند، بدون اینکه مرجع قطعی هرکدام کاملاً مشخص باشد. در طراحی فیزیکی این ابهام برطرف شده است: `stock_movements` مرجع اصلی تاریخچه موجودی است و `stock_balances` فقط یک نمای محاسباتی برای دسترسی سریع است و باید قابلیت بازسازی از گردش‌ها را داشته باشد.

---

## ۲. تفکیک مالکیت داده بین ماژول‌ها

| ماژول | جداول تحت مالکیت |
|-------|-------------------|
| Products | products، categories، units، product_units، product_barcodes، product_prices، product_cost_policies |
| Inventory | stock_documents، stock_movements، stock_balances، stock_adjustments، stock_locations |
| Costing | cost_layers، cost_allocations، pending_valuations، cost_revaluations، negative_stock_shortfalls، shortfall_settlements |
| Sales | sales، sale_items، sale_payments، sales_returns، sales_return_items |
| Purchasing | purchases، purchase_items، purchase_payments، purchase_returns، purchase_return_items |
| Contacts | contacts، contact_roles، receivables، payables، receivable_allocations، payable_allocations، contact_credit_limits |
| Accounting | accounts، account_versions، accounting_dimensions، posting_rules، posting_rule_lines، accounting_event_types، journal_entries، journal_lines، opening_balances |
| Cash | cash_accounts، cash_transactions، cash_transaction_allocations، bank_accounts، bank_statement_imports، bank_reconciliations |
| Fiscal | fiscal_periods، fiscal_period_status |
| Audit | audit_logs، document_revisions، document_sequences |
| System | settings، business_events، operation_idempotency، operation_attempt_logs، backups، extension_registry |
| Notifications | low_stock_alerts، notification_settings |
| Extensions | extension_registry، extension_configs |

> **اصلاح مالکیت (REV-001):** `fiscal_periods` منحصراً تحت مالکیت ماژول `Fiscal` است. ماژول `Accounting` فقط از طریق قرارداد به آن دسترسی read-only دارد.

### جداول دفترهای فرعی (Projection از دفتر کل)

| ماژول | جداول دفتر فرعی | منبع تولید |
|-------|-----------------|------------|
| Contacts | contact_ledger_entries | استخراج از journal_lines + receivable_allocations/payable_allocations |
| Inventory | inventory_ledger_entries | استخراج از stock_movements + cost_allocations |
| Cash | cash_ledger_entries | استخراج از journal_lines متصل به cash_accounts |

> **قاعده حیاتی (REV-002):** دفترهای فرعی مرجع مستقل از دفتر کل نیستند؛ بلکه Projection هستند. اگر جدول دفتر فرعی با دفتر کل مغایرت پیدا کند، دفتر کل مرجع قطعی است. این کار از ایجاد «دفتر حسابداری دوم با منطق مستقل» جلوگیری می‌کند.

---

## ۳. ERD سطح کلان

```mermaid
erDiagram
    PRODUCTS ||--o{ PRODUCT_UNITS : has
    PRODUCTS ||--o{ PRODUCT_BARCODES : has
    PRODUCTS ||--o{ PRODUCT_PRICES : has
    PRODUCTS ||--o{ SALES_ITEMS : sold_in
    PRODUCTS ||--o{ PURCHASE_ITEMS : bought_in
    CATEGORIES ||--o{ PRODUCTS : categorizes
    UNITS ||--o{ PRODUCT_UNITS : used_in

    SALES ||--o{ SALES_ITEMS : contains
    SALES ||--o{ SALES_PAYMENTS : paid_by
    SALES ||--o{ SALES_RETURNS : returned_by

    PURCHASES ||--o{ PURCHASE_ITEMS : contains
    PURCHASES ||--o{ PURCHASE_PAYMENTS : paid_by
    PURCHASES ||--o{ PURCHASE_RETURNS : returned_by

    STOCK_DOCUMENTS ||--o{ STOCK_MOVEMENTS : records
    PRODUCTS ||--o{ STOCK_MOVEMENTS : affected_by

    PRODUCTS ||--o{ COST_LAYERS : valued_by
    COST_LAYERS ||--o{ COST_ALLOCATIONS : allocated_to

    CONTACTS ||--o{ RECEIVABLES : owes
    CONTACTS ||--o{ PAYABLES : owed_by
    RECEIVABLES ||--o{ RECEIVABLE_ALLOCATIONS : settled_by
    PAYABLES ||--o{ PAYABLE_ALLOCATIONS : settled_by
    CASH_TRANSACTIONS ||--o{ RECEIVABLE_ALLOCATIONS : funds
    CASH_TRANSACTIONS ||--o{ PAYABLE_ALLOCATIONS : funds

    ACCOUNTS ||--o{ JOURNAL_LINES : posted_to
    JOURNAL_ENTRIES ||--o{ JOURNAL_LINES : contains
    FISCAL_PERIODS ||--o{ JOURNAL_ENTRIES : within
    POSTING_RULES ||--o{ POSTING_RULE_LINES : contains
    ACCOUNTING_EVENT_TYPES ||--o{ POSTING_RULES : maps_to

    BUSINESS_EVENTS ||--o{ SALES : triggers
    BUSINESS_EVENTS ||--o{ PURCHASES : triggers
    BUSINESS_EVENTS ||--o{ STOCK_DOCUMENTS : triggers
    BUSINESS_EVENTS ||--o{ JOURNAL_ENTRIES : triggers
    BUSINESS_EVENTS ||--o{ CASH_TRANSACTIONS : triggers
```

> **یادداشت (REV-013):** `stock_balances` یک Projection است، نه جدول با رابطه FK به `stock_movements`. این جدول فقط یک نمای محاسباتی برای سرعت است و باید قابل بازسازی از `stock_movements` باشد. به همین دلیل در نمودار ERD رابطه مستقیم نمایش داده نمی‌شود.

---

## ۴. اصلاح مهم در مدل داده

**کالا و شخص به‌عنوان حساب تفصیلی مستقل در دفتر کل ایجاد نمی‌شوند.** این کار تعداد حساب‌ها را بی‌رویه افزایش می‌دهد. بهتر است حساب معین کنترل داشته باشیم و جزئیات کالا، مشتری، تأمین‌کننده و انبار در **ابعاد تحلیلی** و **دفترهای فرعی** نگهداری شوند.

| موجودیت | محل نگهداری جزئیات |
|---------|---------------------|
| کالا | دفتر فرعی موجودی + بُعد تحلیلی کالا |
| مشتری | دفتر فرعی اشخاص + بُعد تحلیلی شخص |
| تأمین‌کننده | دفتر فرعی اشخاص + بُعد تحلیلی شخص |
| انبار | دفتر فرعی موجودی |

---

## ۵. جداول پایه و مسئولیت آن‌ها

### ۵.۱. اطلاعات کالا

| جدول | وظیفه | فیلدهای کلیدی |
|------|-------|----------------|
| products | مشخصات اصلی کالا | id, sku, name, category_id, base_unit_id, cost_method |
| categories | دسته‌بندی درختی | id, name, parent_id |
| units | واحدهای عمومی (عدد، کیلوگرم، لیتر) | id, name, precision |
| product_units | واحدهای مجاز هر کالا و ضریب تبدیل | product_id, unit_id, factor_numerator, factor_denominator |
| product_barcodes | بارکدهای کالا و واحد بسته‌بندی | product_id, barcode, unit_id |
| product_prices | تاریخچه قیمت خرید و فروش | product_id, price_type, amount, effective_from |
| product_cost_policies | روش بهای تمام‌شده کالا | product_id, cost_method, effective_from |

> **قرارداد مقدار کالا:** برای کالاهای اعشاری، مقدار نباید با REAL ذخیره شود. از INTEGER با مقیاس مشخص استفاده می‌شود.

### ۵.۲. فروش و خرید

| جدول | وظیفه |
|------|-------|
| sales | سربرگ فاکتور فروش |
| sale_items | اقلام فاکتور (با Snapshot قیمت و مشخصات کالا) |
| sale_payments | پرداخت‌های مرتبط با فروش |
| sales_returns | سربرگ برگشت از فروش |
| sales_return_items | اقلام برگشتی فروش |
| purchases | سربرگ فاکتور خرید |
| purchase_items | اقلام خرید |
| purchase_payments | پرداخت‌های خرید |
| purchase_returns | سربرگ برگشت از خرید |
| purchase_return_items | اقلام برگشتی خرید |

> **چرا Snapshot لازم است؟** فاکتور باید اطلاعات تاریخی قیمت و مشخصات کالا را نگهداری کند. تغییر نام یا قیمت فعلی کالا نباید فاکتورهای قبلی را تغییر دهد.

### ۵.۳. انبار

| جدول | مسئولیت |
|------|---------|
| stock_documents | سند ورود، خروج، انتقال یا اصلاح |
| stock_movements | گردش تغییرناپذیر موجودی (مرجع اصلی) |
| stock_balances | مانده سریع و قابل بازسازی (نمای محاسباتی) |
| stock_adjustments | اصلاح موجودی با علت |
| stock_locations | محل نگهداری (حتی اگر نسخه اول فقط یک انبار داشته باشد) |

> **stock_movements** مرجع اصلی تاریخچه موجودی است. **stock_balances** فقط یک نمای محاسباتی برای دسترسی سریع است و باید قابلیت بازسازی از گردش‌ها را داشته باشد.

### ۵.۴. حسابداری و ثبت خودکار (REV-009، REV-010)

| جدول | وظیفه | فیلدهای کلیدی |
|------|-------|----------------|
| accounting_event_types | کاتالوگ انواع رویداد حسابداری | event_type_code, description, posting_rule_version |
| posting_rules | قواعد ثبت نسخه‌گذاری‌شده | event_type_code, debit_account, credit_account, version, effective_from |
| posting_rule_lines | اقلام ثبت برای هر رویداد | posting_rule_id, line_order, account_code, debit/credit, dimension_type |
| accounting_dimensions | ابعاد تحلیلی (کالا، شخص، انبار) | dimension_type, dimension_id, dimension_code |
| journal_entries | سربرگ سند دفتر کل | id, business_event_id, fiscal_period_id, document_no, status |
| journal_lines | اقلام بدهکار/بستانکار | journal_entry_id, account_id, debit, credit, dimension_ref |
| opening_balances | مانده‌های افتتاحیه | account_id, debit, credit, product_id, contact_id |

> **کاتالوگ انواع رویداد:** `sale.posted`، `sale.reversed`، `purchase.posted`، `purchase.received`، `purchase.returned`، `stock.adjusted`، `cash.received`، `cash.paid`، `inventory.revalued`، `fiscal_period.closed`

### ۵.۵. صندوق، بانک و کارت‌خوان (REV-004)

| جدول | وظیفه | فیلدهای کلیدی |
|------|-------|----------------|
| cash_accounts | صندوق، کارت‌خوان یا حساب بانکی | id, account_type (cash/pos/bank), linked_account_id, name |
| cash_transactions | گردش دریافت، پرداخت و انتقال | id, cash_account_id, transaction_type, amount, business_event_id, status |
| cash_transaction_allocations | تخصیص به فاکتور یا بدهی | cash_transaction_id, document_id, allocated_amount |
| bank_accounts | حساب‌های بانکی | id, bank_name, account_number, linked_account_id |
| bank_statement_imports | اطلاعات واردشده از صورت‌حساب | id, bank_account_id, import_date, records_json |
| bank_reconciliations | مغایرت‌گیری بانکی | id, bank_account_id, period, matched, unmatched |

> **مدل کارت‌خوان:** کارت‌خوان به‌عنوان حساب واسط تسویه عمل می‌کند. فروش از کارت‌خوان ابتدا به «وجوه در راه کارت‌خوان» ثبت می‌شود و پس از تسویه بانک، به حساب بانکی منتقل می‌گردد.

### ۵.۶. شماره‌گذاری و تاریخچه اصلاحات (REV-005)

| جدول | وظیفه | فیلدهای کلیدی |
|------|-------|----------------|
| document_sequences | شماره‌گذاری یکتا در دوره | document_type, fiscal_period_id, last_number |
| document_revisions | تاریخچه اصلاحات اسناد | document_id, revision_sequence, revision_type, reason, timestamp |

**الگوی شماره‌گذاری پیشنهادی:**

| نوع سند | الگو | نمونه |
|---------|------|-------|
| فروش | S-{سال}-{دنباله} | S-1405-000001 |
| خرید | P-{سال}-{دنباله} | P-1405-000001 |
| دریافت | R-{سال}-{دنباله} | R-1405-000001 |
| پرداخت | PAY-{سال}-{دنباله} | PAY-1405-000001 |

> شماره‌گذاری باید قابل تنظیم باشد و از ایجاد شماره تکراری در ثبت هم‌زمان جلوگیری کند.

### ۵.۷. مدل تخصیص تسویه (REV-003)

| جدول | وظیفه | محدودیت‌ها |
|------|-------|------------|
| receivable_allocations | تخصیص دریافت به مطالبات | مبلغ ≥ ۰، مجموع ≤ مبلغ دریافت، مجموع ≤ مانده مطالبه |
| payable_allocations | تخصیص پرداخت به بدهی‌ها | مبلغ ≥ ۰، مجموع ≤ مبلغ پرداخت، مجموع ≤ مانده بدهی |

> **پرداخت ترکیبی:** یک فاکتور می‌تواند چند دریافت داشته باشد و هر دریافت نیز می‌تواند به چند فاکتور تخصیص پیدا کند. این رابطه چندبه‌چند با جدول تخصیص پیاده‌سازی می‌شود.

### ۵.۸. Idempotency و لاگ تلاش‌ها (REV-010)

| جدول | وظیفه |
|------|-------|
| operation_idempotency | کلید یکتایی + Hash محتوای درخواست برای جلوگیری از اثر تکراری |
| operation_attempt_logs | لاگ تلاش‌های ناموفق (نه رویداد ناقص) |

> **قاعده حیاتی:** وضعیت `processing` نباید به‌عنوان وضعیت پایدار در دیتابیس باقی بماند. ایجاد رویداد، اعمال اثرات و قطعی‌سازی در یک تراکنش انجام می‌شوند. اگر شکست بخورد، تراکنش Rollback می‌شود و رویداد ناقص باقی نمی‌ماند.

---

## ۶. مدل دقیق‌تر رویدادهای مالی و انبار

یکی از مهم‌ترین تصمیم‌های معماری این است که **هر عملیات تجاری یک هویت مرکزی داشته باشد**. ثبت فروش می‌تواند هم‌زمان اثر بگذارد بر: فروش، موجودی، بهای تمام‌شده و دفتر کل.

### جدول business_events (هسته رویدادهای کسب‌وکار)

| فیلد | توضیح |
|------|-------|
| id | UUID یکتا |
| event_type | نوع رویداد (sale, purchase, stock_in, stock_out, return, payment, ...) |
| source_document_id | شناسه سند منبع |
| source_document_type | نوع سند منبع |
| occurred_at | زمان وقوع (UTC ms) |
| financial_date | تاریخ مالی (ISO-8601) |
| fiscal_period_id | دوره مالی مرتبط |
| idempotency_key | کلید یکتایی برای جلوگیری از اثر تکراری |
| status | وضعیت پردازش |

> **چرا Idempotency ضروری است؟** هر رویداد عملیاتی فقط یک بار اجازه ایجاد اثر حسابداری دارد. این کار از ثبت تکراری اثر مالی جلوگیری می‌کند.

### چرخه قطعی‌سازی فروش

```mermaid
stateDiagram-v2
    [*] --> Draft: ایجاد پیش‌نویس
    Draft --> Posted: قطعی کردن
    Posted --> Reversed: سند معکوس
    Posted --> Revised: سند اصلاحی
    Revised --> [*]
    Reversed --> [*]
```

---

## ۷. مدل ارزش‌گذاری کالا

هر کالا باید بتواند یکی از دو روش را انتخاب کند:

| روش | توضیح | مناسب برای |
|------|-------|------------|
| Moving Weighted Average | با هر خرید، میانگین بهای موجودی مجدداً محاسبه می‌شود | کالاهای پرگردش (شوینده، نوشیدنی) |
| FIFO | بهای خروج کالا بر اساس قدیمی‌ترین لایه‌های خرید | کالاهای تاریخ‌دار، کنترل دقیق لایه‌ها |

### قواعد تغییر روش

- روش در سطح کالا تعیین می‌شود
- تغییر روش برای کالایی که گردش مالی دارد، نباید تاریخچه را بازنویس کند
- تغییر روش باید با تاریخ اثرگذاری و ثبت رویداد تغییر انجام شود
- در صورت تغییر، مانده موجودی و ارزش آن باید با روش جدید تعیین تکلیف شود
- تغییر روش فقط از ابتدای یک دوره مشخص و پس از انجام سند انتقال ارزش‌گذاری مجاز است

### نکته حساس درباره موجودی منفی و FIFO

برای خروجی که از موجودی واقعی بیشتر است:
- بخش موجود از لایه‌های واقعی مصرف می‌شود
- بخش کسری به‌عنوان `negative_stock_shortfalls` ثبت می‌شود
- ورود بعدی ابتدا کسری‌های قبلی را پوشش می‌دهد
- اختلاف بهای موقت و واقعی به بهای تمام‌شده تعدیل می‌شود

---

## ۸. قواعد Schema در SQLite

### ۸.۱. کلیدها و محدودیت‌ها

| قاعده | محل کنترل |
|-------|-----------|
| بارکد یکتا | UNIQUE |
| کد کالا (SKU) یکتا | UNIQUE |
| ضریب تبدیل مثبت | CHECK |
| مبلغ غیرمنفی | CHECK |
| مقدار صحیح و مقیاس‌دار | INTEGER |
| کلید خارجی معتبر | FOREIGN KEY |
| شماره سند یکتا در دوره | UNIQUE |
| جمع بدهکار = بستانکار | CHECK در سطح سند |

### ۸.۲. کنترل توازن سند

در دفتر کل، `journal_lines` باید مرجع رسمی مانده حساب‌ها باشد. کنترل توازن سند باید در سطح دیتابیس اعمال شود:

- جمع مبالغ بدهکار باید برابر با جمع مبالغ بستانکار باشد
- سند نامتوازن رد ثبت می‌شود
- این کنترل می‌تواند با Trigger یا در لایه Application انجام شود

### ۸.۳. قواعد تغییرناپذیر

- اسناد قطعی حذف فیزیکی نمی‌شوند
- اسناد قطعی ویرایش مستقیم نمی‌شوند
- اصلاح با سند معکوس + سند اصلاحی انجام می‌شود
- شناسه سند در تمام گردش‌های مرتبط ثابت می‌ماند

---

## ۹. ایندکس‌های ضروری

| ایندکس | هدف |
|--------|-----|
| products(sku) | جست‌وجوی سریع کالا |
| product_barcodes(barcode) | جست‌وجوی سریع بارکد |
| stock_movements(product_id, occurred_at, sequence_no) | بازسازی موجودی با ترتیب قطعی (REV-015) |
| journal_lines(account_id, journal_entry_id) | گزارش مانده حساب |
| business_events(source_document_id) | ردیابی رویداد |
| sale_items(sale_id) | دسترسی به اقلام فاکتور |
| receivables(contact_id) | مانده مشتری |

---

## ۱۰. سیاست تراکنش و هم‌زمانی

| قاعده | توضیح |
|-------|-------|
| تراکنش اتمیک | تمام عملیات مرتبط (انبار + فروش + حسابداری) در یک تراکنش |
| BEGIN IMMEDIATE | برای جلوگیری از بن‌بست در نوشتن |
| busy_timeout | ۵ ثانیه |
| WAL Mode | اجازه خواندن هم‌زمان با نوشتن |
| foreign_keys = ON | اعمال یکپارچگی ارجاعی |

---

## ۱۱. ترتیب Migrationها

ترتیب Migration باید از وابستگی واقعی جداول پیروی کند، نه صرفاً از دسته‌بندی ماژول‌ها:

| Migration | موضوع |
|-----------|-------|
| 0001 | تنظیمات، واحدها، دوره مالی |
| 0002 | رویدادهای تجاری، Idempotency و لاگ تلاش‌ها |
| 0003 | کالا، دسته‌بندی، واحد، بارکد و قیمت |
| 0004 | اشخاص، نقش‌ها و سقف اعتبار |
| 0005 | حساب‌ها، کدینگ، ابعاد تحلیلی و قواعد ثبت |
| 0006 | اسناد خرید و فروش (با Snapshot) |
| 0007 | انبار، گردش موجودی و محل‌ها |
| 0008 | ارزش‌گذاری، لایه‌های هزینه و کسری |
| 0009 | دفتر کل، اسناد حسابداری و مانده افتتاحیه |
| 0010 | صندوق، بانک، کارت‌خوان و مغایرت‌گیری |
| 0011 | تخصیص تسویه، پرداخت ترکیبی و برگشت‌ها |
| 0012 | شماره‌گذاری، Audit، دفترهای فرعی (Projection) و گزارش‌ها |

> `journal_entries` به `business_events` و `fiscal_periods` وابسته است و نباید پیش از ساخته‌شدن آن‌ها ایجاد شود.

---

## ۱۲. آزمون‌های حیاتی پیش از تأیید Schema

| کنترل | شرط قبولی |
|-------|------------|
| کلید خارجی | هیچ رکورد یتیم وجود نداشته باشد |
| بارکد | بارکد تکراری ثبت نشود |
| واحد پایه | هر کالا دقیقاً یک واحد پایه معتبر داشته باشد |
| تبدیل واحد | صورت و مخرج مثبت باشند |
| گردش موجودی | مانده با جمع گردش‌ها تطبیق داشته باشد |
| ارزش موجودی | ارزش با دفتر ارزش‌گذاری تطبیق داشته باشد |
| دفتر کل | بدهکار و بستانکار برابر باشند |
| حساب کنترل | مجموع دفتر فرعی با حساب کنترل برابر باشد |

---

## ۱۳. سناریوی تست واقعی سوپرمارکت

برای تأیید طراحی، یک سناریوی کامل باید بدون خطا اجرا شود:

| مرحله | عملیات | نتیجه مورد انتظار |
|-------|--------|-------------------|
| ۱ | تعریف ۲۴ قلم کالا با بارکد | ثبت موفق |
| ۲ | خرید ۸۰٬۰۰۰ ریال کالا | افزایش موجودی و بدهی |
| ۳ | فروش ۵ قلم با بارکد | کاهش موجودی، ثبت درآمد، محاسبه بهای تمام‌شده |
| ۴ | فروش با موجودی ناکافی | ثبت کسری و ارزش‌گذاری موقت |
| ۵ | خرید بعدی | تسویه کسری و تعدیل بهای تمام‌شده |
| ۶ | برگشت از فروش | اصلاح درآمد و موجودی |
| ۷ | تسویه بدهی مشتری | تخصیص دریافت به فاکتور |
| ۸ | گزارش سود و زیان | اعداد صحیح و قابل ردیابی |
| ۹ | تطبیق دفتر کل با انبار | برابر |

---

*اسناد مرتبط:*
- *[ARCHITECTURE.md](./ARCHITECTURE.md) — معماری کلان*
- *[ACCOUNTING_RULES.md](./ACCOUNTING_RULES.md) — قواعد حسابداری*
- *[MODULE_CONTRACTS.md](./MODULE_CONTRACTS.md) — قراردادهای ماژول‌ها*