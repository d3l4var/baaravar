# سند قراردادهای ماژول‌ها — بارآور

| فیلد | مقدار |
|------|--------|
| شناسه سند | DOC-B-004 |
| نسخه | 1.0 |
| تاریخ | ۱۴۰۵/۰۹/۱۲ |
| وضعیت | طراحی تفصیلی |
| مرحله | P1 — قراردادهای ماژول |

---

## ۱. اصل ارتباط ماژول‌ها

> **هیچ ماژولی نباید مستقیماً منطق داخلی یا جداول ماژول دیگر را تغییر دهد.**

ارتباط بین ماژول‌ها از طریق **قراردادهای مشخص** و **رویدادهای دامنه‌ای** انجام می‌شود. موتور حسابداری نباید برای هر ماژول منطق ثبت جداگانه داشته باشد؛ همه ماژول‌ها رویدادهای دامنه‌ای استاندارد تولید می‌کنند و موتور ثبت حسابداری، بر اساس **ماتریس ثبت نسخه‌گذاری‌شده**، سند دفتر کل را ایجاد می‌کند.

---

## ۲. ماتریس مسئولیت ماژول‌ها

| ماژول | مسئولیت | ورودی | خروجی |
|-------|---------|-------|-------|
| Product | مدیریت کالا | اطلاعات کالا | Product |
| Inventory | گردش موجودی | سند ورود یا خروج | StockResult |
| Costing | بهای تمام‌شده | کالا و گردش | CostResult |
| Sales | فروش | اقلام و پرداخت | SalesDocument |
| Purchasing | خرید | فاکتور خرید | PurchaseDocument |
| Accounting | ثبت مالی | رویداد مالی | JournalEntry |
| Cash | مدیریت وجوه | دریافت و پرداخت | CashTransaction |
| Contacts | طرف حساب‌ها | اطلاعات اشخاص | Contact |
| Reporting | گزارش‌گیری | بازه و فیلتر | Report |
| Barcode | خواندن بارکد | رشته بارکد | ProductMatch |
| Fiscal | دوره مالی | تاریخ و وضعیت | FiscalPeriod |
| Audit | ردپای تغییرات | عملیات کاربر | AuditLog |
| Backup | پشتیبان‌گیری | درخواست پشتیبان | BackupFile |

> **مرز ماژولی Costing → Product (یافتهٔ H6/B5):** موتور `internal/costing` جدول
> `products` را مستقیم نمی‌خواند؛ روش بهای تمام‌شده از قرارداد
> `costing.CostMethodProvider` گرفته می‌شود که ماژول `internal/products`
> پیاده می‌کند (`products.NewCostMethodProvider(db)`) و مسیر تولید (سرویس‌های
> sales/purchasing/stockadj/stocktransfer و `cmd/baravar`) آن را از طریق
> `costing.NewWithProvider` تزریق می‌کند. `costing.New(db)` فقط fallback
> سازگاری برای آزمون‌ها و ابزارهای مستقل است.

---

## ۳. قراردادهای اصلی دامنه‌ای

### ۳.۱. انواع پایه (Core Types)

| نوع | توضیح |
|------|-------|
| Money | مبلغ ریالی به‌صورت عدد صحیح (int64) |
| Quantity | مقدار کالا با Value (int64) و Scale (int32) |
| CostMethod | `moving_average` یا `fifo` |
| DocumentStatus | `draft`، `posted`، `reversed` |
| ValuationStatus | `valued`، `provisional`، `pending`، `revalued`، `blocked` |

### ۳.۲. ساختارهای نتیجه

**StockResult:**
- ProductID
- QuantityAfter (موجودی پس از عملیات)
- IsNegative (آیا موجودی منفی شده)
- ValuationStatus (وضعیت ارزش‌گذاری)

**CostResult:**
- Amount (مبلغ بهای تمام‌شده)
- Method (روش محاسبه)
- Provisional (آیا ارزش موقت است)
- NeedsRevaluation (آیا نیاز به تعدیل دارد)
- SourceAllocations (منابع بهای محاسبه‌شده)

---

## ۴. قراردادهای سرویس

### ۴.۱. InventoryService

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| Receive | ctx, documentID, productID, quantity | error | ورود کالا به انبار |
| Issue | ctx, documentID, productID, quantity | StockResult, error | خروج کالا از انبار |
| Transfer | ctx, documentID, productID, quantity, fromLocation, toLocation | error | انتقال بین محل‌ها |
| Adjust | ctx, documentID, productID, quantity, reason | error | اصلاح موجودی |
| GetBalance | ctx, productID | Quantity, error | مانده فعلی |

### ۴.۲. CostingService

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| GetCost | ctx, productID, quantity, at | CostResult, error | محاسبه بهای تمام‌شده |
| ReceiveLayer | ctx, documentID, productID, quantity, cost | error | ثبت لایه هزینه (خرید) |
| SettleShortfall | ctx, purchaseDocumentID | error | تسویه کسری موجودی منفی |
| Revalue | ctx, productID, at | error | ارزش‌گذاری مجدد |

### ۴.۳. AccountingService

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| Post | ctx, sourceDocumentID | journalEntryID, error | ایجاد سند دفتر کل از رویداد |
| Reverse | ctx, journalEntryID | error | سند معکوس |
| GetBalance | ctx, accountID, asOf | Money, error | مانده حساب |

### ۴.۴. SalesService

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| CreateDraft | ctx, items, customerID | saleID | پیش‌نویس فاکتور |
| Post | ctx, saleID | error | قطعی کردن فروش |
| Return | ctx, saleID, returnItems | returnID | برگشت از فروش |
| AddPayment | ctx, saleID, payment | error | ثبت پرداخت |

### ۴.۵. PurchasingService

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| CreateDraft | ctx, items, supplierID | purchaseID | پیش‌نویس خرید |
| Post | ctx, purchaseID | error | قطعی کردن خرید |
| Return | ctx, purchaseID, returnItems | returnID | برگشت از خرید |
| AddLandedCost | ctx, purchaseID, cost, allocationMethod | error | هزینه جانبی |

### ۴.۶. CashService

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| Receive | ctx, amount, fromContactID, allocations | receiptID | دریافت وجه |
| Pay | ctx, amount, toContactID, allocations | paymentID | پرداخت وجه |
| Transfer | ctx, amount, fromAccount, toAccount | transferID | انتقال وجه |

### ۴.۷. BarcodeService

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| Lookup | ctx, barcode | ProductMatch | جست‌وجوی کالا با بارکد |
| Assign | ctx, productID, barcode, unitID | error | اتصال بارکد به کالا |
| Validate | ctx, barcode | bool | اعتبارسنجی فرمت بارکد |

### ۴.۸. FiscalService (REV-011)

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| CreatePeriod | ctx, startDate, endDate | periodID | ایجاد دوره مالی |
| ClosePeriod | ctx, periodID | error | بستن دوره (با کنترل معلق‌ها) |
| ReopenPeriod | ctx, periodID, reason | error | بازگشایی کنترل‌شده |
| GetCurrent | ctx | FiscalPeriod | دوره جاری |
| IsDateInOpenPeriod | ctx, date | bool | بررسی مجاز بودن تاریخ |

### ۴.۹. NotificationService (REV-011)

| متد | ورودی | خروجی | توضیح |
|------|-------|-------|-------|
| CheckLowStock | ctx | []LowStockAlert | بررسی موجودی‌های زیر حداقل |
| GetSuggestedSupplier | ctx, productID | SupplierInfo | پیشنهاد تأمین‌کننده/بازاریاب |
| RegisterAlert | ctx, alertType, entityID | error | ثبت هشدار |
| DismissAlert | ctx, alertID | error | رد هشدار |
| GetActiveAlerts | ctx | []Alert | هشدارهای فعال |

> این سرویس مسئول قابلیت «هشدار کاهش موجودی + پیشنهاد شماره بازاریاب» است که کاربر صراحتاً درخواست کرده.

---

## ۵. کاتالوگ انواع رویداد (REV-009)

هر نوع رویداد باید قرارداد داده و اثرات مجاز خودش را داشته باشد. صرفاً ذخیره یک نام رویداد کافی نیست.

| نوع رویداد | ماژول مبدأ | اثرات مجاز | وضعیت‌های مجاز |
|------------|-----------|------------|-----------------|
| `sale.posted` | Sales | ایجاد سند فروش، خروج انبار، بهای تمام‌شده، سند دفتر کل، دریافت/دریافتنی | posted, reversed |
| `sale.reversed` | Sales | سند معکوس فروش، برگشت انبار، برگشت بهای تمام‌شده، سند معکوس دفتر کل | posted |
| `purchase.posted` | Purchasing | ایجاد سند خرید، ورود انبار (در صورت دریافت)، لایه هزینه، سند دفتر کل، پرداخت/پرداختنی | posted, reversed |
| `purchase.received` | Purchasing | ورود کالا به انبار (در صورت دریافت بعد از فاکتور) | posted |
| `purchase.returned` | Purchasing | سند برگشت خرید، خروج انبار، معکوس لایه هزینه | posted |
| `stock.adjusted` | Inventory | اصلاح موجودی با علت، سند دفتر کل (در صورت ارزش‌گذاری) | posted |
| `cash.received` | Cash | دریافت وجه، تخصیص به مطالبات، سند دفتر کل | posted, reversed |
| `cash.paid` | Cash | پرداخت وجه، تخصیص به بدهی‌ها، سند دفتر کل | posted, reversed |
| `inventory.revalued` | Costing | تعدیل ارزش‌گذاری موقت، سند تعدیل دفتر کل | posted |
| `fiscal_period.closed` | Fiscal | ثبت سند اختتامیه، انتقال مانده‌ها | posted |
| `cost.method_changed` | Costing | سند انتقال ارزش‌گذاری، تعیین تکلیف مانده | posted |

> هر رویداد فقط یک بار اجازه ایجاد اثر حسابداری دارد (Idempotency). تلاش‌های ناموفق در `operation_attempt_logs` ثبت می‌شوند، نه به‌عنوان رویداد ناقص.

---

## ۶. قانون ارتباط ماژول‌ها

```mermaid
sequenceDiagram
    participant S as Sales
    participant E as Event Bus
    participant I as Inventory
    participant C as Costing
    participant A as Accounting
    participant DB as SQLite (Tx)

    S->>DB: BEGIN IMMEDIATE
    S->>I: Issue(documentID, productID, qty)
    I->>I: ثبت stock_movement
    I->>C: GetCost(productID, qty, at)
    C->>C: محاسبه بهای تمام‌شده
    C-->>I: CostResult
    I-->>S: StockResult
    S->>S: ثبت sale_items (با Snapshot)
    S->>E: انتشار رویداد SalePosted
    E->>A: Post(sourceDocumentID)
    A->>A: ایجاد journal_entry + lines (Posting Matrix)
    A->>DB: ثبت سند دفتر کل
    S->>DB: COMMIT
```

### قواعد ارتباط

1. ماژول Sales هرگز مستقیماً در جداول Accounting نمی‌نویسد
2. ماژول Accounting از طریق رویداد دامنه‌ای فعال می‌شود
3. تمام عملیات در یک تراکنش اتمیک SQLite انجام می‌شود
4. هر رویداد فقط یک بار اثر حسابداری ایجاد می‌کند (Idempotency)
5. خروجی Costing شامل منابع بهای محاسبه‌شده است (قابل ردیابی)

---

## ۷. ماتریس ثبت حسابداری (Posting Matrix)

موتور ثبت حسابداری برای هر نوع رویداد یک نسخه مشخص از قواعد ثبت دارد. تغییر قواعد در آینده نباید سندهای گذشته را بازنویس کند.

| رویداد | بدهکار | بستانکار | ملاحظات |
|--------|--------|----------|---------|
| فروش نقدی با موجودی کافی | صندوق | درآمد فروش | + ثبت بهای تمام‌شده جداگانه |
| فروش نسیه | دریافتنی مشتری | درآمد فروش | + ثبت بهای تمام‌شده |
| فروش با موجودی منفی | صندوق | درآمد فروش | بهای موقت در حساب کنترل |
| خرید نقدی | موجودی کالا | صندوق / بانک | + ثبت لایه هزینه |
| خرید نسیه | موجودی کالا | پرداختنی تأمین‌کننده | + ثبت لایه هزینه |
| ثبت بهای کالای فروش‌رفته | بهای تمام‌شده | موجودی کالا | — |
| تعدیل ارزش‌گذاری موقت | بهای تمام‌شده | حساب واسط ارزش‌گذاری | هنگام تسویه کسری |
| برگشت از فروش | برگشت از فروش | دریافتنی / صندوق | + برگشت بهای تمام‌شده |
| دریافت طلب | صندوق | دریافتنی | تخصیص به فاکتور |
| پرداخت بدهی | پرداختنی | صندوق | تخصیص به فاکتور |
| هزینه نقدی | هزینه مربوطه | صندوق | — |
| انتقال بین صندوق و بانک | حساب مقصد | حساب مبدأ | — |

> این ماتریس **نسخه‌گذاری‌شده** است. تغییر در قواعد ثبت با نسخه جدید انجام می‌شود و اسناد تاریخی با نسخه زمان ثبت خود باقی می‌مانند.

---

## ۸. چرخه عمر سند و قطعی‌سازی

وضعیت‌های مستقل پیشنهادی — نباید تمام وضعیت‌ها را در یک فیلد واحد نگهداری کنیم:

| وضعیت مستقل | مقادیر ممکن | توضیح |
|-------------|-------------|-------|
| document_status | draft, posted, reversed | وضعیت سند اصلی |
| inventory_status | pending, posted, reversed | وضعیت اثر انبار |
| valuation_status | valued, provisional, pending, revalued, blocked | وضعیت ارزش‌گذاری |
| payment_status | unpaid, partial, paid, overpaid | وضعیت تسویه |
| revenue_status | pending, recognized | وضعیت درآمد |

> یک فروش ممکن است: سند قطعی باشد؛ انبار ثبت شده باشد؛ ارزش‌گذاری موقت باشد؛ پرداخت بخشی تسویه شده باشد؛ درآمد کامل باشد. یک وضعیت کلی مثل `completed` نمی‌تواند چنین شرایطی را درست نشان دهد.

---

## ۹. تصمیمات معماری تثبیت‌شده این بخش

| موضوع | تصمیم |
|-------|-------|
| کدینگ | کدینگ پایه قابل تنظیم و نسخه‌گذاری‌شده |
| ثبت مالی | موتور ثبت دوطرفه و مبتنی بر رویداد |
| موجودی منفی | مجاز، همراه با ارزش‌گذاری موقت و تسویه خودکار کنترل‌شده |
| بستن دوره | ممنوعیت بستن تا تعیین تکلیف اسناد و ارزش‌گذاری‌های معلق |
| ارتباط ماژول | از طریق رویداد دامنه‌ای + ماتریس ثبت نسخه‌گذاری‌شده |
| Snapshot فاکتور | قیمت و مشخصات کالا در زمان فروش ذخیره می‌شود |
| Idempotency | هر رویداد فقط یک بار اثر مالی ایجاد می‌کند |

---

*اسناد مرتبط:*
- *[ARCHITECTURE.md](./ARCHITECTURE.md) — معماری کلان*
- *[ACCOUNTING_RULES.md](./ACCOUNTING_RULES.md) — قواعد حسابداری*
- *[ERD.md](./ERD.md) — مدل داده*