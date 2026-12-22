# ممیزی صحت مالی و یکپارچگی داده — بارآور

| فیلد | مقدار |
|------|--------|
| شناسه | DOC-AUDIT-001 |
| تاریخ | ۲۰۲۶-۱۲-۱۹ |
| شاخه | `fix/p0-financial-integrity` |
| وضعیت | یافته‌ها رفع و با آزمون پوشش داده شدند |

هدف: بررسی درست‌بودن محاسبات و جلوگیری از فساد داده در مسیرهای مالی (فروش، خرید، برگشت، صندوق، چک، انبار، بهای تمام‌شده، بستن دوره) پیش از پذیرش محصول.

---

## ۱. روش

- بازبینی کد موتورهای حسابداری، بهای تمام‌شده، انبار، صندوق، چک، بستن دوره و سرویس‌های فروش/خرید/برگشت.
- نوشتن آزمون‌های «ناورد» (invariant) در `tests/audit` پیش از اصلاح کد تا هر یافته با شکست واقعی اثبات شود، سپس رفع و سبز شدن.
- اجرای مجموعهٔ کامل `-race` روی میزبان و کانتینر و CI.

## ۲. یافته‌ها و رفع‌ها

### AUDIT-001 — واگرایی ماندهٔ نمایشی صندوق از دفتر کل (شدت: بالا)

- **علامت:** `cash_accounts.current_balance` فقط با تراکنش‌های مستقیم ماژول صندوق و هزینه‌ها به‌روز می‌شد؛ فروش نقدی/دریافت هم‌زمان، برگشت وجه فروش نقدی، پرداخت هم‌زمان خرید و وصول/تسویهٔ چک در دفتر کل به حساب ۱۱۰۱ می‌خوردند ولی در دفتر صندوق ثبت نمی‌شدند. در نتیجه ماندهٔ صندوق نمایش‌داده‌شده با دفتر کل و با گزارش‌ها ناهم‌خوان بود و بررسی سلامت «مانده صندوق‌ها با تراکنش‌ها» معنای درستی نداشت.
- **رفع:** تابع مشترک `cash.RecordCashMovement` که در همان تراکنش عملیات مالی، یک ردیف `cash_transactions` (receipt/payment) روی حساب صندوق متناظر با کد دفتر کل ثبت و `current_balance` را به‌روز می‌کند. این تابع در فروش (دریافت هم‌زمان و برگشت وجه نقدی)، خرید (پرداخت هم‌زمان) و چک (وصول و تسویه) فراخوانی می‌شود.
- **آزمون:** `TestChequeCollectionKeepsCashProjectionAligned`، `TestChequeSettlementKeepsCashProjectionAligned`، و بخش ۴ `assertCoreInvariants`.
- **نکته:** پرداخت نقدی خرید و وصول/تسویهٔ چک می‌توانند ماندهٔ صندوق را منفی کنند (مطابق دفتر کل)؛ ماژول صندوق برای دریافت/پرداخت دستی کنترل کافی‌بودن موجودی دارد.

### AUDIT-002 — باقی‌ماندن ریال گردکردن در برگشت‌های جزئی فروش (شدت: متوسط)

- **علامت:** برگشت هر قلم به‌صورت `floor(lineTotal × qty / quantity)` محاسبه می‌شد؛ اگر یک قلم در چند مرحله کامل برگشت می‌خورد، جمع برگشت‌ها با مبلغ اصلی برابر نمی‌شد و ۱–۲ ریال در حساب‌های درآمد/مالیات/بهای تمام‌شده باقی می‌ماند (مثلاً فروش ۳ قلم با تخفیف ۱ ریال و سه برگشت تک‌قلمی → ۲ ریال مانده در درآمد خالص).
- **رفع:** تخصیص تجمعی `proportionalShare(total, alreadyReturned, returning, quantity) = floor(total×(r+q)/n) − floor(total×r/n)` برای مبلغ برگشت، سهم مالیات و بهای بازیافتی. مجموع سهم‌ها تا برگشت کامل دقیقاً برابر کل مبلغ است. همین روش در برگشت خرید هم اعمال شد.
- **آزمون:** `TestPartialReturnsReverseLineExactly`، `TestPartialPurchaseReturnsReverseLineExactly`.

### AUDIT-003 — کاهش بدهی تأمین‌کننده به بهای تمام‌شده به‌جای بهای فاکتور در برگشت خرید (شدت: بالا)

- **علامت:** برگشت به تأمین‌کننده بدهی ۲۱۰۱ را به اندازهٔ «ارزش خروج انبار» (میانگین/FIFO روز برگشت) کم می‌کرد، در حالی که سند برگشت باید به مبلغ فاکتور اصلی کاهش دهد. اگر میانگین با قیمت خرید اولیه تفاوت داشت، بدهی تأمین‌کننده اشتباه می‌شد و اختلاف هیچ‌جا ثبت نمی‌شد (مثلاً خرید ۳×۱۰۰٬۰۰۰ سپس خرید ۳×۲۰۰٬۰۰۰ و برگشت از خرید اول: بدهی ۱۵۰٬۰۰۰ کم می‌شد به‌جای ۱۰۰٬۰۰۰).
- **رفع:** سند برگشت خرید با `PostLines` صریح ساخته می‌شود: بدهکار ۲۱۰۱ (یا ۱۴۰۱ برای مازاد) به مبلغ فاکتور قلم برگشتی، بستانکار ۱۳۰۱ به بهای تمام‌شدهٔ خروج، بستانکار ۲۲۰۰ به سهم مالیات ورودی، و اختلاف «مبلغ فاکتور − بهای تمام‌شده − مالیات» در حساب تعدیل ارزش موجودی (۶۰۰۱) به‌صورت بدهکار (زیان) یا بستانکار (سود) ثبت می‌شود تا سند متوازن بماند و ریالی گم نشود.
- **آزمون:** `TestPurchaseReturnReducesPayableAtInvoicePrice`، `TestPurchaseReturnReversesInputTax`.

### AUDIT-004 — ناهم‌خوانی زیردفتر طرف حساب با دفتر کل در چرخهٔ چک (شدت: بالا)

- **علامت:** ثبت چک دریافتی حساب ۱۲۰۱ (مشتریان) را بستانکار می‌کرد و چک پرداختی ۲۱۰۱ (تأمین‌کنندگان) را بدهکار، ولی جدول‌های `receivables`/`payables` دست‌نخورده می‌ماندند؛ ماندهٔ طرف حساب در UI و گزارش‌ها با دفتر کل اختلاف پیدا می‌کرد. برگشت چک هم نمی‌دانست چه مقدار به مطالبه تخصیص یافته بود.
- **رفع:** Migration `0045_cheque_subledger.sql` نوع سند `cheque` را در CHECK جدول‌های receivables/payables مجاز و ستون `cheques.allocated_amount` را اضافه می‌کند. در ثبت چک، مطالبات/بدهی‌های باز طرف حساب به ترتیب قدیمی‌ترین تخصیص می‌یابد و مازاد به بستانکاری مشتری (۲۳۰۰) یا پیش‌پرداخت تأمین‌کننده (۱۴۰۱) با بُعد `contact` می‌رود. در برگشت چک دریافتی، بخش تخصیص‌یافته به‌صورت مطالبهٔ باز جدید (`source_document_type='cheque'`) برمی‌گردد و مازاد از ۲۳۰۰ کسر می‌شود.
- **آزمون:** بخش ۳.۵ `assertCoreInvariants` (برابری ۱۲۰۲/۲۱۰۲ با چک‌های در جریان و ۱۲۰۱/۲۱۰۱ با زیردفتر)، `TestMixedOperationsKeepInvariants`.

## ۳. ناوردهای آزمون‌شده (`tests/audit`)

پس از هر دنبالهٔ عملیات مختلط (خرید نسیه، فروش نقدی/نسیه، برگشت فروش، دریافت، انتقال، هزینه، تعدیل انبار، انبارگردانی، چک دریافتی و وصول):

1. جمع بدهکار و بستانکار کل دفتر برابر و هر سند قطعی متوازن است.
2. ارزش انبار در موتور بهای تمام‌شده با مانده حساب ۱۳۰۱ و مقدار موجودی انبار با مقدار موتور برابر است.
3. جمع مانده باز مطالبات با ۱۲۰۱ و جمع مانده باز بدهی‌ها با ۲۱۰۱ برابر است.
4. حساب‌های اسناد دریافتنی/پرداختنی (۱۲۰۲/۲۱۰۲) با جمع چک‌های در جریان هم‌خوان‌اند.
5. ماندهٔ نمایشی هر حساب صندوق/بانک با مانده همان کد در دفتر کل برابر است.
6. پس از بستن دوره: همهٔ حساب‌های سود و زیانی صفر، سود خالص در ۳۰۰۲، دفتر متوازن، و ثبت در دورهٔ بسته رد می‌شود (`TestClosingPeriodZeroesProfitAndLoss`).

## ۴. موارد باز و محدودیت‌های شناخته‌شده

- تاریخ سند تعیین تکلیف چک (وصول/برگشت/تسویه) تاریخ امروز است، نه تاریخ قابل انتخاب کاربر؛ در دورهٔ بسته بودن امروز، تعیین تکلیف چک رد می‌شود.
- پرداخت نقدی خرید و وصول/تسویهٔ چک کنترل کافی‌بودن موجودی صندوق ندارند (می‌توانند مانده را منفی کنند)؛ ماژول صندوق برای پرداخت دستی این کنترل را دارد.
- برگشت خرید با تخفیف: مبلغ فاکتور قلم (پس از تخفیف) مبناست؛ تخصیص تخفیف در سطح فاکتور (نه قلم) هنوز وجود ندارد.
- حسابداری مالیات خرید/فروش با نرخ ثابت تنظیمات پشتیبانی می‌شود؛ معافیت‌ها و نرخ‌های چندگانه پوشش داده نشده‌اند.
- بارکدخوان واقعی، سخت‌افزار ضعیف و بستهٔ ویندوز همچنان نیازمند پذیرش فیزیکی هستند.

---

## ۵. دور دوم ممیزی (۲۰۲۶-۱۲-۱۹) — سال مالی، چک، بستن دوره، خرید و تطبیق

| شناسه | یافته | رفع |
|-------|--------|-----|
| AUDIT-005 | `EnsureYearPeriod` دورهٔ بسته را هم «جاری» علامت می‌زد و در ساخت خودکار دورهٔ سالانه هم‌پوشانی با دورهٔ سفارشی را کنترل نمی‌کرد؛ `Reopen` هم بدون پاک‌کردن جاری قبلی، دو دورهٔ جاری می‌ساخت. | فقط دورهٔ باز جاری علامت می‌خورد؛ ساخت خودکار سال مالی با کنترل هم‌پوشانی در تراکنش انجام می‌شود؛ `CreatePeriod` فقط دورهٔ باز را جاری می‌شمارد؛ `Reopen` جاری قبلی را پاک می‌کند تا همیشه یک دورهٔ جاری باشد. آزمون‌ها: `TestEnsureYearPeriodDoesNotMarkClosedPeriodCurrent`، `TestEnsureYearPeriodRejectsOverlapWithCustomPeriod`، `TestReopenWithKeyReplaysAndKeepsSingleCurrentPeriod`. |
| AUDIT-006 | تاریخ مالی وصول/برگشت/تسویهٔ چک همیشه «امروز» بود و از تاریخ سررسید جدا نبود؛ در دورهٔ بسته‌بودن امروز عملیات ممکن نبود. | `CollectOn`/`BounceOn`/`SettleOn` با تاریخ مالی مستقل (اعتبارسنجی ISO و دورهٔ باز)؛ API فیلد اختیاری `financialDate` را می‌پذیرد؛ فرم چک‌ها تاریخ مالی ثبت و تاریخ مالی عملیات را دارد. آزمون: `TestCollectUsesIndependentFinancialDate`. |
| AUDIT-007 | بستن/بازگشایی دوره قرارداد Idempotency نداشت و ارسال مجدد درخواست پس از موفقیت، خطای «قبلاً بسته شده» می‌داد؛ جمع‌های سند اختتامیه هم کنترل سرریز نداشتند. | `CloseWithKey`/`ReopenWithKey` با بازپخش نتیجه و جلوگیری از سند اختتامیهٔ دوم؛ API هدر `Idempotency-Key` را الزامی می‌کند و فرانت‌اند آن را می‌فرستد؛ جمع بدهکار/بستانکار/سود خالص با `money` کنترل سرریز شد. آزمون‌ها: `TestCloseWithKeyReplaysWithoutDuplicateEntry`، `TestReopenWithKeyReplaysAndKeepsSingleCurrentPeriod`. |
| AUDIT-008 | اعتبارسنجی `PaidTotal` خرید، سقف پرداخت را بدون مالیات و هزینهٔ جانبی حساب می‌کرد (پرداخت کامل فاکتور مالیاتی رد می‌شد)؛ اگر ارزش خالص اقلام صفر بود هزینهٔ جانبی بی‌صدا حذف می‌شد؛ جمع‌های پیش‌نویس کنترل سرریز نداشتند. | سقف پرداخت با مبلغ نهایی واقعی (پس از مالیات و هزینهٔ جانبی) در `recomputeDraft` کنترل می‌شود؛ هزینهٔ جانبی در حالت ارزش صفر به نسبت مقدار و در نهایت مساوی سرشکن می‌شود؛ جمع‌ها با `money` کنترل سرریز شدند. آزمون‌ها: `TestPurchasePaidTotalValidatedAgainstFinalTotal`، `TestLandedCostAllocatedWhenNetItemValueIsZero`. |
| AUDIT-009 | ممیزی تطبیق کامل دفتر کل با زیردفترها (صندوق، مطالبات، بدهی‌ها، چک‌ها، بهای تمام‌شده، بستانکاری/پیش‌پرداخت طرف حساب) به‌صورت یک آزمون واحد وجود نداشت. | `assertCoreInvariants` گسترش یافت (جمع تراکنش‌های صندوق و ماندهٔ هر طرف حساب در برابر دفتر) و `TestLedgerSubledgerReconciliation` سناریوی کامل خرید با هزینهٔ جانبی، فروش نسیه، دریافت، چک دریافتی/پرداختی/برگشتی، برگشت فروش و هزینه را با تطبیق کامل بررسی می‌کند. |
| AUDIT-010 | گزارش‌های سود کالا، دسته‌بندی و فروش ماهانه `line_total` را درآمد می‌گرفتند که شامل مالیات فروش است؛ سود ناخالص بیش از واقع نمایش داده می‌شد و با صورت سود و زیان دفتر کل هم‌خوان نبود. | Migration `0050_sales_return_tax.sql` ستون `return_tax` را به اقلام برگشت فروش افزود و ردیف‌های تاریخی را با همان قاعدهٔ تخصیص تجمعی بازمحاسبه کرد؛ `sales.Return` مالیات هر برگشت را ذخیره می‌کند؛ گزارش‌های `SalesByProduct`، `ProfitByCategory` و `MonthlySales` درآمد و برگشت را بدون مالیات محاسبه می‌کنند. آزمون‌ها: `TestProfitReportsExcludeSalesTax`، `TestReturnTaxAllocationKeepsNetRevenueExact`. |

| AUDIT-011 | گزارش ماهانه درآمد و سود ناخالص را از فروش ثبت‌شده محاسبه می‌کرد، اما برگشت‌های ثبت‌شده را در ماه تاریخ مالی برگشت لحاظ نمی‌کرد؛ بنابراین سود ماهانه پس از برگشت کالا بیش‌نمایی می‌شد. | `MonthlySales` اکنون فروش خالص از مالیات را مثبت و برگشت خالص از مالیات را همراه با بهای بازیافتی در ماه تاریخ مالی برگشت منفی می‌کند. آزمون `TestMonthlySalesReflectReturnsInReturnMonth` فروش و برگشت در دو ماه متفاوت را کنترل می‌کند. |\n\n**محدودیت اعتبارسنجی:** این آزمون‌ها صحت ناوردهای حسابداری را روی سناریوهای تعریف‌شده اثبات می‌کنند، نه صحت مطلق همهٔ مسیرها؛ پذیرش عملیاتی (بارکدخوان واقعی، سخت‌افزار ضعیف، قطع برق، ویندوز) همچنان باقی است.

## AUDIT-012 — Invoice-level discount allocation (implementation in progress)

**Contract:** An invoice discount is applied after line discounts and before tax. It is allocated across item net bases with one shared cumulative integer-allocation helper; no floating-point arithmetic is used and allocated shares must sum exactly to the invoice discount.

- `sales.invoice_discount_total` and `purchases.invoice_discount_total` preserve the invoice-level amount independently.
- `sale_items.invoice_discount_allocated` and `purchase_items.invoice_discount_allocated` persist each line's share.
- Existing `discount_total` remains the combined line + invoice discount used by the existing posting rules.
- `line_total` remains net line value after all discounts plus final line tax.
- Explicit line tax is proportionally reduced against the pre-invoice-discount net base. Automatic tax is computed on the post-allocation base.
- Each draft line snapshots the automatic tax rate so a later settings change does not silently rewrite an existing draft during item edits.
- Purchase landed cost is allocated after invoice discount, using discounted net line values; stock valuation uses the discounted line amount plus landed-cost share.
- Both sale and purchase return items persist `return_tax`, calculated cumulatively from the final tax amount on the source item. Returns do not recalculate tax using current settings.
- Migration `0051_invoice_discount.sql` defaults new invoice-discount fields to zero for historical documents and preserves existing line discounts/taxes. Historical draft tax is copied into `tax_input` to preserve its current amount when edited.

**Required verification before considering this audit closed:**
1. 100 units of invoice discount across three equal item weights allocates 33/33/34.
2. Automatic and explicit tax calculations after invoice discount, including a zero-net line with no invoice discount.
3. Purchase stock value equals account 1301 and payable 2101 equals the invoice total, with landed cost separately capitalized.
4. Sales account 4102, output tax 2200, cash/receivable balances, and product gross-profit reports reconcile to the general ledger.
5. Full and partial returns reverse exactly the original discounted line total and tax across the source document's return history.
6. Upgrade from migration 0050 preserves historical invoice values and backfills return-tax allocations without changing prior accounting entries.

Automated tests have been added for the shared allocation helper, sales/purchase tax and ledger behavior, discounted returns, and migration from version 0050. This audit remains **open** until the full Go race suite, frontend E2E, desktop smoke, Linux package workflow, and any reported failures have been reviewed.

## AUDIT-013 — Exact integer math in return-tax backfill

- **Finding:** Migrations 0050/0051 recomputed historical `return_tax` with SQLite `line_tax * cum_qty / quantity`; when the intermediate product overflows int64, SQLite may switch to REAL arithmetic and store a rounded value.
- **Fix:** `adapters/database/sqlite/integer_math.go` registers the deterministic SQLite scalar function `baravar_mul_div_floor(a, b, c)` implemented with `math/big` (rejects negative inputs, non-integer arguments and int64 overflow). Migration `0052_exact_return_tax_backfill.sql` recomputes purchase and sales return tax with this function, ordered by `(created_at, document_no, id)`.
- **Verification added:**
  - `TestUpgradeFrom50To52RecomputesBoundaryReturnTax`: full upgrade from migration 50 to 52 on a realistic schema with boundary tax (`4611686018427387903`, 7× product overflows int64) and three partial returns; verifies exact cumulative shares for both purchase and sales returns and that their sum equals the source line tax.
  - `TestReturnTaxReconcilesWithLedgerAndReports`: integrated scenario with purchase tax, purchase return, sale with invoice discount and tax after allocation, sale return; verifies `return_tax` on both return types against ledger account 2200, inventory 1301, payables 2101, discount 4102, product report net revenue/returns and P&L net revenue/gross profit, plus all core invariants.
  - `TestMigration0052RebuildsReturnTaxWithExactIntegerMath` and `TestExactMulDivSQLiteFunctionRejectsInvalidInputs` cover the function and migration directly.

## دور سوم ممیزی (۲۰۲۶-۱۲-۲۰) — برگشت، واحد، هزینهٔ جانبی و طبقه‌بندی حساب

| شناسه | یافته | رفع |
|-------|--------|-----|
| AUDIT-014 | برگشت خرید سهم `landed_cost_allocated` قلم را از بدهی تأمین‌کننده کم نمی‌کرد؛ چون `purchase.posted` هزینهٔ جانبی را هم به ۲۱۰۱ می‌برد، برگشت کامل فاکتور با هزینهٔ جانبی یک بدهی معلق (مثلاً ۱۰۰٬۰۰۰ ریال) و زیان ساختگی در ۶۰۰۱ باقی می‌گذاشت. | Migration `0053_purchase_return_landed_cost.sql` ستون `landed_cost_reversed` را به اقلام برگشت خرید افزود؛ `purchasing.Return` سهم تجمعی هزینهٔ جانبی را با `proportionalShare` برمی‌گرداند و در `return_total` و کاهش بدهی (۲۱۰۱/۱۴۰۱) لحاظ می‌کند. آزمون: `TestPurchaseReturnReversesLandedCostShare`. |
| AUDIT-015 | برگشت فروش و خرید مقدار قلم را در «واحد انتخابی» (مثلاً ۱ بسته) به موتور بهای تمام‌شده و انبار می‌داد، در حالی که آن‌ها با «واحد پایه» کار می‌کنند؛ برگشت ۱ بستهٔ ۹۰۰ گرمی فقط ۱ گرم را جابه‌جا می‌کرد و ارزش انبار با ۱۳۰۱ واگرا می‌شد. | هر دو سرویس مقدار پایه را با `returnBaseQuantity` از ضریب واحد قلم محاسبه می‌کنند (واحد غیرفعال هم پذیرفته می‌شود تا اسناد تاریخی قابل برگشت بمانند) و تبدیل غیردقیق را با خطای اعتبارسنجی رد می‌کنند. آزمون‌ها: `TestSaleReturnInNonBaseUnitRestoresBaseQuantity`، `TestPurchaseReturnInNonBaseUnitRemovesBaseQuantity`. |
| AUDIT-016 | حساب ۶۰۰۱ «ارزش‌گذاری موقت» با `account_type='intermediate'` نه در ترازنامه، نه در سود و زیان و نه در سند اختتامیه دیده می‌شد؛ هر برگشت خرید با اختلاف بهای تمام‌شده ترازنامه را نامتوازن می‌کرد و سود واقعی را پنهان می‌ماند. | Migration `0054_account_6001_expense.sql` نوع حساب را به `expense` (هم‌راستا با ۵۴۰۱) و `is_control=1` تغییر می‌دهد تا در فهرست هزینه‌های دستی نیاید ولی در گزارش‌ها و بستن دوره لحاظ شود. آزمون: `TestRandomizedDiscountLandedReturnInvariants` (۳۰ گام تصادفی با تخفیف فاکتور، هزینهٔ جانبی، مالیات، پرداخت جزئی و برگشت‌ها روی کالای میانگین و FIFO که پس از هر گام همهٔ ناوردها و توازن ترازنامه را می‌سنجد). |

**نکته:** آزمون تصادفی AUDIT-016 همان یافتهٔ ۶۰۰۱ را در گام ۲۲ کشف کرد؛ پیش از آن AUDIT-014 و AUDIT-015 هر کدام با آزمون ناورد جداگانه اثبات شدند.

### AUDIT-017 — آزمون تصادفی زیردفترهای صندوق، بانک، چک، هزینه و تعدیل انبار

- **هدف:** پوشش هم‌زمان مسیرهایی که در آزمون تصادفی اول (فروش/خرید/برگشت با تخفیف و هزینهٔ جانبی) نبودند: دریافت/پرداخت با تخصیص، پیش‌دریافت/پیش‌پرداخت، هزینه از حساب بانکی با اضافه‌برداشت، چرخهٔ کامل چک دریافتی/پرداختی (وصول، برگشت، تسویه)، فروش نقدی/نسیه با تخفیف فاکتور و تعدیل موجودی ورودی/خروجی.
- **آزمون:** `TestRandomizedCashChequeSubledgerInvariants` — ۲۵ گام با بذر ثابت `20261221`؛ پس از هر گام `assertCoreInvariants` اجرا می‌شود (توازن دفتر، ارزش انبار = ۱۳۰۱، مطالبات/بدهی‌ها = ۱۲۰۱/۲۱۰۱، چک‌های در جریان = ۱۲۰۲/۲۱۰۲، مانده و تراکنش‌های صندوق = دفتر، بستانکاری/پیش‌پرداخت طرف حساب = ۲۳۰۰/۱۴۰۱ با بُعد contact، توازن ترازنامه و برابری سود دفتر با ترازنامه).
- **نتیجه:** بدون یافتهٔ جدید سبز شد؛ این آزمون به‌عنوان نگهبان رگرسیون باقی می‌ماند.

---

## دور چهارم ممیزی (۲۰۲۶-۱۲-۲۲) — موتور بهای تمام‌شده، گزارش نقدینگی و Migration 0057

این دور روی شاخهٔ `fix/p0-financial-integrity` (HEAD `ecda7e5`) انجام شد. هر
یافته پیش از اصلاح با یک آزمون واقعی بازتولید شد (ابتدا شکست، سپس سبز)؛
`main` دست‌نخورده ماند.

| شناسه | یافته | وضعیت | رفع و آزمون |
|-------|--------|--------|-------------|
| AUD-025 | تخصیص مستقل ارزش رسید به هر کسری (`MulDiv(V, take, Q)`) باقی‌ماندهٔ تقسیم را از بین می‌برد؛ سه کسری یک‌واحدی با رسید ۳ واحدی به ارزش ۱۰۰ فقط ۹۹ می‌گرفت و چون `remaining <= 0` بود یک ریال ناپدید می‌شد. | تأیید و رفع شد | `settleShortfalls` به تخصیص تجمعی تغییر کرد (تفاضل سهم تجمعی)؛ مجموع تخصیص‌ها با مصرف کامل دقیقاً برابر `totalValue` است. آزمون: `TestAUD025CumulativeShortfallAllocation`. |
| AUD-028 | در `Receive` شرط `if remaining <= 0 { return }` پیش از `addToMovingAverage` بود؛ تسویهٔ دقیق کسری در میانگین متحرک مقدار `quantity_total` را منفی باقی می‌گذاشت (موجودی فیزیکی صفر، موتور ۲−). | تأیید و رفع شد | مقدار کل رسید در میانگین متحرک همیشه اعمال می‌شود و برای FIFO لایه فقط با `remaining > 0` ساخته می‌شود. آزمون: `TestAUD028ExactSettlementClearsMovingAverage`. |
| AUD-030 | برگشت فروش کسری همان قلم را رفع نمی‌کرد؛ `Restore` کالا را به موجودی برمی‌گرداند ولی کسری `pending` می‌ماند و خرید بعدی همان کسری را دوباره تسویه می‌کرد؛ در سناریوی کامل فروش ۱۲ از ۱۰ و برگشت ۲، CHECK جدول میانگین (`quantity_total <> 0 OR value_total = 0`) هم می‌شکست. | تأیید و رفع شد | ستون `returned_quantity` (Migration 0058)؛ `RestoreRequest.SaleItemID`؛ `resolveShortfallsByReturn` کسری باز همان قلم را به اندازهٔ مقدار برگشتی رفع می‌کند، بخش رفع‌شده ارزش را از موجودی جدا می‌کند و فقط مقدار/ارزش مازاد وارد موجودی می‌شود؛ با موجودی صفر/منفی ارزش صفر می‌شود. آزمون‌ها: `TestAUD030SaleReturnResolvesShortfall`، `TestAUD030SaleReturnResolvesShortfallFIFO`، `TestAUD030PartialReturnResolvesPartialShortfall`. |
| AUD-032 / AUD-022 / AUD-027 | رکورد `pending_valuations` به کسری پیوند نداشت و در تسویه هرگز به‌روزرسانی نمی‌شد؛ کسری تسویه‌شده همچنان `pending` می‌ماند و بستن دوره را مسدود می‌کرد. | تأیید و رفع شد | Migration 0058: ستون `shortfall_id`، `resolved_quantity` و وضعیت `cancelled`؛ backfill امن با تطبیق کالا/سند فروش. `settleShortfalls` مقدار حل‌شده را ثبت و در تکمیل `valued`/`resolved_at` می‌گذارد؛ رفع با برگشت `cancelled` می‌شود. آزمون: `TestAUD032PendingValuationLifecycle`. |
| AUD-026 | `ProfitAndLoss` مقدار `provisional_total` اولیه را جمع می‌زد؛ پس از تسویهٔ جزئی (۵ کسری، ۲ تسویه‌شده) به‌جای ۳۰۰، عدد ۵۰۰ نشان می‌داد. | تأیید و رفع شد | محاسبه بر اساس `(shortfall_quantity − settled_quantity − returned_quantity) × provisional_unit_cost`. آزمون: `TestAUD026ProvisionalCostPartialSettlement`. |
| AUD-021 / AUD-024 | `cashAccountsSQL` با `WHERE is_active = 1` حساب‌های غیرفعال را از `CashFlow` و ماندهٔ تاریخی حذف می‌کرد؛ ماندهٔ نقد گزارش با دفتر کل واگرا می‌شد. | تأیید و رفع شد | فیلتر `is_active` از کوئری گزارش‌های تاریخی برداشته شد؛ فعال‌بودن فقط در انتخاب حساب برای عملیات جدید اثر دارد. آزمون: `TestAUD021InactiveCashAccountStaysInReports`. |
| AUD-018 / AUD-020 / AUD-023 | Migrationهای `migrate:no-transaction` بدون `BEGIN/COMMIT` (از جمله 0057 و 0040) خارج از تراکنش اجرا می‌شدند؛ شکست میانه اثر نیمه‌کاره می‌گذاشت و اجرای مجدد با رکورد تکراری/جدول باقی‌مانده مسدود می‌شد. | تأیید و رفع شد (بدون ویرایش فایل‌های اعمال‌شده) | اجراکنندهٔ Migration اکنون فایل‌های بدون `BEGIN` را روی یک اتصال با `foreign_keys=OFF` داخل تراکنش اتمیک همراه ثبت `schema_migrations` اجرا می‌کند، پیش از Commit `foreign_key_check` می‌زند و پس از Commit کلید خارجی را روشن و تأیید می‌کند؛ فایل‌های قدیمی دارای `BEGIN/COMMIT` مسیر سازگاری با بررسی FK دارند. آزمون: `TestNoTransactionMigrationIsAtomic` (شکست میانه، نبود اثر نیمه‌کاره، retry موفق، حفظ ردیف فرزند و `foreign_keys=1`). |
| AUD-029 | چند جمع مالی (`totalCost` فروش، `costAdjustment` خرید، جمع‌های `CashFlow`) بدون کنترل سرریز بودند. | سخت‌سازی شد | `money.AddInt64` در `sales.Post`، `purchasing.PostDraftTx` و تجمیع `CashFlow`. |
| AUD-019 | `money.FromToman` بدون کنترل سرریز بود. | رفع شد (ریسک API) | بررسی کد نشان داد هیچ فراخوان تولیدی ندارد (فقط آزمون)؛ تابع به `FromTomanChecked` متصل شد و در سرریز به‌جای ضرب خاموش پنیک می‌کند؛ آزمون‌های مرزی `MaxInt64/10` و `+1` افزوده شد. |
| AUD-033 | تخصیص لایهٔ FIFO با `unit_cost` گردشده. | باگ تأیید نشد (کد فعلی درست است) | تخصیص FIFO از `remaining_value` به‌صورت تناسبی (`MulDiv`) استفاده می‌کند و مصرف کامل لایه دقیقاً کل ارزش را می‌برد؛ آزمون نگهبان `TestAUD033FIFOLayerResidualValuePreserved` (۳ برداشت یک‌واحدی از لایهٔ ۳ واحدی به ارزش ۱۰۰ = مجموع ۱۰۰) افزوده شد. |
| AUD-031 | برگشت خرید پس از فروش و ایجاد کسری جدید. | نقص تأیید نشد؛ نیازمند سناریوی ترکیبی | آزمون‌های تصادفی موجود (`tests/audit`) این مسیر را پوشش می‌دهند و پس از هر گام ناوردها را می‌سنجند؛ تست اختصاصی ترکیبی همچنان در فهرست گام‌های بعدی است. |

**نکتهٔ روش:** یافته‌های AUD-033 و AUD-019 در این دور با شواهد کد رد/محدود شدند
و صرفاً به‌عنوان شکاف تست یا سخت‌سازی باقی ماندند، نه باگ مالی فعال.
Migration 0058 جدید است و فایل‌های اعمال‌شدهٔ قبلی (از جمله 0057) به‌دلیل
کنترل checksum تغییر نکردند؛ اتمیک‌بودن در سطح اجراکننده تأمین شد.

---

## دور پنجم ممیزی (۲۰۲۶-۱۲-۲۲) — برگشت‌های چندمرحله‌ای FIFO، کالای غیرفعال و برگشت خرید

ادامهٔ دور چهارم روی همان شاخه (`fix/p0-financial-integrity`)؛ هر یافته پیش از
اصلاح با آزمون واقعی بازتولید شد و سپس به‌عنوان نگهبان رگرسیون ماند.

| شناسه | یافته | وضعیت | رفع و آزمون |
|-------|--------|--------|-------------|
| AUD-034 | برگشت کسری در FIFO با لایه‌های بهای متفاوت: `provisional_unit_cost` از آخرین لایه (۱۰۰٬۰۰۰) می‌آید، اما برگشت از میانگین بهای قلم (۹۱٬۶۶۶) استفاده می‌کرد؛ با برگشت کامل ۲ واحد کسری، ۱۳۰۱ به‌جای صفر ‎−۱۶٬۶۶۷‎ می‌ماند و با StockValue صفر واگرا می‌شد. | تأیید و رفع شد | `sales.Return` سهم بهای برگشتی را با `recoveredCostShare` تجمعی و بر اساس ترکیب قلم (واحدهای کسری با نرخ موقت P، واحدهای واقعی به نسبت تجمعی از `costAmount − S×P`) حساب می‌کند؛ برگشت کامل دقیقاً `costAmount` را برمی‌گرداند. آزمون: `TestAUD034MixedFIFOReturnResolvesShortfallExact` (۱۳۰۱=۰، COGS خالص=۹۰۰٬۰۰۰). |
| AUD-035 | برگشت بیش از مقدار کسری در FIFO مخلوط: مقدار مازاد بر کسری وارد موجودی می‌شود اما ارزش آن با میانگین قدیم ۲۵۸٬۳۳۳ به‌جای ۲۷۰٬۰۰۰ ثبت می‌شد. | تأیید و رفع شد | با همان تخصیص تجمعی ترکیب قلم: سهم کسری ۲×۱۰۰٬۰۰۰ + سهم ۳ واحد واقعی ۳×۹۰٬۰۰۰ = ۴۷۰٬۰۰۰؛ موجودی ۳ واحد به ارزش ۲۷۰٬۰۰۰ و COGS خالص ۶۳۰٬۰۰۰. آزمون: `TestAUD035ReturnExceedsShortfall` برای هر دو روش MA و FIFO (تطبیق کامل با ۱۳۰۱ و مجموع COGS+موجودی). |
| AUD-036 | `StockOnHand` شرط `p.is_active = 1` داشت؛ کالای غیرفعالِ دارای موجودی از گزارش ارزش انبار حذف می‌شد، در حالی که مانده ۱۳۰۱ آن را نگه می‌داشت. همین فیلتر در `health-check` (`checkStockLedgerInvariant`) هم بود و ناسازگاری کاذب گزارش می‌داد. | تأیید و رفع شد | گزارش موجودی کالاهای غیرفعال با موجودی/ارزش غیرصفر را هم شامل می‌شود (`IsActive` در ردیف)، اما هشدار کمبود/پیشنهاد خرید فقط برای کالای فعال است؛ `health-check` ارزش همهٔ کالاها را جمع می‌زند. آزمون: `TestAUD036InactiveProductWithStockStaysInStockReport`. |
| AUD-037 | برگشت‌های چندمرحله‌ای FIFO مخلوط (۱، ۱، ۲، ۸ واحد): ارزش بازیافتی هر مرحله و مجموع مراحل باید دقیق بماند. | آزمون نگهبان افزوده شد (پس از رفع AUD-034/035 سبز است) | `TestAUD037FIFOMixedMultiStepReturns`؛ مراحل: ۱ واحد کسری (کسری ۱ باز)، ۱ واحد (کسری بسته، ۱۳۰۱=۰)، ۲ واحد (موجودی ۲×۱۸۰٬۰۰۰)، ۸ واحد (موجودی ۱۰×۹۰۰٬۰۰۰، COGS=۰). |
| AUD-038 | رفع کسری بدون مبنای بها با برگشت فروش باید `pending_valuations` را `cancelled` کند نه `pending` رها کند. | آزمون نگهبان افزوده شد | `TestAUD038PendingValuationCancelledByReturn`: `status=cancelled`، `resolved_quantity=2`، `resolved_at` ثبت، کسری `settled` با `returned_quantity=2`، موجودی صفر. |
| AUD-031 | برگشت خرید پس از فروش و ایجاد کسری جدید. | تأیید شد و درست کار می‌کند (نقص نبود) | آزمون: `TestAUD031PurchaseReturnAfterSaleSettlesCorrectly` — خرید ۱۰، فروش ۵، برگشت خرید ۷ (کسری ۲ با `RemovedValue=560000`)، خرید ۲@۹۰٬۰۰۰ (تسویه با تعدیل ۲۰٬۰۰۰)، ۱۳۰۱=۰ و COGS خالص=۴۲۰٬۰۰۰. |

**درس معماری این دور:** سهم بهای برگشتی نباید صرفاً از میانگین کل قلم بیاید؛ ثبت اولیهٔ
`cost_amount` ترکیبی از بهای واقعی واحدهای موجود و بهای موقت واحدهای کسری است. هر بازگشت
(و هر برگشت چندمرحله‌ای) باید با همین ترکیب و به روش تجمعی بازگردانده شود تا هم ۱۳۰۱ با
ارزش موجودی بخواند و هممجموع بازگشت‌ها در برگشت کامل دقیقاً برابر بهای ثبت‌شدهٔ قلم شود.

**نکتهٔ باز برای دور بعد (نیازمند تصمیم محصولی/حسابداری):** اگر کسری یک فروش پیش از
برگشت با خرید تسویه شده باشد، `recoveredCost` فعلی بر مبنای بهای ثبت‌شدهٔ قلم (نرخ موقت
P) است؛ ناوردای ۱۳۰۱ و مصرف کل هزینه حفظ می‌شود، اما ارزش واحدهای برگشتی با بهای واقعی
خرید تسویه (A) اختلاف دارد و سود دوره به همان اندازه جابه‌جا می‌شود. اصلاح آن نیازمند
سیاست صریح «ارزش برگشت پس از تسویه» و تخصیص تجمعی تسویه‌هاست؛ در این دور تغییر داده نشد
تا با قرارداد فعلی «بهای بازیافتی از فروش اصلی» ناسازگار نباشد.

---

## دور ششم ممیزی (۲۰۲۶-۱۲-۲۲) — تعدیل انبار و تسویهٔ کسری

| شناسه | یافته | وضعیت | رفع و آزمون |
|-------|--------|--------|-------------|
| AUD-040 | تعدیل ورودی انبار (`stockadj.Create` با `KindIn`/`Opening`) نتیجهٔ `cost.Receive` را نادیده می‌گرفت. اگر کسری موجودی باز وجود داشت، رسید آن را تسویه می‌کرد و `Settlement.Adjustment` تولید می‌شد، اما سند `inventory.revalued` ثبت نمی‌شد؛ در نتیجه ۱۳۰۱ با ارزش موجودی موتور اختلاف پیدا می‌کرد (مثلاً ۸۴۰٬۰۰۰ در برابر ۸۰۰٬۰۰۰، و برای بهای کمتر ۴۴۰٬۰۰۰ در برابر ۴۸۰٬۰۰۰) و سود دوره هم درست نبود. | تأیید و رفع شد | `stockadj` حالا `Settlement.Adjustment` را می‌گیرد و در صورت غیرصفر بودن، مثل خرید رویداد `inventory.revalued` (۵۰۰۱/۱۳۰۱) را در همان تراکنش ثبت می‌کند؛ هر دو حالت تعدیل مثبت و منفی تست شد. آزمون: `TestAUD040StockAdjustmentSettlesShortfallWithRevaluation`. |
| AUD-039 | `value = req.Quantity * req.UnitCost` در تعدیل ورودی بدون کنترل سرریز بود؛ مقادیر بزرگ می‌توانستند به مقدار مثبت نادرست بپیچند و هم ارزش انبار و هم سند حسابداری را خراب کنند. | تأیید و سخت‌سازی شد | `money.MulInt64` و خطای مشخص «حاصل‌ضرب مقدار و بهای واحد از محدوده مجاز بیشتر است». آزمون: `TestAUD039StockAdjustmentRejectsOverflow` با مقادیری که ضرب خام به مبلغ مثبت می‌پیچد. |

**نتیجه:** هر مسیری که مقدار موجودی را افزایش می‌دهد (خرید، تعدیل ورودی، برگشت فروش) باید اثر
تسویهٔ کسری را هم در موتور بهای تمام‌شده و هم در دفتر کل ثبت کند؛ در غیر این صورت ناوردای
«Σ StockValue == مانده ۱۳۰۱» در همان تراکنش می‌شکند.

---

## دور هفتم ممیزی (۲۰۲۶-۱۲-۲۲) — ارزش برگشت پس از تسویهٔ کسری (رفع نکتهٔ باز دور پنجم)

نکتهٔ باز دور پنجم (ارزش برگشت پس از تسویه با بهای واقعی A به‌جای نرخ موقت P) با
یک سیاست صریح حل و پیاده شد: برگشت ابتدا کسری باز را با نرخ موقت P رفع می‌کند
(همان واحدهایی که موتور resolve می‌کند)، سپس واحدهای کسریِ تسویه‌شده را به ترتیب
زمانی تسویه‌ها با بهای واقعی A برمی‌گرداند و در نهایت واحدهای واقعی را با سهم
تجمعی از `realCost = costAmount − S×P`. برای پیگیری بدون دوباره‌شماری، Migration
**0059** ستون `negative_stock_shortfalls.settled_returned_quantity` را افزود.

| شناسه | یافته | وضعیت | رفع و آزمون |
|-------|--------|--------|-------------|
| AUD-041 | پس از تسویهٔ کسری با خرید، برگشت واحدهای همان فروش با نرخ موقت اولیه (P) ارزش‌گذاری می‌شد نه بهای واقعی تسویه (A)؛ ناوردای ۱۳۰۱ حفظ می‌شد اما COGS و ارزش موجودی به اندازهٔ تعدیل تسویه جابه‌جا می‌شدند (نمونهٔ MA: موجودی ۱۶۰٬۰۰۰ به‌جای ۱۸۰٬۰۰۰ و COGS ۸۲۰٬۰۰۰ به‌جای ۸۰۰٬۰۰۰؛ نمونهٔ FIFO مخلوط: ۲۰۰٬۰۰۰ به‌جای ۱۹۰٬۰۰۰ و COGS ۸۹۰٬۰۰۰ به‌جای ۹۰۰٬۰۰۰). | تأیید و رفع شد | `returnedCostShare` جدید + `settledActualCost` (تسویه‌ها به ترتیب `settled_at, id` با تقسیم تجمعی داخل هر تسویه) و ستون `settled_returned_quantity` (Migration 0059). آزمون: `TestAUD041ReturnAfterSettlementUsesActualCost` با سه حالت `moving_average` (موجودی ۱۸۰٬۰۰۰/COGS ۸۰۰٬۰۰۰)، `fifo_mixed` (۱۹۰٬۰۰۰/۹۰۰٬۰۰۰) و `mixed_open_and_settled` (۱ واحد باز + ۱ تسویه‌شده + ۱ واقعی؛ موجودی ۱۷۰٬۰۰۰/COGS ۷۲۰٬۰۰۰ و `settled_returned_quantity=1`). |

**قاعدهٔ نهایی برگشت فروش:** ترتیب ارزش‌گذاری برگشت `open-shortfall(P) → settled-shortfall(A) → real(avg)`
است و مجموع برگشت کامل برابر `costAmount + Σ settlement_adjustments` می‌شود؛ بنابراین COGS
خالص، ارزش موجودی و مانده ۱۳۰۱ با بهای واقعی خرید هم‌خوان می‌مانند.

---

## دور هشتم ممیزی (۲۰۲۶-۱۲-۲۲) — دقت گزارش‌های فروش و انقضا

| شناسه | یافته | وضعیت | رفع و آزمون |
|-------|--------|--------|-------------|
| AUD-042 | گزارش فروش به تفکیک کالا (`SalesByProduct`) مقدار برگشت را اصلاً از `QuantitySold` کم نمی‌کرد (`retQty` خوانده می‌شد ولی استفاده نمی‌شد) و هر دو گزارش کالا/دسته (`SalesByProduct` و `ProfitByCategory`) مقدار فروش را در واحد پایه ولی مقدار برگشت را در واحد انتخابی جمع می‌زدند؛ برای فروش ۲ بستهٔ ۹۰۰ گرمی و برگشت ۱ بسته، مقدار خالص ۱۸۰۰ (کالا) و ۱۷۹۹ (دسته) به‌جای ۹۰۰ گرم نمایش داده می‌شد. | تأیید و رفع شد | Migration **0060** ستون `sales_return_items.return_quantity_base` را با backfill نسبت قلم فروش افزود؛ `sales.Return` مقدار پایه را در همان ستون ثبت می‌کند؛ هر دو گزارش از `return_quantity_base` استفاده می‌کنند و `SalesByProduct.QuantitySold = فروش پایه − برگشت پایه` است. آزمون: `TestAUD042ProductSalesReportUsesBaseReturnQuantity` (مقدار ۹۰۰ گرم، درآمد ۳۰۰٬۰۰۰/برگشت ۱۵۰٬۰۰۰/خالص ۱۵۰٬۰۰۰، COGS خالص ۹۰٬۰۰۰ در هر دو گزارش). |
| AUD-043 | `ExpiringSoon` ارزش انبار را همیشه از `cost_layers` می‌خواند؛ برای کالای میانگین موزون که لایهٔ FIFO ندارد، `StockValue` همیشه صفر بود. | تأیید و رفع شد | کوئری `cost_method` را می‌خواند و برای FIFO از `cost_layers` و برای میانگین موزون از `moving_average_values` مقدار می‌گیرد. آزمون: `TestAUD043ExpiringSoonStockValueForMovingAverage` (موجودی ۱۰×۵٬۰۰۰ → ارزش ۵۰٬۰۰۰). |

---

## دور نهم ممیزی (۲۰۲۶-۱۲-۲۲) — دقت گزارش پایان روز (Z-Report)

| شناسه | یافته | وضعیت | رفع و آزمون |
|-------|--------|--------|-------------|
| AUD-044 | `DayClosing` درآمد روز را فقط از حساب ۴۰۰۱ منهای ۴۱۰۱ (برگشت) حساب می‌کرد و تخفیف فروش (۴۱۰۲) را کنار می‌گذاشت؛ فروش ۳۰۰ با تخفیف ۵۰ و دریافت ۲۵۰، درآمد روز را ۳۰۰ و سود ناخالص را ۵۰ بیش از واقع نشان می‌داد. | تأیید و رفع شد | `accountNet` روز حالا ۴۱۰۲ را هم می‌گیرد و `Revenue = −۴۰۰۱ − ۴۱۰۱ − ۴۱۰۲` (هم‌راستا با `ProfitAndLoss`). آزمون: `TestAUD044DayClosingIncludesSalesDiscount` (درآمد ۲۵۰، سود ناخالص ‎−۹٬۷۵۰‎). |
| AUD-045 | کوئری هزینه‌های روز شرط `source_event_type <> 'fiscal_period.closed'` نداشت؛ در تاریخ پایان دوره که سند اختتامیه حساب‌های هزینه را صفر می‌کند، هزینه‌های روز ‎−۵٬۰۰۰‎ و سود خالص ‎+۵٬۰۰۰‎ کاذب نمایش داده می‌شد. | تأیید و رفع شد | شرط حذف سند اختتامیه به کوئری هزینه‌های `DayClosing` افزوده شد. آزمون: `TestAUD045DayClosingExcludesPeriodClosingEntry` (در تاریخ بستن: هزینه/درآمد/سود خالص روز = ۰). |
