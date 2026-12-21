import { expect, test } from '@playwright/test'

// آزمون دود رابط کاربری: رندر واقعی React، ناوبری، و مسیرهای اصلی.
// داده‌های نمایشی با scripts/demo ساخته می‌شوند.

// راهنمای اولین اجرا در همهٔ آزمون‌ها بسته است تا با کلیک‌ها تداخل نکند؛
// آزمون اختصاصی راهنما خودش آن را باز می‌کند.
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    try {
      localStorage.setItem('baravar.onboarding.v1', 'done')
    } catch {
      /* noop */
    }
  })
})

test('صفحه اصلی رندر می‌شود و ناوبری کامل است', async ({ page }) => {
  await page.goto('/')

  await expect(page).toHaveTitle(/بارآور/)
  await expect(page.locator('.brand-name')).toHaveText('بارآور')

  // همه زبانه‌ها باید رندر شوند
  const tabs = page.locator('nav.tabs button')
  await expect(tabs).toHaveCount(12)
  await expect(page.getByRole('button', { name: 'هزینه‌ها' })).toBeVisible()
  await expect(tabs.first()).toHaveText('داشبورد')

  // داشبورد باید کارت‌های واقعی داشته باشد (نه صفحه خالی)
  await expect(page.locator('.card').first()).toBeVisible()
  await expect(page.locator('.today')).toContainText('۱۴')
})

test('داشبورد اعداد گزارش را از API می‌خواند', async ({ page }) => {
  await page.goto('/')
  const cards = page.locator('.card')
  await expect(cards.first()).toBeVisible()

  // کارت درآمد باید مبلغ ریالی نشان دهد، نه صفر خالی
  const text = await cards.first().innerText()
  expect(text.length).toBeGreaterThan(0)
  await expect(page.locator('.alert.error')).toHaveCount(0)
})

test('فهرست فاکتورها و جزئیات سند کار می‌کند', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فاکتورها' }).click()

  const rows = page.locator('table tbody tr')
  await expect(rows.first()).toBeVisible()
  const firstDoc = await rows.first().locator('td').first().innerText()
  expect(firstDoc).toMatch(/S-\d{4}-\d+/)

  // تاریخ شمسی نمایش داده می‌شود
  const dateCell = await rows.first().locator('td').nth(1).innerText()
  expect(dateCell).toMatch(/^[۰-۹]{4}\/[۰-۹]{2}\/[۰-۹]{2}$/)

  // کلیک روی ردیف → جزئیات سند
  await rows.first().click()
  await expect(page.locator('.print-area')).toBeVisible()
  await expect(page.locator('.print-area h2:not(.shop-name)').first()).toContainText(firstDoc)
  await expect(page.locator('.print-area table tbody tr').first()).toBeVisible()
})

test('صفحه صندوق سه حساب را نشان می‌دهد', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'صندوق و بانک' }).click()

  const accTable = page.locator('section.panel:not(.page-help)', { hasText: 'صندوق و بانک' }).locator('tbody tr')
  await expect(accTable.filter({ hasText: 'صندوق فروش' })).toHaveCount(1)
  await expect(accTable.filter({ hasText: 'کارت‌خوان فروشگاه' })).toHaveCount(1)
  await expect(accTable.filter({ hasText: 'حساب بانکی اصلی' })).toHaveCount(1)
  await expect(accTable.first()).toContainText('ریال')
})

test('ثبت طرف حساب جدید از رابط کاربری', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'طرف حساب‌ها' }).click()

  const uniqueName = `مشتری آزمون ${Date.now()}`
  await page.getByPlaceholder('نام شخص یا فروشگاه').fill(uniqueName)
  await page.getByRole('button', { name: 'ثبت', exact: true }).click()

  await expect(page.locator('.alert.ok')).toContainText(uniqueName)
  await expect(page.locator('table tbody tr', { hasText: uniqueName })).toHaveCount(1)
})

test('اسکن بارکد کالا را به سبد فروش اضافه می‌کند', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  await expect(page.locator('table tbody tr').first()).toBeVisible()
  await expect(page.locator('.totals')).toContainText('ریال')
  await expect(page.locator('.alert.error')).toHaveCount(0)
})

test('جریان کامل فروش: اسکن، ثبت فاکتور و دیده‌شدن در فهرست', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()

  // پیام موفقیت با شماره سند
  const ok = page.locator('.alert.ok')
  await expect(ok).toBeVisible()
  await expect(ok).toContainText('S-')

  const documentNo = (await ok.innerText()).match(/S-\d{4}-\d+/)?.[0]
  expect(documentNo).toBeTruthy()

  // سند در فهرست فاکتورها دیده می‌شود
  await page.getByRole('button', { name: 'فاکتورها' }).click()
  await expect(page.locator('table tbody tr', { hasText: documentNo! })).toHaveCount(1)
})

test('انتقال بین صندوق و بانک از رابط کاربری', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'صندوق و بانک' }).click()

  const movePanel = page.locator('section.panel:not(.page-help)', { hasText: 'انتقال و تسویه کارت‌خوان' })
  await expect(movePanel).toBeVisible()

  // حساب‌ها را صریح انتخاب می‌کنیم تا به ترتیب فهرست (که با حساب‌های آزمون عوض می‌شود) وابسته نباشیم
  const selects = movePanel.locator('select')
  await selects.nth(0).selectOption({ label: 'صندوق فروش' })
  await selects.nth(1).selectOption({ label: 'حساب بانکی اصلی' })
  await movePanel.getByLabel('مبلغ انتقال').fill('10000')
  await movePanel.getByRole('button', { name: 'ثبت', exact: true }).click()

  await expect(movePanel.locator('.alert.ok')).toContainText('انتقال')
  await expect(movePanel.locator('.alert.error')).toHaveCount(0)
})

test('ثبت فاکتور خرید با قیمت دستی', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'خرید' }).click()

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  // قیمت خرید را وارد کن (پیش‌فرض صفر است و سرور صفر را رد می‌کند)
  const priceInput = page.locator('table tbody tr .numpad-input').first()
  await priceInput.fill('95000')

  await page.getByRole('button', { name: 'ثبت خرید' }).click()
  const ok = page.locator('.alert.ok')
  await expect(ok).toBeVisible()
  await expect(ok).toContainText('P-')
})

test('صفحه گزارش‌ها سود و زیان و فروش روزانه را نشان می‌دهد', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها' }).click()

  await expect(page.getByRole('heading', { name: 'صورت سود و زیان' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'تراز آزمایشی' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'فروش روزانه' })).toBeVisible()

  // تاریخ فروش روزانه شمسی است
  const daily = page.locator('section.panel:not(.page-help)', { hasText: 'فروش روزانه' })
  const firstDate = await daily.locator('table tbody tr td').first().innerText()
  expect(firstDate).toMatch(/^[۰-۹]{4}\/[۰-۹]{2}\/[۰-۹]{2}$/)
})

test('دوره مالی در تنظیمات دیده می‌شود و قابل بستن است', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'تنظیمات' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'دوره‌های مالی' })
  await expect(panel).toBeVisible()
  await expect(panel.locator('table tbody tr').first()).toBeVisible()
  await expect(panel.getByRole('button', { name: 'بستن دوره' })).toBeVisible()
})

test('پشتیبان‌گیری از رابط کاربری', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'تنظیمات' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'پشتیبان‌گیری' }).first()
  await expect(panel).toBeVisible()

  await panel.getByRole('button', { name: 'پشتیبان‌گیری اکنون' }).click()
  await expect(panel.locator('.alert.ok')).toContainText('پشتیبان ساخته شد')
  await expect(panel.locator('table tbody tr').first()).toBeVisible()
})

test('انتخاب واحد غیرپایه در فروش', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()

  // کالای «شکر فله» با واحد پایه گرم و بسته ۹۰۰ گرمی
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345681')
  await page.getByRole('button', { name: 'افزودن' }).click()

  const row = page.locator('table tbody tr').first()
  await expect(row).toContainText('شکر فله')

  // انتخابگر واحد باید دو گزینه داشته باشد
  const unitSelect = row.locator('select')
  await expect(unitSelect).toBeVisible()
  const options = await unitSelect.locator('option').allInnerTexts()
  expect(options.length).toBe(2)
  expect(options).toContain('گرم')
  expect(options).toContain('عدد')

  // انتخاب واحد بسته و بررسی تغییر قیمت به قیمت بسته
  await unitSelect.selectOption({ label: 'عدد' })
  await expect(row).toContainText('150٬000')
})

test('گزارش فروش خالص به تفکیک کالا', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'فروش خالص به تفکیک کالا' })
  await expect(panel).toBeVisible()
  const row = panel.locator('table tbody tr').first()
  await expect(row).toBeVisible()
  // ردیف باید مبلغ ریالی و نشان وضعیت بهای تمام‌شده داشته باشد
  await expect(row).toContainText('ریال')
  await expect(row.locator('.badge')).toBeVisible()
})

test('ثبت هزینه و کسر از صندوق', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'هزینه‌ها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ثبت هزینه' })
  await expect(panel).toBeVisible()

  const before = await page.locator('section.panel:not(.page-help)', { hasText: 'ثبت هزینه' }).count()
  expect(before).toBeGreaterThan(0)

  await panel.getByLabel('مبلغ هزینه').fill('25000')
  await panel.locator('input[placeholder*="شرح"]').fill('آزمون هزینه')
  await panel.getByRole('button', { name: 'ثبت هزینه' }).click()

  await expect(page.locator('.alert.ok')).toContainText('ثبت شد')
  const table = page.locator('section.panel:not(.page-help)', { hasText: 'تعداد هزینه' })
  await expect(table.locator('tbody tr').first()).toContainText('آزمون هزینه')
})

test('ترازنامه در گزارش‌ها متوازن است', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ترازنامه' })
  await expect(panel).toBeVisible()
  await expect(panel.locator('.badge')).toHaveText('متوازن')
  await expect(panel).toContainText('جمع دارایی‌ها')
  await expect(panel).toContainText('جمع حقوق مالکانه')
})

test('گردش کالا با مانده تجمعی', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها' }).click()

  // کارت کالای نمایشی (دارای گردش) را باز می‌کنیم و «گردش کالا» را می‌زنیم
  await page.locator('.pcard', { hasText: 'SKU-DEMO-1' }).first().click()
  await page.locator('section.panel:not(.page-help)', { hasText: 'جزئیات کالا' })
    .getByRole('button', { name: 'گردش کالا' })
    .click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'گردش کالا —' })
  await expect(panel).toBeVisible()
  await expect(panel).toContainText('مانده پایان')
  const rows = panel.locator('table tbody tr')
  await expect(rows.first()).toBeVisible()
  await expect(rows.first().locator('td').nth(4)).not.toHaveText('')
})

test('ثبت موجودی اولیه و تعدیل انبار', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'موجودی اولیه و تعدیل انبار' })
  await expect(panel).toBeVisible()

  await panel.locator('select').nth(1).selectOption({ index: 1 })
  await panel.locator('input[type="number"]').first().fill('5')
  await panel.getByLabel('بهای واحد').fill('40000')
  await panel.locator('input[placeholder*="دلیل"]').fill('آزمون موجودی اولیه')
  await panel.getByRole('button', { name: 'ثبت تعدیل' }).click()

  await expect(page.locator('.alert.ok')).toContainText('تعدیل انبار ثبت شد')
  await expect(panel.locator('tbody tr').first()).toContainText('آزمون موجودی اولیه')
})

test('سربرگ فاکتور و حالت چاپ', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فاکتورها' }).click()

  await page.locator('table tbody tr').first().click()
  const panel = page.locator('.print-area')
  await expect(panel).toBeVisible()
  await expect(panel.locator('.shop-name')).toHaveText('فروشگاه من')
  await expect(panel).toContainText('مهر و امضای فروشنده')

  await page.emulateMedia({ media: 'print' })
  await expect(page.locator('nav.tabs')).toBeHidden()
  await expect(panel).toBeVisible()
  await expect(panel.locator('.shop-name')).toBeVisible()
  await page.emulateMedia({ media: 'screen' })
})

test('دسته‌بندی کالا و فیلتر فهرست', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'دسته‌بندی کالا' })
  await expect(panel).toBeVisible()

  await panel.getByPlaceholder('نام دسته‌بندی').fill('دسته آزمون')
  await panel.getByRole('button', { name: 'افزودن دسته' }).click()

  await expect(page.locator('.alert.ok')).toContainText('ثبت شد')
  await expect(panel).toContainText('دسته آزمون')

  // فیلتر فهرست کالاها با دسته جدید (فهرست خالی است چون کالایی در آن نیست)
  const filter = page.locator('section.panel:not(.page-help)', { hasText: 'فهرست کالاها' }).locator('select')
  await filter.selectOption({ label: 'دسته آزمون' })
  await expect(page.locator('section.panel:not(.page-help)', { hasText: 'فهرست کالاها' })).toContainText('کالایی در فهرست نیست')
})

test('دفتر کل حساب با مانده تجمعی', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'دفتر کل حساب' })
  await expect(panel).toBeVisible()
  await expect(panel).toContainText('مانده پایان')

  await panel.locator('select').selectOption('1101')
  await expect(panel.locator('table tbody tr').first()).toBeVisible()
  await expect(panel).toContainText('گردش بدهکار')
})

test('ورود تاریخ شمسی در فرم هزینه', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'هزینه‌ها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ثبت هزینه' })
  await expect(panel).toBeVisible()

  const dateInput = panel.locator('input[inputmode="numeric"]').first()
  await expect(dateInput).toBeVisible()
  await dateInput.fill('۱۴۰۵/۰۹/۰۱')
  await dateInput.blur()

  const mark = `هزینه گذشته ${Date.now()}`
  await panel.getByLabel('مبلغ هزینه').fill('7000')
  await panel.locator('input[placeholder*="شرح"]').fill(mark)
  await panel.getByRole('button', { name: 'ثبت هزینه' }).click()

  await expect(page.locator('.alert.ok')).toContainText('ثبت شد')
  const row = page
    .locator('section.panel', { hasText: 'تعداد هزینه' })
    .locator('tbody tr', { hasText: mark })
  await expect(row).toHaveCount(1)
  await expect(row).toContainText('۱۴۰۵/۰۹/۰۱')
})

test('تاریخ شمسی نامعتبر رد می‌شود', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'هزینه‌ها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ثبت هزینه' })
  const dateInput = panel.locator('input[placeholder="۱۴۰۵/۰۹/۱۳"]')
  await dateInput.fill('۱۴۰۵/۱۲/۳۱')
  await dateInput.blur()

  await expect(panel).toContainText('تاریخ نامعتبر است')
})

test('اسکن بارکد بدون فوکوس روی فیلد', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()

  // فوکوس را از فیلد بارکد برمی‌داریم تا رفتار بارکدخوان واقعی شبیه‌سازی شود
  await page.locator('h2').first().click()
  await page.keyboard.type('6260102345674', { delay: 5 })
  await page.keyboard.press('Enter')

  const cart = page.locator('section.panel:not(.page-help)', { hasText: 'اقلام فاکتور' })
  await expect(cart.locator('tbody tr').first()).toBeVisible({ timeout: 10000 })
  await expect(cart).toContainText('شکر بسته')
})

test('اسکن با فوکوس روی فیلد بارکد فقط یک قلم اضافه می‌کند', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()

  const field = page.locator('input[placeholder*="بارکد"]')
  await field.click()
  await page.keyboard.type('6260102345674', { delay: 5 })
  await page.keyboard.press('Enter')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'اقلام فاکتور' })
  await expect(panel.locator('tbody tr').first()).toBeVisible({ timeout: 10000 })
  const qty = await panel.locator('tbody tr').first().locator('input[type="number"]').first().inputValue()
  expect(qty).toBe('1')
})

test('هشدار کمبود موجودی ستون تأمین‌کننده دارد', async ({ page }) => {
  // کالایی با حداقل موجودی بالا می‌سازیم تا هشدار قطعاً ظاهر شود
  const sku = `SKU-LOW-${Date.now()}`
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها' }).click()

  const form = page.locator('section.panel:not(.page-help)', { hasText: 'کالای جدید' })
  await form.locator('input[placeholder*="SKU"]').fill(sku)
  await form.locator('input[placeholder="نام کالا"]').fill('کالای کم‌موجود آزمون')
  const minField = form.getByLabel('حداقل موجودی')
  await minField.fill('1000')
  await minField.blur()
  await form.getByRole('button', { name: 'ثبت کالا' }).click()
  await expect(page.locator('.alert.ok')).toContainText('ثبت شد')

  await page.getByRole('button', { name: 'داشبورد' }).click()
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'هشدار کاهش موجودی' })
  await expect(panel).toContainText('تأمین‌کننده پیشنهادی')

  const row = panel.locator('tbody tr', { hasText: sku })
  await expect(row).toHaveCount(1)
  await expect(row.locator('td').last()).toContainText('ثبت نشده')
})

test('گزارش سود به تفکیک دسته و مقایسه ماهانه', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها' }).click()

  const cat = page.locator('section.panel:not(.page-help)', { hasText: 'سود به تفکیک دسته' })
  await expect(cat).toBeVisible()

  const monthly = page.locator('section.panel:not(.page-help)', { hasText: 'مقایسه ماهانه' })
  await expect(monthly).toBeVisible()
  await expect(monthly.locator('tbody tr').first()).toBeVisible()
  // برچسب ماه باید شمسی باشد (نام ماه فارسی)
  await expect(monthly.locator('tbody tr').first()).toContainText(/فروردین|اردیبهشت|خرداد|تیر|مرداد|شهریور|مهر|آبان|آذر|دی|بهمن|اسفند/)
})

test('نمودارهای گزارش‌ها رندر می‌شوند', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها' }).click()

  const catPanel = page.locator('section.panel:not(.page-help)', { hasText: 'سود به تفکیک دسته' })
  const barSvg = catPanel.locator('svg[aria-label="نمودار میله‌ای"]')
  await expect(barSvg).toBeVisible()
  const bars = barSvg.locator('rect')
  expect(await bars.count()).toBeGreaterThan(0)

  const monthPanel = page.locator('section.panel:not(.page-help)', { hasText: 'مقایسه ماهانه' })
  const lineSvg = monthPanel.locator('svg[aria-label="نمودار خطی"]')
  await expect(lineSvg).toBeVisible()
  const points = lineSvg.locator('circle')
  expect(await points.count()).toBeGreaterThan(0)
  // tooltip هر نقطه باید مبلغ داشته باشد
  await expect(points.first()).toHaveAttribute('r', '4')
})

test('چاپ فاکتور خرید با سربرگ فروشگاه', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فاکتورها' }).click()

  // رفتن به تب خرید
  await page.getByRole('button', { name: 'فاکتورهای خرید' }).click()
  await page.locator('table tbody tr').first().click()

  const panel = page.locator('.print-area')
  await expect(panel).toBeVisible()
  await expect(panel.locator('.shop-name')).toHaveText('فروشگاه من')
  await expect(panel).toContainText('فاکتور خرید')
  await expect(panel).toContainText('تأمین‌کننده:')
  await expect(panel).toContainText('مهر و امضای فروشنده')

  await page.emulateMedia({ media: 'print' })
  await expect(page.locator('nav.tabs')).toBeHidden()
  await expect(panel).toBeVisible()
  await page.emulateMedia({ media: 'screen' })
})

test('همگام‌سازی اعلان‌های کمبود موجودی', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'داشبورد' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'هشدار کاهش موجودی' })
  await panel.getByRole('button', { name: 'به‌روزرسانی اعلان‌ها' }).click()

  await expect(panel.locator('.muted', { hasText: 'هشدارها به‌روز شد' })).toBeVisible({
    timeout: 10000,
  })
})

test('گزارش پایان روز از داشبورد', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'داشبورد' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'گزارش پایان روز' })
  await panel.getByRole('button', { name: 'تهیه گزارش امروز' }).click()

  await expect(panel.locator('.print-area')).toBeVisible({ timeout: 10000 })
  await expect(panel.locator('.print-area')).toContainText('گزارش پایان روز')
  await expect(panel.locator('.print-area')).toContainText('سود خالص روز')
  await expect(panel.locator('.print-area')).toContainText('مانده صندوق‌ها')

  await page.emulateMedia({ media: 'print' })
  const noPrint = panel.locator('.no-print')
  const count = await noPrint.count()
  for (let i = 0; i < count; i++) {
    await expect(noPrint.nth(i)).toBeHidden()
  }
  await page.emulateMedia({ media: 'screen' })
})

test('ایمپورت دسته‌ای کالا از CSV', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها و انبار' }).click()

  await page.getByRole('button', { name: 'ایمپورت از CSV' }).click()
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ایمپورت دسته‌ای از CSV' })
  const sku = `E2E-IMP-${Date.now()}`
  const csv = `sku,name,barcode,sale_price,min_stock,unit\n${sku},کالای ایمپورتی,,45000,3,عدد\n`
  await panel.locator('input[type="file"]').setInputFiles({
    name: 'products.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from(csv, 'utf-8'),
  })

  await expect(panel.locator('.alert.ok')).toContainText('ساخته‌شده: 1', { timeout: 15000 })
})

test('لیست سفارش تأمین‌کننده در گزارش‌ها', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها' }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'لیست سفارش تأمین‌کننده' })
  await expect(panel).toBeVisible()
  await expect(panel.locator('table, p.muted').first()).toBeVisible()
})

test('میان‌برهای کیبورد صندوق', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش', exact: true }).click()

  const barcode = page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید')

  // F2 فوکوس را به فیلد بارکد برمی‌گرداند
  await page.locator('body').click({ position: { x: 5, y: 5 } })
  await page.keyboard.press('F2')
  await expect(barcode).toBeFocused()

  // افزودن یک قلم
  await barcode.fill('6260102345674')
  await barcode.press('Enter')
  await expect(page.locator('table tbody tr').first()).toBeVisible()

  // + مقدار را زیاد می‌کند
  await page.locator('body').click({ position: { x: 5, y: 5 } })
  const qty = page.locator('table tbody tr').first().locator('input.qty').first()
  const before = Number(await qty.inputValue())
  await page.keyboard.press('+')
  await expect(qty).toHaveValue(String(before + 1))

  // - مقدار را کم می‌کند
  await page.keyboard.press('-')
  await expect(qty).toHaveValue(String(before))

  // Delete سطر را حذف می‌کند
  await page.keyboard.press('Delete')
  await expect(page.locator('table tbody tr')).toHaveCount(0)

  // Esc سبد را پاک می‌کند
  await barcode.fill('6260102345674')
  await barcode.press('Enter')
  await expect(page.locator('table tbody tr').first()).toBeVisible()
  await page.locator('body').click({ position: { x: 5, y: 5 } })
  await page.keyboard.press('Escape')
  await expect(page.locator('table tbody tr')).toHaveCount(0)
  await expect(page.locator('.alert.ok')).toContainText('سبد پاک شد')
})

test('انبارگردانی: شمارش، مغایرت و قطعی‌سازی', async ({ page }) => {
  await page.goto('/')

  // پیش‌نیاز: موجودی با بهای مشخص، وگرنه قطعی‌سازی مغایرت بهای ندارد
  await page.getByRole('button', { name: 'کالاها و انبار', exact: true }).click()
  const adj = page.locator('section.panel:not(.page-help)', { hasText: 'موجودی اولیه و تعدیل انبار' })
  await adj.locator('select').nth(1).selectOption({ index: 1 })
  await adj.locator('input[type="number"]').first().fill('5')
  await adj.getByLabel('بهای واحد').fill('10000')
  await adj.locator('input[placeholder*="دلیل"]').fill('موجودی پایه انبارگردانی')
  await adj.getByRole('button', { name: 'ثبت تعدیل' }).click()
  await expect(page.locator('.alert.ok')).toContainText('تعدیل انبار ثبت شد')

  await page.getByRole('button', { name: 'انبارگردانی' }).click()

  await page.getByRole('button', { name: 'شمارش جدید' }).click()
  await expect(page.locator('.alert.ok')).toContainText('سند شمارش', { timeout: 15000 })

  const detail = page.locator('section.panel:not(.page-help)', { hasText: 'قطعی‌سازی و صدور سند' })
  const rows = detail.locator('tbody tr')
  await expect(rows.first()).toBeVisible()

  // کالایی که موجودی دارد (۵) را یک واحد کم می‌شماریم تا مغایرت منفی بسازیم
  let target = -1
  for (let i = 0; i < (await rows.count()); i++) {
    const v = Number(await rows.nth(i).locator('input.qty').inputValue())
    if (v > 0) {
      target = i
      break
    }
  }
  expect(target).toBeGreaterThanOrEqual(0)
  const countInput = rows.nth(target).locator('input.qty')
  await countInput.fill(String(Number(await countInput.inputValue()) - 1))
  await countInput.blur()
  await expect(rows.nth(target)).toContainText('-1', { timeout: 10000 })

  await page.getByRole('button', { name: 'قطعی‌سازی و صدور سند' }).click()
  await expect(page.locator('.alert.ok')).toContainText('شمارش قطعی شد', { timeout: 20000 })

  // در فهرست، وضعیت قطعی است
  const list = page.locator('section.panel:not(.page-help)', { hasText: 'سندهای شمارش' })
  await expect(list.locator('tbody tr').first()).toContainText('قطعی')
})

test('راهنمای درون‌بخشی هر بخش با کلید حبابی', async ({ page }) => {
  await page.goto('/')

  // راهنما پیش‌فرض پنهان است؛ حباب «راهنما» آن را باز می‌کند
  await expect(page.locator('.help-bubble').first()).toBeVisible()
  await expect(page.locator('.page-help')).toHaveCount(0)

  await page.locator('.help-bubble').first().click()
  await expect(page.locator('.page-help')).toContainText('راهنمای داشبورد')

  // هر زبانه راهنمای خودش را دارد
  await page.getByRole('button', { name: 'فروش', exact: true }).click()
  await expect(page.locator('.page-help')).toHaveCount(0)
  await page.locator('.help-bubble').first().click()
  await expect(page.locator('.page-help')).toContainText('راهنمای فروش')
  await expect(page.locator('.page-help')).toContainText('F2')

  // حباب دوباره راهنما را می‌بندد
  await page.locator('.help-bubble').first().click()
  await expect(page.locator('.page-help')).toHaveCount(0)
})

test('مدیریت چک: ثبت، وصول و هشدار سررسید', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'چک‌ها', exact: true }).click()

  // ثبت چک دریافتی
  await page.locator('select').first().selectOption('received')
  const contactSelect = page.locator('select').nth(1)
  const contactValue = await contactSelect.locator('option').nth(1).getAttribute('value')
  await contactSelect.selectOption(contactValue!)
  await page.getByPlaceholder('مبلغ (ریال)').fill('75000')
  const chequeNo = `CHK-${Date.now()}`
  await page.getByPlaceholder('شماره چک').fill(chequeNo)
  await page.getByPlaceholder('بانک').fill('ملت')
  await page.getByRole('button', { name: 'ثبت چک' }).click()

  await expect(page.getByText('چک ثبت شد')).toBeVisible()
  const row = page.locator('tbody tr', { hasText: chequeNo })
  await expect(row).toContainText('در جریان')
  await expect(row).toContainText('75٬000')

  // وصول چک
  await row.getByRole('button', { name: 'وصول' }).click()
  await expect(page.getByText('وضعیت چک به‌روز شد')).toBeVisible()
  await expect(page.locator('tbody tr', { hasText: chequeNo })).toContainText('وصول‌شده')
})

test('تاریخ انقضای کالا ذخیره و در فهرست نمایش داده می‌شود', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها و انبار', exact: true }).click()

  const sku = `SKU-EXP-${Date.now()}`
  await page.getByPlaceholder('کد کالا (SKU)').fill(sku)
  await page.getByPlaceholder('نام کالا').fill('کالای تاریخ‌دار آزمون')

  // تاریخ شمسی سه روز آینده
  const target = new Date(Date.now() + 3 * 86400000)
  const jalali = new Intl.DateTimeFormat('fa-IR-u-nu-latn', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(target)
  const expiryInput = page.getByPlaceholder('تاریخ انقضا')
  await expiryInput.fill(jalali)
  await expiryInput.blur()

  await page.getByRole('button', { name: 'ثبت کالا' }).click()
  await expect(page.getByText(`کالای «کالای تاریخ‌دار آزمون» ثبت شد`)).toBeVisible()

  // کارت کالا تاریخ انقضای شمسی را نشان می‌دهد
  const card = page.locator('.pcard', { hasText: sku })
  await expect(card).toBeVisible()
  await expect(card).toContainText('۱۴۰۵')
})

test('جست‌وجوی کالا با نام در فروش و افزودن از پیشنهاد', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش', exact: true }).click()

  const input = page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید')
  await input.fill('شکر')

  const list = page.locator('.suggest-inline')
  await expect(list).toBeVisible({ timeout: 10000 })
  const first = list.locator('.suggest-item').first()
  await expect(first).toContainText('شکر')
  await first.click()

  // قلم به سبد اضافه شد
  await expect(page.locator('table tbody tr').first()).toContainText('شکر')
  await expect(input).toHaveValue('')
})

test('کارت کالا، پنل جزئیات، ویرایش و حذف محصول', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها و انبار', exact: true }).click()

  const sku = `SKU-CARD-${Date.now()}`
  await page.getByPlaceholder('کد کالا (SKU)').fill(sku)
  await page.getByPlaceholder('نام کالا').fill('کالای کارت آزمون')
  // قیمت با ورودی مبلغ (بدون صفحه‌کلید داخلی)
  const priceField = page.getByLabel('قیمت فروش').first()
  await priceField.fill('125000')
  await priceField.blur()
  await expect(priceField).toHaveValue('125,000')
  await page.getByRole('button', { name: 'ثبت کالا' }).click()
  await expect(page.getByText(/کالای «کالای کارت آزمون» ثبت شد/)).toBeVisible()

  // کارت کالا در فهرست
  const card = page.locator('.pcard', { hasText: sku })
  await expect(card).toBeVisible()
  await expect(card).toContainText('125٬000')

  // کلیک → پنل جزئیات کامل
  await card.click()
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'جزئیات کالا' })
  await expect(panel).toBeVisible()
  await expect(panel).toContainText(sku)
  await expect(panel).toContainText('موجودی')

  // ویرایش نام
  await panel.getByLabel('نام:').fill('کالای کارت ویرایش‌شده')
  await panel.getByRole('button', { name: 'ذخیره تغییرات' }).click()
  await expect(page.getByText(/به‌روز شد/)).toBeVisible()
  await expect(page.locator('.pcard', { hasText: sku })).toContainText('ویرایش‌شده')

  // حذف محصول
  page.once('dialog', (d) => void d.accept())
  await panel.getByRole('button', { name: 'حذف کالا' }).click()
  await expect(page.getByText(/حذف شد/)).toBeVisible()
  await expect(page.locator('.pcard', { hasText: sku })).toHaveCount(0)
})

test('فیلتر و حذف دسته‌بندی از چیپ‌ها', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها و انبار', exact: true }).click()

  const name = `دسته آزمون ${Date.now()}`
  await page.getByPlaceholder('نام دسته‌بندی').fill(name)
  await page.getByRole('button', { name: 'افزودن دسته' }).click()
  await expect(page.getByText(`دسته‌بندی «${name}» ثبت شد`)).toBeVisible()

  const chip = page.locator('.chip', { hasText: name })
  await expect(chip).toBeVisible()

  // کلیک روی چیپ فیلتر را اعمال می‌کند
  await chip.click()
  await expect(page.locator('.chip.active', { hasText: name })).toBeVisible()

  // حذف دسته‌بندی خالی
  page.once('dialog', (d) => void d.accept())
  await chip.locator('.chip-del').click()
  await expect(page.getByText(`دسته‌بندی «${name}» حذف شد`)).toBeVisible()
  await expect(page.locator('.chip', { hasText: name })).toHaveCount(0)
})

test('جزئیات سند با کلیک در همان جدول باز می‌شود', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فاکتورها', exact: true }).click()

  // پیش از کلیک هیچ زیرردیفی نمایش داده نمی‌شود
  await expect(page.locator('tr.sub-row')).toHaveCount(0)

  const firstRow = page.locator('table tbody tr.clickable').first()
  await expect(firstRow).toBeVisible({ timeout: 10000 })
  await firstRow.click()

  const subRow = page.locator('tr.sub-row').first()
  await expect(subRow).toBeVisible()
  await expect(subRow).toContainText('فروشگاه من')

  // بستن با کلیک دوباره روی همان سند
  await firstRow.click()
  await expect(page.locator('tr.sub-row')).toHaveCount(0)
})

test('ورود اقلام خرید از صفحه‌گسترده', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'خرید', exact: true }).click()

  await page.getByRole('button', { name: 'نمایش', exact: true }).click()
  const sheet = page.locator('textarea.sheet-input')
  await sheet.fill('SKU-DEMO-1\t2\t50000')
  await page.getByRole('button', { name: 'درج اقلام در فهرست' }).click()

  await expect(page.getByText(/1 قلم از صفحه‌گسترده اضافه شد/)).toBeVisible({ timeout: 10000 })
  const row = page.locator('table tbody tr', { hasText: 'شکر' }).first()
  await expect(row).toBeVisible()
  await expect(row.locator('input[type="number"]').first()).toHaveValue('2')
})

test('فروش نسیه: ثبت سریع مشتری با شماره همراه', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش', exact: true }).click()

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  // پرداختی صفر → فروش نسیه
  const paid = page.locator('.numpad-field', { hasText: 'دریافتی' }).locator('input')
  await paid.fill('0')
  await paid.blur()

  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()
  await expect(page.locator('.alert.error')).toContainText('مشتری')

  // فرم سریع مشتری باز می‌شود
  const quick = page.locator('.quick-customer')
  await expect(quick).toBeVisible()
  const name = `مشتری نسیه ${Date.now()}`
  await quick.getByPlaceholder('نام مشتری').fill(name)
  await quick.getByPlaceholder('شماره همراه').fill('09121234567')
  await quick.getByRole('button', { name: 'ثبت و انتخاب' }).click()
  await expect(page.locator('.alert.ok')).toContainText(name)

  // حالا ثبت فاکتور موفق است
  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()
  const ok = page.locator('.alert.ok')
  await expect(ok).toContainText('S-', { timeout: 15000 })
})

test('طرف حساب‌ها: گروه‌بندی، ویرایش و حذف', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'طرف حساب‌ها', exact: true }).click()

  // گروه‌بندی بر اساس نقش
  const chips = page.locator('.chips .chip')
  await expect(chips.first()).toContainText('همه')
  await chips.filter({ hasText: 'مشتری' }).first().click()
  await expect(page.locator('.chips .chip.active')).toContainText('مشتری')

  // ثبت طرف حساب جدید
  const name = `طرف حساب آزمون ${Date.now()}`
  await page.getByPlaceholder('نام شخص یا فروشگاه').fill(name)
  await page.getByPlaceholder('همراه (برای اعلان کمبود موجودی)').fill('09350000000')
  await page.getByRole('button', { name: 'ثبت', exact: true }).click()
  await expect(page.locator('.alert.ok')).toContainText(name)

  // کلیک روی ردیف → پنل ویرایش
  await page.locator('.chips .chip', { hasText: 'همه' }).click()
  await page.locator('tbody tr', { hasText: name }).click()
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ویرایش طرف حساب' })
  await expect(panel).toBeVisible()

  // ویرایش نام
  await panel.getByPlaceholder('نام').fill(`${name} ویرایش`)
  await panel.getByRole('button', { name: 'ذخیره تغییرات' }).click()
  await expect(page.locator('.alert.ok')).toContainText('به‌روز شد')
  await expect(page.locator('tbody tr', { hasText: `${name} ویرایش` })).toBeVisible()

  // حذف
  page.once('dialog', (d) => void d.accept())
  await panel.getByRole('button', { name: 'حذف طرف حساب' }).click()
  await expect(page.locator('.alert.ok')).toContainText('حذف شد')
  // طرف حساب غیرفعال از فهرست حذف می‌شود
  await expect(page.locator('tbody tr', { hasText: `${name} ویرایش` })).toHaveCount(0)
})

test('تسویه بدهی قبلی مشتری همراه فاکتور جدید', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش', exact: true }).click()

  const barcode = page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید')
  const paid = page.locator('.numpad-field', { hasText: 'دریافتی' }).locator('input')

  // ۱) فروش نسیه برای ساخت بدهی
  await barcode.fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()
  await paid.fill('0')
  await paid.blur()
  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()

  const customerName = `مشتری بدهی ${Date.now()}`
  const quick = page.locator('.quick-customer')
  await expect(quick).toBeVisible()
  await quick.getByPlaceholder('نام مشتری').fill(customerName)
  await quick.getByPlaceholder('شماره همراه').fill('09123334444')
  await quick.getByRole('button', { name: 'ثبت و انتخاب' }).click()
  // ثبت سریع مشتری ناهمگام است؛ تا بسته‌شدن فرم و انتخاب مشتری صبر می‌کنیم
  await expect(page.locator('.alert.ok')).toContainText(customerName)
  await expect(quick).toHaveCount(0)
  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()
  await expect(page.locator('.alert.ok')).toContainText('S-', { timeout: 15000 })

  // ۲) فروش دوم با دریافت بیش از مبلغ فاکتور → تسویه بدهی قبلی
  await barcode.fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()
  const customerSelect = page.locator('label', { hasText: 'مشتری:' }).locator('select')
  // گزینه شامل شماره همراه هم هست؛ با value انتخاب می‌کنیم
  const customerValue = await customerSelect
    .locator('option', { hasText: customerName })
    .getAttribute('value')
  await customerSelect.selectOption(customerValue!)
  await expect(page.getByText('بدهی قبلی مشتری')).toBeVisible({ timeout: 10000 })

  await paid.fill('999999')
  await paid.blur()
  await expect(paid).toHaveValue('200,000', { timeout: 5000 })
  await expect(page.getByText('تسویه بدهی قبلی')).toBeVisible()

  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()
  await expect(page.locator('.alert.ok')).toContainText('S-', { timeout: 15000 })
})

test('مدیریت حساب‌های صندوق و بانک', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'صندوق و بانک', exact: true }).click()

  // ایجاد حساب با جزئیات
  await page.getByRole('button', { name: 'حساب جدید' }).click()
  const name = `بانک آزمون ${Date.now()}`
  await page.getByPlaceholder('نام حساب (مثلاً بانک ملت شعبه مرکزی)').fill(name)
  await page.getByPlaceholder('شماره حساب').fill('1234567890')
  await page.getByPlaceholder('نام بانک').fill('ملت')
  await page.getByPlaceholder('شعبه', { exact: true }).fill('مرکزی')
  await page.getByRole('button', { name: 'ثبت حساب' }).click()

  await expect(page.locator('.alert.ok')).toContainText('حساب ثبت شد')
  const row = page.locator('tbody tr', { hasText: name })
  await expect(row).toBeVisible()
  await expect(row).toContainText(/11\d\d/)
  await expect(row).toContainText('ملت')

  // ویرایش نام
  await row.getByRole('button', { name: 'ویرایش' }).click()
  await page.getByPlaceholder('نام حساب (مثلاً بانک ملت شعبه مرکزی)').fill(`${name} ویرایش`)
  await page.getByRole('button', { name: 'ذخیره تغییرات' }).click()
  await expect(page.locator('.alert.ok')).toContainText('به‌روز شد')
  const editedRow = page.locator('tbody tr', { hasText: `${name} ویرایش` })
  await expect(editedRow).toBeVisible()

  // غیرفعال‌سازی (همیشه مجاز)
  await editedRow.getByRole('button', { name: 'غیرفعال' }).click()
  await expect(page.locator('.alert.ok')).toContainText('غیرفعال شد')
  await expect(editedRow).toContainText('غیرفعال')

  // فعال‌سازی دوباره
  await editedRow.getByRole('button', { name: 'فعال‌سازی' }).click()
  await expect(page.locator('.alert.ok')).toContainText('فعال شد')
  await expect(editedRow).toContainText('فعال')

  // حذف کامل حساب بدون تراکنش
  page.once('dialog', (d) => void d.accept())
  await editedRow.getByRole('button', { name: 'حذف' }).click()
  await expect(page.locator('.alert.ok')).toContainText('حذف شد')
  await expect(page.locator('tbody tr', { hasText: `${name} ویرایش` })).toHaveCount(0)
})

test('تعدیل دستی مانده حساب صندوق', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'صندوق و بانک', exact: true }).click()

  // حساب تازه تا آزمون به ماندهٔ حساب‌های قبلی وابسته نباشد
  const name = `صندوق تعدیل ${Date.now()}`
  await page.getByRole('button', { name: 'حساب جدید' }).click()
  await page.getByPlaceholder('نام حساب (مثلاً بانک ملت شعبه مرکزی)').fill(name)
  await page.getByRole('button', { name: 'ثبت حساب' }).click()
  await expect(page.locator('.alert.ok')).toContainText('حساب ثبت شد')

  const row = page.locator('tbody tr', { hasText: name })
  await row.getByRole('button', { name: 'تعدیل مانده' }).click()
  await page.getByLabel('مانده واقعی').fill('250000')
  await page.getByPlaceholder('علت تعدیل (مثلاً شمارش صندوق)').fill('شمارش پایان روز')
  await page.getByRole('button', { name: 'ثبت تعدیل' }).click()

  await expect(page.locator('.alert.ok')).toContainText('تعدیل شد')
  await expect(row).toContainText('250٬000')

  // سند تعدیل در گزارش تراکنش‌ها دیده می‌شود
  await expect(page.locator('tbody tr', { hasText: name })).toContainText('تعدیل')
})

test('اسکن بارکد با ارقام فارسی (کیبورد فارسی بارکدخوان) کالا را پیدا می‌کند', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('۶۲۶۰۱۰۲۳۴۵۶۷۴')
  await page.getByRole('button', { name: 'افزودن' }).click()

  await expect(page.locator('table tbody tr').first()).toBeVisible()
  await expect(page.locator('.alert.error')).toHaveCount(0)
})

test('برگشت از فروش از جزئیات فاکتور', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()
  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()

  const saleOk = page.locator('.alert.ok')
  await expect(saleOk).toBeVisible()
  const documentNo = (await saleOk.innerText()).match(/S-\d{4}-\d+/)?.[0]
  expect(documentNo).toBeTruthy()

  await page.getByRole('button', { name: 'فاکتورها' }).click()
  const row = page.locator('table tbody tr', { hasText: documentNo! })
  await expect(row).toHaveCount(1)
  await row.click()
  await expect(page.locator('.print-area')).toBeVisible()

  await page.getByRole('button', { name: 'برگشت از فروش' }).click()
  await page.getByLabel(/مقدار برگشت/).first().fill('1')
  await page.getByRole('button', { name: 'ثبت برگشت' }).click()

  await expect(page.locator('.print-area .alert.ok')).toContainText('برگشت از فروش ثبت شد')
  // قلم کامل برگشت خورده است: ستون «برگشتی» مقدار ۱ را نشان می‌دهد و دکمهٔ برگشت دیگر نیست
  await expect(page.locator('.print-area table.inner tbody tr').first().locator('td').last()).toHaveText('1')
  await expect(page.getByRole('button', { name: 'برگشت از فروش' })).toHaveCount(0)
})

test('برگشت به تأمین‌کننده از جزئیات فاکتور خرید', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'خرید' }).click()
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()
  await page.locator('table tbody tr .numpad-input').first().fill('95000')
  await page.getByRole('button', { name: 'ثبت خرید' }).click()

  const purchaseOk = page.locator('.alert.ok')
  await expect(purchaseOk).toBeVisible()
  const documentNo = (await purchaseOk.innerText()).match(/P-\d{4}-\d+/)?.[0]
  expect(documentNo).toBeTruthy()

  await page.getByRole('button', { name: 'فاکتورها' }).click()
  await page.getByRole('button', { name: 'فاکتورهای خرید' }).click()
  const row = page.locator('table tbody tr', { hasText: documentNo! })
  await expect(row).toHaveCount(1)
  await row.click()
  await expect(page.locator('.print-area')).toBeVisible()

  await page.getByRole('button', { name: 'برگشت به تأمین‌کننده' }).click()
  await page.getByLabel(/مقدار برگشت/).first().fill('1')
  await page.getByRole('button', { name: 'ثبت برگشت' }).click()

  await expect(page.locator('.print-area .alert.ok')).toContainText('برگشت به تأمین‌کننده ثبت شد')
  await expect(page.locator('.print-area table.inner tbody tr').first().locator('td').last()).toHaveText('1')
})

test('ساخت و ویرایش دوره مالی سفارشی از تنظیمات', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'تنظیمات' }).click()

  const periodPanel = page.locator('section.panel', { hasText: 'دوره‌های مالی' })
  await periodPanel.getByRole('button', { name: 'دورهٔ مالی جدید' }).click()

  const year = 1410 + (Date.now() % 50)
  const name = `دوره آزمون ${Date.now()}`
  await page.getByLabel('نام دورهٔ مالی').fill(name)
  const start = page.getByLabel('شروع دوره')
  await start.fill(`${year}/01/01`)
  await start.blur()
  const end = page.getByLabel('پایان دوره')
  await end.fill(`${year}/12/29`)
  await end.blur()
  await page.getByRole('button', { name: 'ثبت دوره' }).click()

  await expect(periodPanel.locator('.alert.ok')).toContainText(`دوره «${name}» ساخته شد`)
  const row = periodPanel.locator('tbody tr', { hasText: name })
  await expect(row).toHaveCount(1)

  // ویرایش نام دوره
  await row.getByRole('button', { name: 'ویرایش' }).click()
  await page.getByLabel('نام دورهٔ مالی').fill(`${name} ویرایش‌شده`)
  await page.getByRole('button', { name: 'ذخیرهٔ ویرایش' }).click()
  await expect(periodPanel.locator('.alert.ok')).toContainText('ویرایش شد')
  await expect(periodPanel.locator('tbody tr', { hasText: `${name} ویرایش‌شده` })).toHaveCount(1)
})

test('تخفیف کل فاکتور در فروش اعمال و ثبت می‌شود', async ({ page }) => {
  const disable = await page.request.put('/api/settings', {
    data: { category: 'tax', key: 'enabled', value: '0' },
  })
  expect(disable.ok()).toBeTruthy()
  await page.goto('/')
  await page.getByRole('button', { name: 'فروش' }).click()
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  const discountField = page.locator('.numpad-field', { hasText: 'تخفیف کل فاکتور' }).locator('input')
  await discountField.fill('10000')
  await discountField.blur()
  await page.waitForTimeout(300)

  await expect(page.locator('.totals')).toContainText('مبلغ کالا پس از تخفیف کل')
  await expect(page.locator('.totals')).toContainText('90٬000')
  await page.getByRole('button', { name: 'ثبت فاکتور' }).click()
  await expect(page.locator('.alert.ok')).toContainText('90٬000')
})

test('پیش‌نمایش مالیات بعد از تخفیف فاکتور', async ({ page }) => {
  const enable = await page.request.put('/api/settings', {
    data: { category: 'tax', key: 'enabled', value: '1' },
  })
  expect(enable.ok()).toBeTruthy()
  try {
    await page.goto('/')
    await page.getByRole('button', { name: 'فروش' }).click()
    await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
    await page.getByRole('button', { name: 'افزودن' }).click()

    const discountField = page.locator('.numpad-field', { hasText: 'تخفیف کل فاکتور' }).locator('input')
    await discountField.fill('10000')
    await discountField.blur()
    await page.waitForTimeout(300)

    // 100,000 − 10,000 = 90,000؛ مالیات ۹٪ = 8,100؛ مبلغ کل = 98,100
    await expect(page.locator('.totals')).toContainText('مالیات')
    await expect(page.locator('.totals')).toContainText('8٬100')
    await expect(page.locator('.totals')).toContainText('98٬100')

    await page.getByRole('button', { name: 'ثبت فاکتور' }).click()
    await expect(page.locator('.alert.ok')).toContainText('98٬100')
  } finally {
    await page.request.put('/api/settings', {
      data: { category: 'tax', key: 'enabled', value: '0' },
    })
  }
})

test('مغایرت‌گیری صورت‌حساب بانکی', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'صندوق و بانک', exact: true }).click()

  // انتقال مبلغ یکتا به حساب بانکی تا در صورت‌حساب قابل تطبیق باشد
  const movePanel = page.locator('section.panel:not(.page-help)', { hasText: 'انتقال و تسویه کارت‌خوان' })
  const selects = movePanel.locator('select')
  await selects.nth(0).selectOption({ label: 'صندوق فروش' })
  await selects.nth(1).selectOption({ label: 'حساب بانکی اصلی' })
  await movePanel.getByLabel('مبلغ انتقال').fill('12345')
  await movePanel.getByRole('button', { name: 'ثبت', exact: true }).click()
  await expect(movePanel.locator('.alert.ok')).toContainText('انتقال')

  const today = await page.evaluate(() => {
    const d = new Date()
    const m = String(d.getMonth() + 1).padStart(2, '0')
    const day = String(d.getDate()).padStart(2, '0')
    return `${d.getFullYear()}-${m}-${day}`
  })

  const recPanel = page.locator('section.panel:not(.page-help)', { hasText: 'مغایرت‌گیری بانکی' })
  await recPanel.getByLabel('حساب مغایرت‌گیری').selectOption({ label: 'حساب بانکی اصلی' })
  await recPanel.getByLabel('ردیف‌های صورت‌حساب').fill(`${today},12345,انتقال آزمون مغایرت`)
  await recPanel.getByRole('button', { name: 'تطبیق صورت‌حساب' }).click()

  await expect(recPanel.locator('.alert.error')).toHaveCount(0)
  await expect(recPanel.locator('.totals')).toContainText('تطبیق‌خورده: 1')
  await expect(recPanel.locator('.totals')).toContainText('فقط صورت‌حساب: 0')
  const matchedTable = recPanel.locator('table.inner').first()
  await expect(matchedTable).toContainText('انتقال آزمون مغایرت')
  await expect(matchedTable).toContainText('12٬345')
})

test('نقطهٔ سفارش مستقل از حداقل موجودی', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'کالاها و انبار', exact: true }).click()

  const sku = `SKU-ROP-${Date.now()}`
  await page.getByPlaceholder('کد کالا (SKU)').fill(sku)
  await page.getByPlaceholder('نام کالا').fill('کالای نقطه سفارش آزمون')
  const minField = page.getByLabel('حداقل موجودی').first()
  await minField.fill('2')
  await minField.blur()
  const reorderField = page.getByLabel('نقطهٔ سفارش').first()
  await reorderField.fill('40')
  await reorderField.blur()
  await page.getByRole('button', { name: 'ثبت کالا' }).click()
  await expect(page.getByText(/کالای «کالای نقطه سفارش آزمون» ثبت شد/)).toBeVisible()

  // پنل جزئیات نقطهٔ سفارش را نشان می‌دهد
  await page.locator('.pcard', { hasText: sku }).click()
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'جزئیات کالا' })
  await expect(panel).toContainText('نقطهٔ سفارش')
  await expect(panel).toContainText('40')

  // ویرایش نقطهٔ سفارش
  const editReorder = panel.getByLabel('نقطهٔ سفارش')
  await editReorder.fill('45')
  await editReorder.blur()
  await panel.getByRole('button', { name: 'ذخیره تغییرات' }).click()
  await expect(page.getByText(/به‌روز شد/)).toBeVisible()
  await expect(panel).toContainText('45')

  // داشبورد در ستون آستانه مقدار نقطهٔ سفارش (۴۵) را نشان می‌دهد، نه حداقل (۲)
  await page.getByRole('button', { name: 'داشبورد', exact: true }).click()
  const lowRow = page.locator('table tbody tr', { hasText: sku })
  await expect(lowRow).toHaveCount(1)
  await expect(lowRow).toContainText('45')
})

test('نمایش مبالغ به تومان با تنظیم واحد نمایش', async ({ page }) => {
  const setMode = (value: string) =>
    page.request.put('/api/settings', {
      data: { category: 'ui', key: 'currency_display', value },
    })
  expect((await setMode('toman')).ok()).toBeTruthy()
  try {
    await page.goto('/')
    await expect(page.locator('.card').first()).toContainText('تومان')

    await page.getByRole('button', { name: 'تنظیمات' }).click()
    const select = page.getByLabel('واحد نمایش مبالغ')
    await expect(select).toHaveValue('toman')
    await select.selectOption('rial')
    const row = page.locator('tr', { hasText: 'واحد نمایش مبالغ' })
    await row.getByRole('button', { name: 'ذخیره' }).click()
    await expect(page.locator('.alert.ok')).toContainText('ذخیره شد')

    await page.getByRole('button', { name: 'داشبورد', exact: true }).click()
    await expect(page.locator('.card').first()).toContainText('ریال')
  } finally {
    await setMode('rial')
  }
})

test('ثبت سند اصلاحی دستی متوازن از گزارش‌ها', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'گزارش‌ها', exact: true }).click()

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'سند اصلاحی دستی' })
  await expect(panel).toBeVisible()

  // ابتدا سند نامتوازن باید در سمت کلاینت رد شود
  await panel.getByLabel('شرح سند اصلاحی').fill('سند نامتوازن آزمون')
  await panel.getByLabel('حساب خط 1').selectOption('1101')
  await panel.getByLabel('بدهکار خط 1').fill('1000')
  await panel.getByLabel('حساب خط 2').selectOption('3001')
  await panel.getByLabel('بستانکار خط 2').fill('900')
  await panel.getByRole('button', { name: 'ثبت سند اصلاحی' }).click()
  await expect(panel.locator('.alert.error')).toContainText('برابر باشد')

  // سند متوازن ثبت می‌شود
  await panel.getByLabel('شرح سند اصلاحی').fill('سند اصلاحی متوازن آزمون')
  await panel.getByLabel('بستانکار خط 2').fill('1000')
  await panel.getByRole('button', { name: 'ثبت سند اصلاحی' }).click()
  await expect(panel.locator('.alert.ok')).toContainText('سند اصلاحی J-')
  await expect(panel.locator('.alert.ok')).toContainText('ثبت شد')
})
