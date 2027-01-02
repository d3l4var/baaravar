import { expect, test } from '@playwright/test'

async function navigateTo(page: import('@playwright/test').Page, label: string) {
  const destinations: Record<string, { group?: string; item: string }> = {
    داشبورد: { item: 'میزکار' },
    میزکار: { item: 'میزکار' },
    فروش: { group: 'عملیات', item: 'فروش' },
    خرید: { group: 'عملیات', item: 'خرید' },
    فاکتورها: { group: 'عملیات', item: 'فاکتورها' },
    کالاها: { group: 'کالا و انبار', item: 'کالاها و انبار' },
    'کالاها و انبار': { group: 'کالا و انبار', item: 'کالاها و انبار' },
    انبارگردانی: { group: 'کالا و انبار', item: 'انبارگردانی' },
    'صندوق و بانک': { group: 'مالی', item: 'صندوق و بانک' },
    'طرف حساب‌ها': { group: 'مالی', item: 'طرف حساب‌ها' },
    هزینه‌ها: { group: 'مالی', item: 'هزینه‌ها' },
    چک‌ها: { group: 'مالی', item: 'چک‌ها' },
    گزارش‌ها: { group: 'تحلیل', item: 'گزارش‌ها' },
    تنظیمات: { group: 'مدیریت', item: 'تنظیمات' },
  }
  const destination = destinations[label]
  if (!destination) throw new Error(`Unknown navigation destination: ${label}`)

  if (!destination.group) {
    const openPanel = page.locator('.nav-expanded-panel')
    if (await openPanel.isVisible().catch(() => false)) await page.keyboard.press('Escape')
    await page.locator('nav.app-nav').getByRole('button', { name: destination.item, exact: true }).click()
    return
  }

  const panel = page.locator('.nav-expanded-panel')
  const item = panel.getByRole('button', { name: new RegExp(destination.item) })
  if (!(await item.isVisible().catch(() => false))) {
    if (await panel.isVisible().catch(() => false)) await page.keyboard.press('Escape')
    await page.locator('nav.app-nav').getByRole('button', { name: new RegExp(destination.group) }).click()
  }
  await item.click()
}

async function openProductsTab(page: import('@playwright/test').Page, label: string) {
  await page.getByRole('tab', { name: label }).click()
}

async function openReportsTab(page: import('@playwright/test').Page, label: string) {
  await page.getByRole('tab', { name: label }).click()
}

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
  const tabs = page.locator('nav.app-nav .nav-rail button')
  await expect(tabs).toHaveCount(6)
  await expect(page.locator('nav.app-nav .nav-trigger', { hasText: 'مالی' })).toBeVisible()
  await expect(tabs.first()).toContainText('میزکار')

  // داشبورد باید کارت‌های واقعی داشته باشد (نه صفحه خالی)
  await expect(page.locator('.card').first()).toBeVisible()
  await expect(page.locator('.today')).toContainText('۱۴')
})

test('کلیک گروه، مقصد اصلی را باز و تمام عرض ناوبار را به زیرگروه‌ها اختصاص می‌دهد', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  const railBox = await nav.locator('.nav-rail').boundingBox()
  await nav.getByRole('button', { name: /عملیات/ }).click()
  const panel = nav.locator('.nav-expanded-panel')
  await expect(panel).toBeVisible()
  await expect(panel).toContainText('فروش')
  await expect(page).toHaveURL(/#sales$/)
  const rail = nav.locator('.nav-rail')
  await expect(rail).toHaveClass(/is-expanded/)
  await expect(rail.locator('.nav-home')).toHaveCSS('visibility', 'hidden')
  await expect(rail.locator('.nav-trigger:not(.active)').first()).toHaveCSS('visibility', 'hidden')
  await expect(rail.locator('.nav-trigger.active')).toHaveCSS('visibility', 'visible')
  const panelBox = await panel.boundingBox()
  expect(panelBox).not.toBeNull()
  expect(railBox).not.toBeNull()
  expect(Math.abs(panelBox!.height - railBox!.height)).toBeLessThanOrEqual(1)
  // جایگاه گروه فعال حفظ می‌شود؛ پنل با فاصلهٔ ۱۰px از گروه فعال تا لبهٔ دیگر نوار امتداد دارد.
  const step = (railBox!.width + 10) / 6
  expect(panelBox!.width).toBeCloseTo(railBox!.width - 2 * step, 0)
  expect(panelBox!.x).toBeCloseTo(railBox!.x, 0)
  expect(panelBox!.x + panelBox!.width).toBeLessThan(railBox!.x + railBox!.width)
  await expect(nav.locator('.nav-expanded-heading')).toHaveCount(0)
  // مقصد فعال باید با فاصلهٔ منطقی ۱۰px کنار گروه فعال قرار بگیرد.
  const triggerBox = await rail.locator('.nav-trigger.active').boundingBox()
  const activeItemBox = await panel.locator('.nav-menu-item.active').boundingBox()
  expect(triggerBox).not.toBeNull()
  expect(activeItemBox).not.toBeNull()
  expect(triggerBox!.x - (activeItemBox!.x + activeItemBox!.width)).toBeGreaterThanOrEqual(8)
  expect(triggerBox!.x - (activeItemBox!.x + activeItemBox!.width)).toBeLessThanOrEqual(14)
  await expect(panel.getByRole('button', { name: /خرید/ })).toBeVisible()
  await panel.getByRole('button', { name: /خرید/ }).click()
  await expect(page).toHaveURL(/#purchases$/)
  // انتخاب مقصد گروه را نمی‌بندد و آیتم فعال جابه‌جا می‌شود
  await expect(panel).toBeVisible()
  await expect(panel.getByRole('button', { name: /خرید/ })).toHaveClass(/active/)
  await expect(panel.getByRole('button', { name: /فروش/ })).not.toHaveClass(/active/)
  await expect(page.locator('nav.app-nav .nav-trigger.active')).toContainText('عملیات')
  await page.keyboard.press('Escape')
  await expect(panel).toHaveCount(0)
})

test('جابجایی بین بخش‌ها در گروه باز، گروه را نمی‌بندد', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  await nav.getByRole('button', { name: /عملیات/ }).click()
  const panel = nav.locator('.nav-expanded-panel')
  await expect(panel).toBeVisible()
  for (const item of ['خرید', 'فاکتورها', 'فروش']) {
    await panel.getByRole('button', { name: new RegExp(item) }).click()
    await expect(panel).toBeVisible()
    await expect(panel.getByRole('button', { name: new RegExp(item) })).toHaveClass(/active/)
    await expect(nav.locator('.nav-trigger.active')).toContainText('عملیات')
  }
  // کلیک بیرون همچنان می‌بندد
  await page.locator('main').click({ position: { x: 5, y: 5 } })
  await expect(panel).toHaveCount(0)
})

test('گروه‌های مالی و سمت چپ پنل را در سمت راست و با فاصلهٔ منطقی از گروه فعال باز می‌کنند', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  await expect(nav.locator('.nav-chevron')).toHaveCount(0)
  for (const group of ['مالی', 'تحلیل', 'مدیریت']) {
    await nav.getByRole('button', { name: new RegExp(group) }).click()
    const panel = nav.locator('.nav-expanded-panel')
    await expect(panel).toBeVisible()
    const triggerBox = await nav.locator('.nav-trigger.active').boundingBox()
    const panelBox = await panel.boundingBox()
    const itemBox = await panel.locator('.nav-menu-item.active').boundingBox()
    expect(triggerBox).not.toBeNull()
    expect(panelBox).not.toBeNull()
    expect(itemBox).not.toBeNull()
    expect(panelBox!.x).toBeGreaterThan(triggerBox!.x + triggerBox!.width)
    expect(itemBox!.x - (triggerBox!.x + triggerBox!.width)).toBeGreaterThanOrEqual(8)
    expect(itemBox!.x - (triggerBox!.x + triggerBox!.width)).toBeLessThanOrEqual(14)
    const itemIcon = panel.locator('.nav-menu-item.active .nav-menu-item-icon')
    await expect(itemIcon).toHaveCount(1)
    const itemIconBox = await itemIcon.boundingBox()
    expect(itemIconBox).not.toBeNull()
    expect(itemIconBox!.width).toBeGreaterThanOrEqual(28)
    await page.keyboard.press('Escape')
    await expect(panel).toHaveCount(0)
  }
  const icon = nav.locator('.nav-trigger').first().locator('.nav-trigger-icon')
  const iconBox = await icon.boundingBox()
  expect(iconBox).not.toBeNull()
  expect(iconBox!.width).toBeGreaterThanOrEqual(32)
})

test('خروج نشانگر ناوبری را نمی‌بندد؛ بستن فقط با فرمان صریح انجام می‌شود', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  await nav.getByRole('button', { name: /تحلیل/ }).click()
  const panel = nav.locator('.nav-expanded-panel')
  await expect(panel).toBeVisible()
  await page.mouse.move(4, 4)
  await expect(panel).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(panel).toHaveCount(0)
})

test('ناوبری با لمس واقعی باز می‌ماند و با Escape بسته می‌شود', async ({ browser }) => {
  const context = await browser.newContext({
    viewport: { width: 1024, height: 768 },
    hasTouch: true,
    isMobile: true,
  })
  const page = await context.newPage()
  await page.addInitScript(() => {
    try { localStorage.setItem('baravar.onboarding.v1', 'done') } catch { /* noop */ }
  })
  try {
    await page.goto('/')
    const nav = page.locator('nav.app-nav')
    await nav.getByRole('button', { name: /مالی/ }).tap()
    const panel = nav.locator('.nav-expanded-panel')
    await expect(panel).toBeVisible()
    await expect(panel.getByRole('button', { name: /صندوق و بانک/ })).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(panel).toHaveCount(0)
    await expect(nav.locator('.nav-rail')).not.toHaveClass(/is-hidden/)
  } finally {
    await context.close()
  }
})

test('فعال‌سازی ناوبری با صفحه‌کلید فوکوس را به مقصدهای گروه منتقل می‌کند', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  const analysis = nav.getByRole('button', { name: /تحلیل/ })
  await analysis.focus()
  await page.keyboard.press('Enter')
  const firstDestination = nav.locator('.nav-menu-item').first()
  await expect(firstDestination).toBeFocused()
  await expect(firstDestination).toContainText('گزارش‌ها')
})

test('باز و بسته شدن گروه جایگاه ثابت کلیدهای ناوبار را تغییر نمی‌دهد', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  const labels = ['میزکار', 'عملیات', 'کالا و انبار', 'مالی', 'تحلیل', 'مدیریت']
  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 1024, height: 768 },
    { width: 390, height: 844 },
  ]) {
    await page.setViewportSize(viewport)
    const navButtons = [
      nav.locator('.nav-home'),
      ...labels.slice(1).map((label) => nav.locator('.nav-trigger').filter({ hasText: label })),
    ]
    const positions = async () => Promise.all(navButtons.map(async (button) => {
      const box = await button.boundingBox()
      expect(box).not.toBeNull()
      return { x: box!.x, y: box!.y, width: box!.width, height: box!.height }
    }))
    const before = await positions()
    await nav.getByRole('button', { name: /مالی/ }).click()
    await expect(nav.locator('.nav-expanded-panel')).toBeVisible()
    expect(await positions()).toEqual(before)
    await page.keyboard.press('Escape')
    await expect(nav.locator('.nav-expanded-panel')).toHaveCount(0)
    expect(await positions()).toEqual(before)
  }
})

test('تاریخ و ساعت ارقام فارسی و کنتراست مستقل در هر دو پوسته دارند', async ({ page }) => {
  await page.goto('/')
  const time = page.locator('.today-time')
  await expect(time).toContainText(/[۰-۹]{2}:[۰-۹]{2}/)
  await expect(page.locator('.today-date')).toBeVisible()
  for (const theme of ['light', 'dark']) {
    await page.evaluate((value) => { document.documentElement.dataset.theme = value }, theme)
    const dateStyle = await page.locator('.today-date').evaluate((el) => {
      const style = getComputedStyle(el)
      return { backgroundColor: style.backgroundColor, color: style.color }
    })
    const timeStyle = await time.evaluate((el) => {
      const style = getComputedStyle(el)
      return { backgroundColor: style.backgroundColor, color: style.color }
    })
    expect(dateStyle.backgroundColor).not.toBe(timeStyle.backgroundColor)
    expect(dateStyle.color).not.toBe(timeStyle.color)
  }
})

test('کلیک بیرون از ناوبری پنل ثابت‌شده را می‌بندد', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  await nav.getByRole('button', { name: /مدیریت/ }).click()
  await expect(nav.locator('.nav-expanded-panel')).toBeVisible()
  await page.locator('.content').click({ position: { x: 8, y: 8 } })
  await expect(nav.locator('.nav-expanded-panel')).toHaveCount(0)
})

test('پنل افقی در اندازه‌های دسکتاپ و تبلت داخل viewport باقی می‌ماند', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 1280, height: 800 },
    { width: 1024, height: 768 },
  ]) {
    await page.setViewportSize(viewport)
    await nav.getByRole('button', { name: /مالی/ }).click()
    const panel = nav.locator('.nav-expanded-panel')
    await expect(panel).toBeVisible()
    const bounds = await panel.boundingBox()
    expect(bounds).not.toBeNull()
    expect(bounds!.x).toBeGreaterThanOrEqual(0)
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(viewport.width + 1)
    const items = await panel.locator('.nav-expanded-items').boundingBox()
    expect(items).not.toBeNull()
    expect(items!.height).toBeLessThan(180)
    await page.keyboard.press('Escape')
    await expect(panel).toHaveCount(0)
  }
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
  await navigateTo(page, 'فاکتورها')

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
  await navigateTo(page, 'صندوق و بانک')

  const accTable = page.locator('section.panel:not(.page-help)', { hasText: 'صندوق و بانک' }).locator('tbody tr')
  await expect(accTable.filter({ hasText: 'صندوق فروش' })).toHaveCount(1)
  await expect(accTable.filter({ hasText: 'کارت‌خوان فروشگاه' })).toHaveCount(1)
  await expect(accTable.filter({ hasText: 'حساب بانکی اصلی' })).toHaveCount(1)
  await expect(accTable.first()).toContainText('ریال')
})

test('ثبت طرف حساب جدید از رابط کاربری', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'طرف حساب‌ها')

  const uniqueName = `مشتری آزمون ${Date.now()}`
  await page.getByPlaceholder('نام شخص یا فروشگاه').fill(uniqueName)
  await page.getByRole('button', { name: 'ثبت', exact: true }).click()

  await expect(page.locator('.alert.ok')).toContainText(uniqueName)
  await expect(page.locator('table tbody tr', { hasText: uniqueName })).toHaveCount(1)
})

test('اسکن بارکد کالا را به سبد فروش اضافه می‌کند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  await expect(page.locator('table tbody tr').first()).toBeVisible()
  await expect(page.locator('.totals')).toContainText('ریال')
  await expect(page.locator('.alert.error')).toHaveCount(0)
})
  
test('جست‌وجوی متنی در فروش بدون انتخاب صریح، کالا را به سبد اضافه نمی‌کند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('شکر فله')
  await page.getByRole('button', { name: 'افزودن' }).click()

  await expect(page.getByRole('listbox', { name: 'پیشنهاد کالا' })).toBeVisible()
  await expect(page.locator('table tbody tr')).toHaveCount(0)
})

test('بارکد ناشناخته در فروش هیچ کالایی را خودکار اضافه نمی‌کند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('999999999999999999')
  await page.getByRole('button', { name: 'افزودن' }).click()

  await expect(page.locator('.alert.error')).toContainText('کالایی با این بارکد یا نام یافت نشد')
  await expect(page.locator('table tbody tr')).toHaveCount(0)
})

test('Escape سبد فروش را پاک نمی‌کند و پاک‌سازی نیازمند تأیید است', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()
  await expect(page.locator('table tbody tr')).toHaveCount(1)

  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await expect(page.locator('table tbody tr')).toHaveCount(1)

  await page.getByRole('button', { name: 'پاک کردن سبد' }).click()
  await expect(page.getByRole('button', { name: 'تأیید پاک‌سازی' })).toBeVisible()
  await expect(page.locator('table tbody tr')).toHaveCount(1)
  await page.getByRole('button', { name: 'تأیید پاک‌سازی' }).click()
  await expect(page.locator('table tbody tr')).toHaveCount(0)
})

test('جست‌وجوی متنی در خرید بدون انتخاب صریح، کالا را به سبد اضافه نمی‌کند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'خرید')

  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('شکر فله')
  await page.getByRole('button', { name: 'افزودن' }).click()

  await expect(page.getByRole('listbox', { name: 'پیشنهاد کالا' })).toBeVisible()
  await expect(page.locator('table tbody tr')).toHaveCount(0)
})


test('جریان کامل فروش: اسکن، ثبت فاکتور و دیده‌شدن در فهرست', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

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
  await navigateTo(page, 'فاکتورها')
  await expect(page.locator('table tbody tr', { hasText: documentNo! })).toHaveCount(1)
})

test('انتقال بین صندوق و بانک از رابط کاربری', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'صندوق و بانک')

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
  await navigateTo(page, 'خرید')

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
  await navigateTo(page, 'گزارش‌ها')

  await expect(page.getByRole('heading', { name: 'صورت سود و زیان' })).toBeVisible()
  await openReportsTab(page, 'تراز و جریان نقدی')
  await expect(page.getByRole('heading', { name: 'تراز آزمایشی' })).toBeVisible()
  await openReportsTab(page, 'فروش و تحلیل')
  await expect(page.getByRole('heading', { name: 'فروش روزانه' })).toBeVisible()

  // تاریخ فروش روزانه شمسی است
  const daily = page.locator('section.panel:not(.page-help)', { hasText: 'فروش روزانه' })
  const firstDate = await daily.locator('table tbody tr td').first().innerText()
  expect(firstDate).toMatch(/^[۰-۹]{4}\/[۰-۹]{2}\/[۰-۹]{2}$/)
})

test('دوره مالی در تنظیمات دیده می‌شود و قابل بستن است', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'تنظیمات')

  await page.getByRole('tab', { name: 'دوره مالی' }).click()
  const panel = page.locator('section.settings-tab-panel')
  await expect(panel).toContainText('دوره‌های مالی')
  await expect(panel.locator('table tbody tr').first()).toBeVisible()
  // ممکن است بیش از یک دورهٔ باز وجود داشته باشد (دورهٔ نمایشی + دورهٔ سال جاری که
  // سرور در ابتدای سال جدید خودکار می‌سازد)؛ وجود دست‌کم یک دکمهٔ «بستن دوره» کافی است.
  await expect(panel.getByRole('button', { name: 'بستن دوره' }).first()).toBeVisible()
})

test('پشتیبان‌گیری از رابط کاربری', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'تنظیمات')

  await page.getByRole('tab', { name: 'پشتیبان‌گیری' }).click()
  const panel = page.locator('section.settings-tab-panel')
  await expect(panel).toContainText('پشتیبان‌گیری')

  await panel.getByRole('button', { name: 'پشتیبان‌گیری اکنون' }).click()
  await expect(panel.locator('.alert.ok')).toContainText('پشتیبان ساخته شد')
  await expect(panel.locator('table tbody tr').first()).toBeVisible()
})

test('انتخاب واحد غیرپایه در فروش', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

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
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'فروش و تحلیل')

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
  await navigateTo(page, 'هزینه‌ها')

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
  await navigateTo(page, 'گزارش‌ها')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ترازنامه' })
  await expect(panel).toBeVisible()
  await expect(panel.locator('.badge')).toHaveText('متوازن')
  await expect(panel).toContainText('جمع دارایی‌ها')
  await expect(panel).toContainText('جمع حقوق مالکانه')
})

test('گردش کالا با مانده تجمعی', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها')

  // کارت کالای نمایشی (دارای گردش) را باز می‌کنیم و «گردش کالا» را می‌زنیم
  await page.locator('.pcard', { hasText: 'SKU-DEMO-1' }).first().click()
  await page.locator('.product-dossier')
    .getByRole('button', { name: 'گردش کالا' })
    .click()

  const panel = page.locator('.product-cardex')
  await expect(panel).toBeVisible()
  await expect(panel).toContainText('مانده پایان')
  const rows = panel.locator('table tbody tr')
  await expect(rows.first()).toBeVisible()
  await expect(rows.first().locator('td').nth(4)).not.toHaveText('')
})

test('ثبت موجودی اولیه و تعدیل انبار', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها')
  await openProductsTab(page, 'موجودی و انبار')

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
  await navigateTo(page, 'فاکتورها')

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
  await navigateTo(page, 'کالاها')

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
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'دفتر و سفارش‌ها')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'دفتر کل حساب' })
  await expect(panel).toBeVisible()
  await expect(panel).toContainText('مانده پایان')

  await panel.locator('select').selectOption('1101')
  await expect(panel.locator('table tbody tr').first()).toBeVisible()
  await expect(panel).toContainText('گردش بدهکار')
})

test('ورود تاریخ شمسی در فرم هزینه', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'هزینه‌ها')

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
  await navigateTo(page, 'هزینه‌ها')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ثبت هزینه' })
  const dateInput = panel.locator('.date-field input.date-text')
  await dateInput.fill('۱۴۰۵/۱۲/۳۱')
  await dateInput.blur()

  await expect(dateInput).toHaveAttribute('placeholder', 'تاریخ نامعتبر است')
  await expect(dateInput).toHaveAttribute('aria-invalid', 'true')
  await expect(panel.locator('.muted', { hasText: 'تاریخ نامعتبر است' })).toHaveCount(0)
})

test('تب‌بندی صفحه کالا و انبار بخش‌ها را جدا می‌کند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  const tabs = page.getByRole('tab')
  await expect(tabs).toHaveCount(3)
  await expect(page.getByRole('tab', { name: 'دسته‌بندی و فهرست کالاها' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('heading', { name: /فهرست کالاها/ })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'دسته‌بندی کالا' })).toBeVisible()
  await expect(page.locator('section.products-import')).toHaveCount(0)

  await openProductsTab(page, 'ایمپورت و کالای جدید')
  await expect(page.getByRole('heading', { name: 'ایمپورت دسته‌ای از CSV' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'کالای جدید' })).toBeVisible()
  await expect(page.locator('section.products-catalogue')).toHaveCount(0)

  await openProductsTab(page, 'موجودی و انبار')
  await expect(page.getByRole('heading', { name: 'موجودی کالاها' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'موجودی اولیه و تعدیل انبار' })).toBeVisible()
  await expect(page.locator('section.product-create')).toHaveCount(0)
})

test('ورودی تاریخ کالای جدید هم‌اندازه سایر ورودی‌ها و دارای انتخابگر تاریخ است', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'ایمپورت و کالای جدید')
  const form = page.locator('section.product-create')
  const skuInput = form.getByPlaceholder('کد کالا (SKU)')
  const dateInput = form.locator('.date-field input.date-text')
  const picker = form.locator('.date-field .date-picker')
  await expect(dateInput).toBeVisible()
  await expect(picker).toBeVisible()
  const boxes = await Promise.all([
    skuInput.boundingBox(),
    form.locator('select').first().boundingBox(),
    dateInput.boundingBox(),
    picker.boundingBox(),
  ])
  for (const box of boxes) {
    expect(box).not.toBeNull()
  }
  const heights = boxes.map((box) => Math.round(box!.height))
  expect(new Set(heights).size, `heights: ${heights.join(',')}`).toBe(1)
  await dateInput.fill('۱۴۰۵/۱۲/۳۱')
  await dateInput.blur()
  await expect(dateInput).toHaveAttribute('placeholder', 'تاریخ نامعتبر است')
  await expect(form.locator('.muted', { hasText: 'تاریخ نامعتبر است' })).toHaveCount(0)
})

test('تأیید حذف درون‌برنامه‌ای است و انصراف داده را نگه می‌دارد', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  const name = `دسته انصراف ${Date.now()}`
  await page.getByPlaceholder('نام دسته‌بندی').fill(name)
  await page.getByRole('button', { name: 'افزودن دسته' }).click()
  await expect(page.getByText(`دسته‌بندی «${name}» ثبت شد`)).toBeVisible()
  const chip = page.locator('.chip', { hasText: name })
  await chip.locator('.chip-del').click()
  const dialog = page.locator('.confirm-dialog')
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'انصراف' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.locator('.chip', { hasText: name })).toHaveCount(1)
  await chip.locator('.chip-del').click()
  await page.locator('.confirm-dialog').getByRole('button', { name: 'حذف', exact: true }).click()
  await expect(page.locator('.chip', { hasText: name })).toHaveCount(0)
})

test('انتخابگر تاریخ شمسی درون ورودی باز می‌شود و تاریخ را تغییر می‌دهد', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'ایمپورت و کالای جدید')
  const form = page.locator('section.product-create')
  const dateInput = form.locator('.date-field input.date-text')
  await expect(form.locator('input[type="date"]')).toHaveCount(0)
  await form.locator('.date-field .date-picker').click()
  const popover = form.locator('.date-popover')
  await expect(popover).toBeVisible()
  await expect(popover).toContainText(/فروردین|اردیبهشت|خرداد|تیر|مرداد|شهریور|مهر|آبان|آذر|دی|بهمن|اسفند/)
  await popover.getByRole('button', { name: 'ماه بعد' }).click()
  await popover.locator('.date-day').first().click()
  await expect(popover).toHaveCount(0)
  await expect(dateInput).toHaveValue(/^[۰-۹]{4}\/[۰-۹]{2}\/[۰-۹]{2}$/)
})

test('اسکن بارکد بدون فوکوس روی فیلد', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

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
  await navigateTo(page, 'فروش')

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
  await navigateTo(page, 'کالاها')
  await openProductsTab(page, 'ایمپورت و کالای جدید')

  const form = page.locator('section.panel:not(.page-help)', { hasText: 'کالای جدید' })
  await form.locator('input[placeholder*="SKU"]').fill(sku)
  await form.locator('input[placeholder="نام کالا"]').fill('کالای کم‌موجود آزمون')
  const minField = form.getByLabel('حداقل موجودی')
  await minField.fill('1000')
  await minField.blur()
  await form.getByRole('button', { name: 'ثبت کالا' }).click()
  await expect(page.locator('.alert.ok')).toContainText('ثبت شد')

  await navigateTo(page, 'داشبورد')
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'هشدار کاهش موجودی' })
  await expect(panel).toContainText('تأمین‌کننده پیشنهادی')

  const row = panel.locator('tbody tr', { hasText: sku })
  await expect(row).toHaveCount(1)
  await expect(row.locator('td').last()).toContainText('ثبت نشده')
})

test('گزارش سود به تفکیک دسته و مقایسه ماهانه', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'فروش و تحلیل')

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
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'فروش و تحلیل')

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
  await navigateTo(page, 'فاکتورها')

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
  await navigateTo(page, 'داشبورد')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'هشدار کاهش موجودی' })
  await panel.getByRole('button', { name: 'به‌روزرسانی اعلان‌ها' }).click()

  await expect(page.locator('.toast', { hasText: 'هشدارها به‌روز شد' })).toBeVisible({
    timeout: 10000,
  })
})

test('گزارش پایان روز از داشبورد', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'داشبورد')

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
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'ایمپورت و کالای جدید')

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
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'دفتر و سفارش‌ها')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'لیست سفارش تأمین‌کننده' })
  await expect(panel).toBeVisible()
  await expect(panel.locator('table, p.muted').first()).toBeVisible()
})

test('میان‌برهای کیبورد صندوق', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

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

  // Esc فقط حالت‌های فرعی را می‌بندد و سبد را حفظ می‌کند
  await barcode.fill('6260102345674')
  await barcode.press('Enter')
  await expect(page.locator('table tbody tr').first()).toBeVisible()
  await page.locator('body').click({ position: { x: 5, y: 5 } })
  await page.keyboard.press('Escape')
  await expect(page.locator('table tbody tr')).toHaveCount(1)

  // پاک‌سازی کامل فقط با اقدام صریح و تأیید انجام می‌شود
  await page.getByRole('button', { name: 'پاک کردن سبد' }).click()
  await page.getByRole('button', { name: 'تأیید پاک‌سازی' }).click()
  await expect(page.locator('table tbody tr')).toHaveCount(0)
  await expect(page.locator('.alert.ok')).toContainText('سبد فروش پاک شد')
})

test('انبارگردانی: شمارش، مغایرت و قطعی‌سازی', async ({ page }) => {
  await page.goto('/')

  // پیش‌نیاز: موجودی با بهای مشخص، وگرنه قطعی‌سازی مغایرت بهای ندارد
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'موجودی و انبار')
  const adj = page.locator('section.panel:not(.page-help)', { hasText: 'موجودی اولیه و تعدیل انبار' })
  await adj.locator('select').nth(1).selectOption({ index: 1 })
  await adj.locator('input[type="number"]').first().fill('5')
  await adj.getByLabel('بهای واحد').fill('10000')
  await adj.locator('input[placeholder*="دلیل"]').fill('موجودی پایه انبارگردانی')
  await adj.getByRole('button', { name: 'ثبت تعدیل' }).click()
  await expect(page.locator('.alert.ok')).toContainText('تعدیل انبار ثبت شد')

  await navigateTo(page, 'انبارگردانی')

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

test('جای راهنما و کلید شب/روز عوض شده و هر دو با فاصلهٔ تاریخ/ساعت کنار هم‌نشین‌اند', async ({ page }) => {
  await page.goto('/')
  const brand = page.locator('.brand')
  const actions = page.locator('.topbar-actions')
  const bubble = brand.locator('.help-bubble')
  const toggle = actions.locator('.theme-toggle')
  const today = actions.locator('.today')
  await expect(bubble).toBeVisible()
  await expect(toggle).toBeVisible()
  await expect(today).toBeVisible()
  // راهنما کنار برند، کلید شب/روز کنار تاریخ
  await expect(actions.locator('.help-bubble')).toHaveCount(0)
  await expect(brand.locator('.theme-toggle')).toHaveCount(0)
  const gaps = await page.evaluate(() => ({
    brand: getComputedStyle(document.querySelector('.brand')!).gap,
    actions: getComputedStyle(document.querySelector('.topbar-actions')!).gap,
    today: getComputedStyle(document.querySelector('.today')!).gap,
  }))
  expect(gaps.brand).toBe(gaps.today)
  expect(gaps.actions).toBe(gaps.today)
  const nameBox = await page.locator('.brand-name').boundingBox()
  const bubbleBox = await bubble.boundingBox()
  const toggleBox = await toggle.boundingBox()
  const todayBox = await today.boundingBox()
  expect(nameBox).not.toBeNull()
  expect(bubbleBox).not.toBeNull()
  expect(toggleBox).not.toBeNull()
  expect(todayBox).not.toBeNull()
  // در RTL برند سمت راست است و حباب بلافاصله سمت چپ آن با فاصلهٔ ۷px
  expect(Math.abs(nameBox!.x - (bubbleBox!.x + bubbleBox!.width))).toBeLessThanOrEqual(10)
  // کلید شب/روز سمت راست تاریخ با فاصلهٔ ۷px
  expect(Math.abs(toggleBox!.x - (todayBox!.x + todayBox!.width))).toBeLessThanOrEqual(10)
  expect(toggleBox!.x).toBeGreaterThan(todayBox!.x)
})

test('بخش هشدار کاهش موجودی: عنوان و کلید به‌روزرسانی در سرصفحه و پاپ‌آپ کوتاه', async ({ page }) => {
  await page.goto('/')
  const section = page.locator('section.dashboard-stock')
  const heading = section.locator('.section-heading').first()
  await expect(heading.getByRole('heading', { name: 'هشدار کاهش موجودی' })).toBeVisible()
  const sync = heading.getByRole('button', { name: 'به‌روزرسانی اعلان‌ها' })
  await expect(sync).toBeVisible()
  // کلید باید در بالاترین قسمت سکشن و همراه عنوان باشد
  const headingBox = await heading.boundingBox()
  const sectionBox = await section.boundingBox()
  expect(headingBox).not.toBeNull()
  expect(sectionBox).not.toBeNull()
  expect(headingBox!.y - sectionBox!.y).toBeLessThan(40)
  await sync.click()
  const toast = page.locator('.toast')
  await expect(toast).toBeVisible()
  await expect(toast).toContainText('هشدارها به‌روز شد')
  await expect(toast).toContainText('جدید:')
  await page.waitForTimeout(1700)
  await expect(toast).toHaveCount(0)
})

test('کلید افزودن در فروش و خرید رنگ‌بندی اصلی برنامه را دارد', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')
  const salesAdd = page.locator('form').getByRole('button', { name: 'افزودن', exact: true })
  await expect(salesAdd).toHaveClass(/primary/)
  await navigateTo(page, 'خرید')
  const purchasesAdd = page.locator('form').getByRole('button', { name: 'افزودن', exact: true })
  await expect(purchasesAdd).toHaveClass(/primary/)
})

test('تب‌ها و چیپ‌های کالا و انبار وسط‌چین هستند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  const tabs = page.locator('.products-tabs')
  await expect(tabs).toBeVisible()
  const tabJustify = await tabs.evaluate((el) => getComputedStyle(el).justifyContent)
  expect(tabJustify).toBe('center')
  const chips = page.locator('.products-page .chips')
  const chipsJustify = await chips.evaluate((el) => getComputedStyle(el).justifyContent)
  expect(chipsJustify).toBe('center')
})

test('راهنمای درون‌بخشی هر بخش با کلید حبابی', async ({ page }) => {
  await page.goto('/')

  // راهنما پیش‌فرض پنهان است؛ حباب «راهنما» آن را باز می‌کند
  await expect(page.locator('.help-bubble').first()).toBeVisible()
  await expect(page.locator('.page-help')).toHaveCount(0)

  await page.locator('.help-bubble').first().click()
  await expect(page.locator('.page-help')).toContainText('راهنمای داشبورد')
  // Escape راهنما را می‌بندد
  await page.keyboard.press('Escape')
  await expect(page.locator('.page-help')).toHaveCount(0)

  // هر زبانه راهنمای خودش را دارد
  await navigateTo(page, 'فروش')
  await expect(page.locator('.page-help')).toHaveCount(0)
  await page.locator('.help-bubble').first().click()
  await expect(page.locator('.page-help')).toContainText('راهنمای فروش')
  await expect(page.locator('.page-help')).toContainText('F9')

  // راهنما وسط بخش با بلور ۱۰٪ و سه بخش توضیحی نمایش داده می‌شود
  await expect(page.locator('.help-overlay')).toBeVisible()
  const overlayStyle = await page.locator('.help-overlay').evaluate((el) => {
    const cs = getComputedStyle(el)
    return { backdrop: cs.backdropFilter || cs.webkitBackdropFilter, position: cs.position }
  })
  expect(overlayStyle.backdrop).toContain('blur(10px)')
  expect(overlayStyle.position).toBe('fixed')
  const modal = page.locator('.page-help.help-modal')
  await expect(modal).toContainText('در این بخش می‌توانید')
  await expect(modal).toContainText('تأثیر سایر بخش‌ها بر این بخش')
  await expect(modal).toContainText('تأثیر این بخش بر سایر بخش‌ها')
  const modalBox = await modal.boundingBox()
  const viewport = page.viewportSize()
  expect(modalBox).not.toBeNull()
  expect(viewport).not.toBeNull()
  expect(Math.abs((modalBox!.x + modalBox!.width / 2) - viewport!.width / 2)).toBeLessThanOrEqual(4)
  expect(Math.abs((modalBox!.y + modalBox!.height / 2) - viewport!.height / 2)).toBeLessThanOrEqual(4)

  // دکمهٔ بستن راهنما را می‌بندد
  await page.getByRole('button', { name: 'بستن راهنما' }).click()
  await expect(page.locator('.page-help')).toHaveCount(0)
})

test('مدیریت چک: ثبت، وصول و هشدار سررسید', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'چک‌ها')

  // ثبت چک دریافتی
  const chequeForm = page.locator('#cheque-create-form')
  await chequeForm.locator('select').first().selectOption('received')
  const contactSelect = chequeForm.locator('select').nth(1)
  const contactValue = await contactSelect.locator('option').nth(1).getAttribute('value')
  await contactSelect.selectOption(contactValue!)
  await chequeForm.getByLabel('مبلغ چک').fill('75000')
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
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'ایمپورت و کالای جدید')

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
  await openProductsTab(page, 'دسته‌بندی و فهرست کالاها')
  const card = page.locator('.pcard', { hasText: sku })
  await expect(card).toBeVisible()
  await expect(card).toContainText('۱۴۰۵')
})

test('جست‌وجوی کالا با نام در فروش و افزودن از پیشنهاد', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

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
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'ایمپورت و کالای جدید')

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
  await openProductsTab(page, 'دسته‌بندی و فهرست کالاها')
  const card = page.locator('.pcard', { hasText: sku })
  await expect(card).toBeVisible()
  await expect(card).toContainText('125٬000')

  // کلیک → مودال جزئیات کامل در مرکز
  await card.click()
  const panel = page.locator('.product-dossier')
  await expect(panel).toBeVisible()
  await expect(panel).toContainText(sku)
  await expect(panel).toContainText('موجودی')
  // ترتیب کلیدها: ذخیره تغییرات در جایگاه پایانی (جای بستن قبلی)
  const actions = panel.locator('.section-heading button')
  await expect(actions.last()).toHaveText('ذخیره تغییرات')
  await expect(panel.getByRole('button', { name: 'بستن' })).toHaveCount(0)

  // ویرایش نام — پس از ذخیره، مودال بسته می‌شود
  await panel.getByLabel('نام').fill('کالای کارت ویرایش‌شده')
  await panel.getByRole('button', { name: 'ذخیره تغییرات' }).click()
  await expect(page.getByText(/به‌روز شد/)).toBeVisible()
  await expect(panel).toHaveCount(0)
  await expect(page.locator('.pcard', { hasText: sku })).toContainText('ویرایش‌شده')

  // باز کردن دوباره و بستن با Escape
  await card.click()
  await expect(panel).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(panel).toHaveCount(0)

  // باز کردن دوباره و حذف — تأیید درون‌برنامه‌ای (بدون دیالوگ مرورگر)
  await card.click()
  await expect(panel).toBeVisible()
  await panel.getByRole('button', { name: 'حذف کالا' }).click()
  const dialog = page.locator('.confirm-dialog')
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'حذف', exact: true }).click()
  await expect(page.getByText(/حذف شد/)).toBeVisible()
  await expect(page.locator('.pcard', { hasText: sku })).toHaveCount(0)
})

test('جزئیات کالا و گردش کالا مودال مرکزی هستند و با Escape بسته می‌شوند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  const card = page.locator('.pcard', { hasText: 'SKU-DEMO-1' }).first()
  await card.click()
  const dossier = page.locator('.product-dossier')
  await expect(dossier).toBeVisible()
  const box = await dossier.boundingBox()
  const viewport = page.viewportSize()!
  expect(box).not.toBeNull()
  const centerX = box!.x + box!.width / 2
  expect(Math.abs(centerX - viewport.width / 2)).toBeLessThan(80)
  await dossier.getByRole('button', { name: 'گردش کالا' }).click()
  const cardex = page.locator('.product-cardex')
  await expect(cardex).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(cardex).toHaveCount(0)
  await expect(dossier).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dossier).toHaveCount(0)
})

test('فیلتر و حذف دسته‌بندی از چیپ‌ها', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')

  const name = `دسته آزمون ${Date.now()}`
  await page.getByPlaceholder('نام دسته‌بندی').fill(name)
  await page.getByRole('button', { name: 'افزودن دسته' }).click()
  await expect(page.getByText(`دسته‌بندی «${name}» ثبت شد`)).toBeVisible()

  const chip = page.locator('.chip', { hasText: name })
  await expect(chip).toBeVisible()

  // کلیک روی چیپ فیلتر را اعمال می‌کند
  await chip.click()
  await expect(page.locator('.chip.active', { hasText: name })).toBeVisible()

  // حذف دسته‌بندی خالی — تأیید درون‌برنامه‌ای
  await chip.locator('.chip-del').click()
  const dialog = page.locator('.confirm-dialog')
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'حذف', exact: true }).click()
  await expect(page.getByText(`دسته‌بندی «${name}» حذف شد`)).toBeVisible()
  await expect(page.locator('.chip', { hasText: name })).toHaveCount(0)
})

test('جزئیات سند با کلیک در همان جدول باز می‌شود', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فاکتورها')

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
  await navigateTo(page, 'خرید')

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
  await navigateTo(page, 'فروش')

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

test('نقش‌های طرف حساب چیپ گرد با علامت تایید هستند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'طرف حساب‌ها')
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'طرف حساب جدید' })
  const customer = panel.locator('.role-chip', { hasText: 'مشتری' })
  const supplier = panel.locator('.role-chip', { hasText: 'تأمین‌کننده' })
  await expect(customer).toHaveClass(/active/)
  await expect(customer.locator('.role-check')).toHaveText('✓')
  await expect(supplier).not.toHaveClass(/active/)
  await expect(supplier.locator('.role-check')).toHaveText('')
  const styles = await customer.evaluate((el) => {
    const cs = getComputedStyle(el)
    const input = el.querySelector('input') as HTMLElement
    return { radius: cs.borderRadius, bg: cs.backgroundColor, margin: cs.margin, inputOpacity: getComputedStyle(input).opacity, inputWidth: getComputedStyle(input).width }
  })
  expect(parseFloat(styles.radius)).toBeGreaterThanOrEqual(40)
  expect(styles.margin).not.toBe('0px')
  expect(styles.inputOpacity).toBe('0')
  expect(styles.inputWidth).toBe('1px')
  const supplierBg = await supplier.evaluate((el) => getComputedStyle(el).backgroundColor)
  expect(styles.bg).not.toBe(supplierBg)
  await supplier.click()
  await expect(supplier).toHaveClass(/active/)
  await expect(supplier.locator('.role-check')).toHaveText('✓')
})

test('ورودی تاریخ صندوق و مغایرت‌گیری هم‌ردیف و فشرده است', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'صندوق و بانک')
  const recon = page.locator('section.panel:not(.page-help)', { hasText: 'مغایرت‌گیری بانکی' })
  const row = recon.locator('#bank-reconciliation-form > .row').first()
  const dateField = row.locator('.date-field')
  const dateInput = dateField.locator('input.date-text')
  const select = row.locator('select').first()
  const dateBox = await dateInput.boundingBox()
  const selectBox = await select.boundingBox()
  const fieldBox = await dateField.boundingBox()
  expect(dateBox).not.toBeNull()
  expect(selectBox).not.toBeNull()
  expect(fieldBox).not.toBeNull()
  expect(dateBox!.width).toBeLessThanOrEqual(100)
  expect(fieldBox!.width).toBeLessThanOrEqual(240)
  expect(Math.abs(dateBox!.height - selectBox!.height)).toBeLessThanOrEqual(1)
  expect(Math.abs(dateBox!.y - selectBox!.y)).toBeLessThanOrEqual(2)
  const overflow = await row.evaluate((el) => el.scrollWidth - el.clientWidth)
  expect(overflow).toBeLessThanOrEqual(1)
  // متن «حساب» و «تاریخ صورت‌حساب» داخل خود سلکتور و ورودی قرار دارند
  await expect(select).toHaveValue('')
  await expect(select.locator('option').first()).toHaveText('حساب')
  await expect(dateInput).toHaveAttribute('placeholder', 'تاریخ صورت‌حساب')
  await expect(row.locator('.inline-label')).toHaveCount(0)
  // لیبل‌های حاوی ورودی تاریخ در صندوق هم‌ارتفاع با لیبل‌های اطراف‌اند
  const moveRow = page.locator('#cash-move-form .form-row').first()
  const labelHeights = await moveRow.locator('.inline-label').evaluateAll((els) => els.map((el) => Math.round(el.getBoundingClientRect().height)))
  expect(labelHeights.length).toBeGreaterThanOrEqual(2)
  expect(Math.max(...labelHeights) - Math.min(...labelHeights)).toBeLessThanOrEqual(1)
  // ورودی تاریخ هم‌عرض سلکتورها و ورودی‌های هم‌ردیف است
  const controlWidths = await moveRow
    .locator('label.inline-label > select, label.inline-label > input, label.inline-label .date-control input.date-text')
    .evaluateAll((els) => els.map((el) => Math.round(el.getBoundingClientRect().width)))
  expect(controlWidths.length).toBe(4)
  expect(Math.max(...controlWidths) - Math.min(...controlWidths)).toBeLessThanOrEqual(1)
  // فشرده‌سازی فقط در صفحهٔ صندوق و بانک اعمال می‌شود
  await navigateTo(page, 'هزینه‌ها')
  const expenseDateField = page.locator('.date-field').first()
  await expect(expenseDateField).toBeVisible()
  const expenseDir = await expenseDateField.evaluate((el) => getComputedStyle(el).flexDirection)
  expect(expenseDir).toBe('row')
})

test('طرف حساب‌ها: گروه‌بندی، ویرایش و حذف', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'طرف حساب‌ها')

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

  // کلیدهای ذخیره و حذف در نوار بالای سکشن کنار «بستن» هستند:
  // ترتیب DOM برای ردیف راست‌به‌چپ: بستن، حذف طرف حساب، ذخیره تغییرات (جایگاه قبلی بستن)
  const header = panel.locator(':scope > .row').first()
  await expect(header.getByRole('button')).toHaveText(['بستن', 'حذف طرف حساب', 'ذخیره تغییرات'])
  await expect(panel.locator('form#contact-edit-form').getByRole('button')).toHaveCount(0)

  // ویرایش نام
  await panel.getByPlaceholder('نام').fill(`${name} ویرایش`)
  await panel.getByRole('button', { name: 'ذخیره تغییرات' }).click()
  await expect(page.locator('.alert.ok')).toContainText('به‌روز شد')
  await expect(page.locator('tbody tr', { hasText: `${name} ویرایش` })).toBeVisible()

  // حذف — تأیید درون‌برنامه‌ای
  await panel.getByRole('button', { name: 'حذف طرف حساب' }).click()
  const dialog = page.locator('.confirm-dialog')
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'حذف', exact: true }).click()
  await expect(page.locator('.alert.ok')).toContainText('حذف شد')
  // طرف حساب غیرفعال از فهرست حذف می‌شود
  await expect(page.locator('tbody tr', { hasText: `${name} ویرایش` })).toHaveCount(0)
})

test('تسویه بدهی قبلی مشتری همراه فاکتور جدید', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')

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
  await expect(quick).toBeHidden()
  const selectedCustomer = page.locator('label', { hasText: 'مشتری:' }).locator('select')
  await expect(selectedCustomer.locator('option:checked')).toContainText(customerName)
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
  await navigateTo(page, 'صندوق و بانک')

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

  // حذف کامل حساب بدون تراکنش — تأیید درون‌برنامه‌ای
  await editedRow.getByRole('button', { name: 'حذف' }).click()
  const dialog = page.locator('.confirm-dialog')
  await expect(dialog).toBeVisible()
  await dialog.getByRole('button', { name: 'حذف', exact: true }).click()
  await expect(page.locator('.alert.ok')).toContainText('حذف شد')
  await expect(page.locator('tbody tr', { hasText: `${name} ویرایش` })).toHaveCount(0)
})

test('تعدیل دستی مانده حساب صندوق', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'صندوق و بانک')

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


test('تم روشن و تیره انتخاب کاربر را حفظ می‌کند و کلید شب/روز نام روز جاری را نشان می‌دهد', async ({ page }) => {
  await page.goto('/')
  const root = page.locator('html')
  const toggle = page.locator('.theme-toggle')
  const expectedDay = await page.evaluate(
    () => ['یکشنبه', 'دوشنبه', 'سه‌شنبه', 'چهارشنبه', 'پنجشنبه', 'جمعه', 'شنبه'][new Date().getDay()],
  )

  await expect(root).toHaveAttribute('data-theme', 'dark')
  await expect(toggle).toHaveAttribute('aria-pressed', 'true')
  await expect(toggle.locator('.theme-toggle-day')).toHaveText(expectedDay)
  await expect(toggle.locator('.theme-toggle-icon')).toHaveText('☾')
  await toggle.click()

  await expect(root).toHaveAttribute('data-theme', 'light')
  await expect(toggle).toHaveAttribute('aria-pressed', 'false')
  await expect(toggle.locator('.theme-toggle-day')).toHaveText(expectedDay)
  await expect(toggle.locator('.theme-toggle-icon')).toHaveText('☼')

  await page.reload()
  await expect(root).toHaveAttribute('data-theme', 'light')
  await expect(page.locator('.theme-toggle')).toBeVisible()
})

test('برند بدون زیرعنوان است و کلید شب/روز هم‌ارتفاع تاریخ/ساعت با رنگ متضاد کنار آن قرار دارد', async ({ page }) => {
  await page.goto('/')
  const header = page.locator('header.topbar')
  await expect(header).not.toContainText('حسابداری و مدیریت فروشگاه')
  const brand = page.locator('.brand')
  const actions = page.locator('.topbar-actions')
  const toggle = actions.locator('.theme-toggle')
  const today = actions.locator('.today')
  await expect(toggle).toBeVisible()
  await expect(today).toBeVisible()
  const toggleBox = await toggle.boundingBox()
  const todayBox = await today.boundingBox()
  expect(toggleBox).not.toBeNull()
  expect(todayBox).not.toBeNull()
  // کلید شب/روز هم‌ارتفاع جعبهٔ تاریخ/ساعت و کنار آن است
  expect(Math.abs(toggleBox!.height - todayBox!.height)).toBeLessThanOrEqual(1)
  expect(Math.abs(toggleBox!.y - todayBox!.y)).toBeLessThanOrEqual(1)
  expect(toggleBox!.x).toBeGreaterThan(todayBox!.x)
  expect(Math.abs(toggleBox!.x - (todayBox!.x + todayBox!.width))).toBeLessThanOrEqual(14)
  const gaps = await page.evaluate(() => ({
    brand: getComputedStyle(document.querySelector('.brand')!).gap,
    today: getComputedStyle(document.querySelector('.today')!).gap,
  }))
  expect(gaps.brand).toBe(gaps.today)
  const brandName = page.locator('.brand-name')
  const bubbleBox = await brand.locator('.help-bubble').boundingBox()
  const nameBox = await brandName.boundingBox()
  expect(bubbleBox).not.toBeNull()
  expect(nameBox).not.toBeNull()
  expect(Math.abs(nameBox!.x - (bubbleBox!.x + bubbleBox!.width))).toBeLessThanOrEqual(12)
  for (const theme of ['dark', 'light']) {
    await page.evaluate((value) => { document.documentElement.dataset.theme = value }, theme)
    const styles = await page.evaluate(() => {
      const name = getComputedStyle(document.querySelector('.brand-name')!)
      const btn = getComputedStyle(document.querySelector('.theme-toggle')!)
      return { nameBg: name.backgroundColor, nameColor: name.color, btnBg: btn.backgroundColor, btnColor: btn.color }
    })
    expect(styles.nameBg).not.toBe(styles.btnBg)
    expect(styles.nameColor).not.toBe(styles.btnColor)
  }
})

test('کنتراست دکمهٔ اصلی و متن کم‌رنگ در هر دو تم حداقل WCAG AA را دارد', async ({ page }) => {
  await page.goto('/')
  // رنگ‌ها هنگام تغییر تم transition دارند؛ برای اندازه‌گیری پایدار، transitionها را خاموش می‌کنیم.
  await page.addStyleTag({ content: '* { transition: none !important; }' })
  const ratios = async () => page.evaluate(() => {
    const luminance = (color: string) => {
      const channels = color.match(/[\d.]+/g)?.slice(0, 3).map(Number) ?? []
      const linear = channels.map((value) => {
        const channel = value / 255
        return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4
      })
      return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
    }
    const ratio = (foreground: string, background: string) => {
      const values = [luminance(foreground), luminance(background)].sort((a, b) => b - a)
      return (values[0] + 0.05) / (values[1] + 0.05)
    }
    const button = document.querySelector('button.primary')!
    let muted = document.querySelector('.muted')
    if (!muted) {
      muted = document.createElement('span')
      muted.className = 'muted'
      document.body.appendChild(muted)
    }
    const placeholder = document.createElement('input')
    placeholder.placeholder = 'contrast probe'
    document.body.appendChild(placeholder)
    const buttonStyle = getComputedStyle(button)
    const mutedStyle = getComputedStyle(muted)
    const placeholderStyle = getComputedStyle(placeholder, '::placeholder')
    const result = {
      button: ratio(buttonStyle.color, buttonStyle.backgroundColor),
      muted: ratio(mutedStyle.color, getComputedStyle(muted.closest('.panel, .card, .page-help') ?? document.body).backgroundColor),
      placeholder: ratio(placeholderStyle.color, getComputedStyle(placeholder).backgroundColor),
    }
    placeholder.remove()
    return result
  })
  for (const theme of ['dark', 'light'] as const) {
    if (theme === 'light') await page.locator('.theme-toggle').click()
    const result = await ratios()
    expect(result.button, `primary button contrast in ${theme} theme`).toBeGreaterThanOrEqual(4.5)
    expect(result.muted, `muted text contrast in ${theme} theme`).toBeGreaterThanOrEqual(4.5)
    expect(result.placeholder, `placeholder contrast in ${theme} theme`).toBeGreaterThanOrEqual(4.5)
  }
})

test('کنترل‌های متنی هندسهٔ مشترک دارند و چک‌باکس به اندازهٔ ورودی کشیده نمی‌شود', async ({ page }) => {
  await page.goto('/')
  const geometry = await page.evaluate(() => {
    const textInput = document.createElement('input')
    textInput.type = 'text'
    document.body.appendChild(textInput)
    const checkbox = document.createElement('input')
    checkbox.type = 'checkbox'
    document.body.appendChild(checkbox)
    const button = document.createElement('button')
    document.body.appendChild(button)
    const result = {
      textInputHeight: getComputedStyle(textInput).height,
      buttonHeight: getComputedStyle(button).height,
      checkboxMinHeight: getComputedStyle(checkbox).minHeight,
    }
    textInput.remove()
    checkbox.remove()
    button.remove()
    return result
  })
  expect(geometry.textInputHeight).toBe('44px')
  expect(geometry.buttonHeight).toBe('44px')
  expect(geometry.checkboxMinHeight).not.toBe('44px')
})


test('صفحه از URL باز می‌شود و پیمایش مرورگر وضعیت ناوبری را بازیابی می‌کند', async ({ page }) => {
  await page.goto('/#products')
  await expect(page.locator('button.nav-trigger.active', { hasText: 'کالا و انبار' })).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('heading', { name: /فهرست کالاها/ })).toBeVisible()

  await navigateTo(page, 'فروش')
  await expect(page).toHaveURL(/#sales$/)
  await expect(page.locator('button.nav-trigger.active', { hasText: 'عملیات' })).toHaveAttribute('aria-current', 'page')

  await page.goBack()
  await expect(page).toHaveURL(/#products$/)
  await expect(page.locator('button.nav-trigger.active', { hasText: 'کالا و انبار' })).toHaveAttribute('aria-current', 'page')

  await page.reload()
  await expect(page.locator('button.nav-trigger.active', { hasText: 'کالا و انبار' })).toHaveAttribute('aria-current', 'page')
})

test('چیدمان داشبورد و صندوق فروش در اندازه‌های تبلت بزرگ و مینی‌لپ‌تاپ از عرض صفحه بیرون نمی‌زند', async ({ page }) => {
  // Supported minimum: large landscape tablets and compact laptops.
  // Phone-sized viewports are intentionally out of product scope.
  const viewports = [
    { width: 1366, height: 768 },
    { width: 1280, height: 720 },
    { width: 1024, height: 768 },
    { width: 1024, height: 600 },
  ]

  await page.goto('/')
  for (const viewport of viewports) {
    await page.setViewportSize(viewport)
    await expect(page.locator('.topbar')).toBeVisible()
    await expect(page.locator('nav.tabs')).toBeVisible()
    const dashboardWidth = await page.evaluate(() => ({
      viewport: document.documentElement.clientWidth,
      document: document.documentElement.scrollWidth,
    }))
    expect(
      dashboardWidth.document,
      `dashboard horizontal overflow at ${viewport.width}px: ${JSON.stringify(dashboardWidth)}`,
    ).toBeLessThanOrEqual(dashboardWidth.viewport + 1)
  }

  await navigateTo(page, 'فروش')
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن', exact: true }).click()
  await expect(page.locator('table tbody tr').first()).toBeVisible()

  for (const viewport of viewports) {
    await page.setViewportSize(viewport)
    await expect(page.getByRole('heading', { name: /فروش سریع/ })).toBeVisible()
    const salesWidth = await page.evaluate(() => ({
      viewport: document.documentElement.clientWidth,
      document: document.documentElement.scrollWidth,
    }))
    expect(
      salesWidth.document,
      `sales horizontal overflow at ${viewport.width}px: ${JSON.stringify(salesWidth)}`,
    ).toBeLessThanOrEqual(salesWidth.viewport + 1)
  }
})

test('تمام صفحات اصلی در عرض حداقل ۱۰۲۴ پیکسل سرریز افقی سند ندارند', async ({ page }) => {
  await page.goto('/')
  const destinations = [
    'داشبورد', 'فروش', 'خرید', 'فاکتورها', 'کالاها و انبار',
    'انبارگردانی', 'صندوق و بانک', 'طرف حساب‌ها', 'هزینه‌ها',
    'چک‌ها', 'گزارش‌ها', 'تنظیمات',
  ]
  for (const width of [1366, 1024]) {
    await page.setViewportSize({ width, height: 768 })
    for (const destination of destinations) {
      await navigateTo(page, destination)
      await expect(page.locator('main.content > .stack')).toBeVisible({ timeout: 10000 })
      const dimensions = await page.evaluate(() => ({
        viewport: document.documentElement.clientWidth,
        document: document.documentElement.scrollWidth,
      }))
      expect(
        dimensions.document,
        `${destination} overflows horizontally at ${width}px: ${JSON.stringify(dimensions)}`,
      ).toBeLessThanOrEqual(dimensions.viewport + 1)
    }
  }
})

test('میان‌برهای صندوق ثبت هم‌زمان یک فروش را دوبار اجرا نمی‌کنند', async ({ page }) => {
  let draftRequests = 0
  await page.route('**/api/sales/drafts', async (route) => {
    draftRequests += 1
    await new Promise((resolve) => setTimeout(resolve, 250))
    await route.continue()
  })

  await page.goto('/')
  await navigateTo(page, 'فروش')
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن', exact: true }).click()
  await expect(page.locator('table tbody tr').first()).toBeVisible()

  await page.keyboard.press('F9')
  await page.keyboard.press('Control+Enter')
  await expect(page.locator('.alert.ok')).toContainText('ثبت شد', { timeout: 15000 })
  expect(draftRequests).toBe(1)
})

test('برگشت از فروش: ثبت برگشت جزئی از فاکتور قطعی', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فاکتورها')
  await expect(page.locator('table tbody tr').first()).toBeVisible()

  // یک فاکتور فروش با قلم قابل برگشت پیدا می‌کنیم (دکمهٔ «برگشت» در جزئیات)
  const rows = page.locator('table > tbody > tr.clickable')
  const count = await rows.count()
  let found = false
  for (let i = 0; i < count && !found; i++) {
    await rows.nth(i).click()
    await expect(page.locator('.inline-detail table.inner tbody tr').first()).toBeVisible()
    const returnButton = page.locator('.inline-detail table.inner button', { hasText: 'برگشت' })
    if ((await returnButton.count()) > 0) {
      await returnButton.first().click()
      found = true
      break
    }
    // بستن جزئیات این ردیف و رفتن به ردیف بعدی
    await rows.nth(i).click()
  }
  expect(found, 'فاکتور فروش با قلم قابل برگشت باید در داده نمایشی باشد').toBe(true)

  // جعبهٔ برگشت باز شد؛ مقدار پیش‌فرض ۱ و وضعیت «قابل فروش» است
  const box = page.locator('div.no-print', { hasText: 'باقی‌مانده قابل برگشت' })
  await expect(box).toBeVisible()
  await box.locator('input[type="number"]').fill('1')
  await box.locator('[data-testid="return-quality"]').selectOption('sellable')
  await box.getByRole('button', { name: 'ثبت برگشت' }).click()

  // اگر مطالبه قبلاً تسویه شده باشد، سرور حساب بازپرداخت می‌خواهد؛ حساب اول را
  // انتخاب می‌کنیم و دوباره ثبت می‌کنیم.
  const ok = page.locator('.inline-detail .alert.ok')
  const needAccount = await page
    .locator('.inline-detail .alert.error')
    .isVisible({ timeout: 1500 })
    .catch(() => false)
  if (needAccount) {
    await box.locator('[data-testid="refund-account"]').selectOption({ index: 1 })
    await box.getByRole('button', { name: 'ثبت برگشت' }).click()
  }
  await expect(ok).toBeVisible()
  await expect(ok).toContainText('ثبت شد')
  await expect(ok).toContainText(/SR-\d{4}-\d+/)

  // ستون «برگشتی» قلم باید عدد برگشت‌خورده را نشان دهد
  const returnedCells = page.locator('.inline-detail table.inner tbody tr td:nth-child(8)')
  await expect(returnedCells.filter({ hasText: '1' }).first()).toBeVisible()
})

test('برگشت از خرید: ثبت برگشت جزئی از فاکتور خرید قطعی', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فاکتورها')
  await page.getByRole('button', { name: 'فاکتورهای خرید' }).click()
  await expect(page.locator('table tbody tr').first()).toBeVisible()

  const rows = page.locator('table > tbody > tr.clickable')
  const count = await rows.count()
  let found = false
  for (let i = 0; i < count && !found; i++) {
    await rows.nth(i).click()
    await expect(page.locator('.inline-detail table.inner tbody tr').first()).toBeVisible()
    const returnButton = page.locator('.inline-detail table.inner button', { hasText: 'برگشت' })
    if ((await returnButton.count()) > 0) {
      await returnButton.first().click()
      found = true
      break
    }
    await rows.nth(i).click()
  }
  expect(found, 'فاکتور خرید با قلم قابل برگشت باید در داده نمایشی باشد').toBe(true)

  const box = page.locator('div.no-print', { hasText: 'باقی‌مانده قابل برگشت' })
  await expect(box).toBeVisible()
  await box.locator('input[type="number"]').fill('1')
  await box.getByRole('button', { name: 'ثبت برگشت' }).click()

  const ok = page.locator('.inline-detail .alert.ok')
  await expect(ok).toBeVisible()
  await expect(ok).toContainText('ثبت شد')
  await expect(ok).toContainText(/PR-\d{4}-\d+/)
})

test('نمایش مبالغ به تومان با تنظیم واحد نمایش', async ({ page }) => {
  const setDisplay = async (value: 'rial' | 'toman') => {
    await navigateTo(page, 'تنظیمات')
    const select = page.getByLabel('واحد نمایش مبالغ')
    await expect(select).toBeVisible()
    if (await select.inputValue() !== value) {
      await select.selectOption(value)
      const field = page.locator('.setting-field').filter({ has: select })
      await field.getByRole('button', { name: 'ذخیره' }).click()
      await expect(page.locator('.alert.ok')).toContainText('ذخیره شد')
    }
  }

  await page.goto('/')
  try {
    await setDisplay('toman')
    await navigateTo(page, 'داشبورد')
    await expect(page.locator('.card').first()).toContainText('تومان')
  } finally {
    await setDisplay('rial')
  }
})

test('ثبت سند اصلاحی دستی متوازن از گزارش‌ها', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'سند اصلاحی')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'سند اصلاحی دستی' })
  await expect(panel).toBeVisible()

  // ابتدا سند نامتوازن باید در سمت کلاینت رد شود
  await panel.getByLabel('شرح سند اصلاحی').fill('سند نامتوازن آزمون')
  await panel.getByLabel('حساب خط 1').selectOption('5101')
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

test('انتقال کالا بین مکان‌ها از صفحهٔ انبارگردانی', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'انبارگردانی')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'انتقال بین مکان‌ها' })
  await expect(panel).toBeVisible()
  await panel.getByLabel('کالای انتقال').selectOption({ index: 1 })
  await panel.getByLabel('مکان مبدأ').selectOption('loc-main')
  await panel.getByLabel('مکان مقصد').selectOption('loc-quarantine')
  await panel.getByLabel('مقدار انتقال').fill('1')
  await panel.getByRole('button', { name: 'ثبت انتقال' }).click()

  const ok = panel.locator('.alert.ok')
  await expect(ok).toBeVisible()
  await expect(ok).toContainText('TR-')
  await expect(ok).toContainText('ثبت شد')
})

test('مغایرت‌گیری صورت‌حساب بانک', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'صندوق و بانک')

  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'مغایرت‌گیری بانکی' })
  await expect(panel).toBeVisible()
  await panel.getByLabel('حساب مغایرت‌گیری').selectOption({ index: 1 })
  await panel.getByLabel('ردیف‌های صورت‌حساب').fill('2026-06-15,12345,واریز آزمون')
  await panel.getByRole('button', { name: 'تطبیق صورت‌حساب' }).click()
  await expect(panel).toContainText('مانده دفتری:')
  await expect(panel).toContainText('فقط در صورت‌حساب')
  await expect(panel).toContainText('تطبیق‌خورده:')
})

test('تخفیف کل فاکتور فروش در جمع نمایشی اعمال می‌شود', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  const totals = page.locator('.totals')
  await expect(totals).toContainText('مبلغ کالا پس از تخفیف سطری')
  await totals.locator('.numpad-field', { hasText: 'تخفیف کل فاکتور' }).locator('input').fill('10000')
  await expect(totals).toContainText('مبلغ کالا پس از تخفیف کل')
  await expect(totals).toContainText('مبلغ کل')
})


test('تنظیمات رابط کاربری کنترل‌های معنادار و محدودیت‌های واقعی را نشان می‌دهد', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'تنظیمات')
  await page.getByRole('tab', { name: 'فروشگاه' }).click()
  await expect(page.getByLabel('واحد پول پایه')).toBeDisabled()
  await page.getByRole('tab', { name: 'رابط کاربری' }).click()
  await expect(page.getByLabel('تقویم نمایش')).toBeDisabled()
  await expect(page.getByLabel('زبان رابط کاربری')).toBeDisabled()
  const display = page.getByLabel('واحد نمایش مبالغ')
  const original = await display.inputValue()
  const next = original === 'toman' ? 'rial' : 'toman'
  await display.selectOption(next)
  const field = page.locator('.setting-field').filter({ has: display })
  const save = field.getByRole('button', { name: 'ذخیره' })
  await expect(save).toBeEnabled()
  await save.click()
  await expect(save).toBeDisabled()
  await expect(display).toHaveValue(next)
  await expect(field.getByRole('button', { name: 'ذخیره' })).toHaveText('ذخیره', { timeout: 10000 })
  await display.selectOption(original)
  await field.getByRole('button', { name: 'ذخیره' }).click()
  await expect(field.getByRole('button', { name: 'ذخیره' })).toBeDisabled()
})


test('ناوبری بازشده اندازه ثابت نوار را در دسکتاپ و موبایل حفظ می‌کند', async ({ page }) => {
  await page.goto('/')
  const nav = page.locator('nav.app-nav')
  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 1024, height: 768 },
    { width: 390, height: 844 },
  ]) {
    await page.setViewportSize(viewport)
    const before = await nav.boundingBox()
    await nav.getByRole('button', { name: /کالا و انبار/ }).click()
    const after = await nav.boundingBox()
    expect(before).not.toBeNull()
    expect(after).not.toBeNull()
    expect(after!.height).toBeCloseTo(before!.height, 0)
    expect(after!.width).toBeCloseTo(before!.width, 0)
    const panel = nav.locator('.nav-expanded-panel')
    await expect(panel).toBeVisible()
    await expect(panel.getByRole('button', { name: /کالاها و انبار/ })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(panel).toHaveCount(0)
  }
})

test('اقدام اصلی سکشن‌ها کنار عنوان سکشن قرار دارد', async ({ page }) => {
  await page.goto('/')
  const checks = [
    { tab: 'کالاها', productsTab: 'موجودی و انبار', heading: 'موجودی اولیه و تعدیل انبار', action: 'ثبت تعدیل' },
    { tab: 'کالاها', productsTab: 'دسته‌بندی و فهرست کالاها', heading: 'دسته‌بندی کالا', action: 'افزودن دسته' },
    { tab: 'انبارگردانی', heading: 'انتقال بین مکان‌ها', action: 'ثبت انتقال' },
    { tab: 'صندوق و بانک', heading: 'مغایرت‌گیری بانکی', action: 'تطبیق صورت‌حساب' },
    { tab: 'هزینه‌ها', heading: 'ثبت هزینه', action: 'ثبت هزینه' },
    { tab: 'چک‌ها', heading: 'ثبت چک', action: 'ثبت چک' },
    { tab: 'گزارش‌ها', reportsTab: 'سند اصلاحی', heading: 'سند اصلاحی دستی', action: 'ثبت سند اصلاحی' },
  ]
  for (const item of checks) {
    await navigateTo(page, item.tab)
    if ('productsTab' in item && item.productsTab) await openProductsTab(page, item.productsTab)
    if ('reportsTab' in item && item.reportsTab) await openReportsTab(page, item.reportsTab)
    const heading = page.locator('.section-heading').filter({ has: page.getByRole('heading', { name: item.heading, exact: true }) }).first()
    await expect(heading).toBeVisible()
    await expect(heading.getByRole('button', { name: item.action })).toBeVisible()
  }
  await navigateTo(page, 'تنظیمات')
  await page.getByRole('tab', { name: 'پشتیبان‌گیری' }).click()
  const backupHeading = page.locator('.settings-tab-panel .section-heading').first()
  await expect(backupHeading.getByRole('heading', { name: 'پشتیبان‌گیری' })).toBeVisible()
  await expect(backupHeading.getByRole('button', { name: 'پشتیبان‌گیری اکنون' })).toBeVisible()
})

test('تنظیمات پشتیبان‌گیری در همان تب و بدون کارت تکراری نمایش داده می‌شود', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'تنظیمات')
  await page.getByRole('tab', { name: 'پشتیبان‌گیری' }).click()
  await expect(page.locator('.settings-tab-panel')).toContainText('تنظیمات پشتیبان‌گیری')
  await expect(page.locator('.settings-page > .panel')).toHaveCount(1)
  await expect(page.getByLabel('پشتیبان‌گیری خودکار')).toBeVisible()
  await expect(page.getByLabel('فاصله پشتیبان‌گیری (ساعت)')).toBeVisible()
})

test('جدول‌های مستقیم داخل سکشن از عرض سکشن تجاوز نمی‌کنند', async ({ page }) => {
  await page.goto('/')
  for (const tab of ['صندوق و بانک', 'چک‌ها', 'گزارش‌ها', 'تنظیمات']) {
    await navigateTo(page, tab)
    const panels = page.locator('.content .panel:visible')
    const count = await panels.count()
    for (let i = 0; i < count; i++) {
      const panel = panels.nth(i)
      const table = panel.locator(':scope > table').first()
      if (await table.count()) {
        const panelBox = await panel.boundingBox()
        const tableBox = await table.boundingBox()
        expect(panelBox).not.toBeNull()
        expect(tableBox).not.toBeNull()
        expect(tableBox!.width).toBeLessThanOrEqual(panelBox!.width + 1)
      }
    }
  }
})

test('تب‌های گزارش‌ها و تنظیمات وسط‌چین هستند و تب‌های گزارش‌ها محتوا را جابه‌جا می‌کنند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'گزارش‌ها')
  const reportTabs = page.locator('.reports-tabs')
  await expect(reportTabs).toBeVisible()
  expect(await reportTabs.evaluate((el) => getComputedStyle(el).justifyContent)).toBe('center')
  await expect(reportTabs.getByRole('tab')).toHaveCount(5)
  await expect(reportTabs.getByRole('tab', { name: 'سود و زیان و ترازنامه' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('heading', { name: 'صورت سود و زیان' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'دفتر کل حساب' })).toHaveCount(0)
  await openReportsTab(page, 'دفتر و سفارش‌ها')
  await expect(page.getByRole('heading', { name: 'دفتر کل حساب' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'صورت سود و زیان' })).toHaveCount(0)
  await expect(page.locator('#reports-tab-panel')).toHaveAttribute('role', 'tabpanel')

  await navigateTo(page, 'تنظیمات')
  const settingsTabs = page.locator('.settings-tabs')
  await expect(settingsTabs).toBeVisible()
  expect(await settingsTabs.evaluate((el) => getComputedStyle(el).justifyContent)).toBe('center')
})

test('سند اصلاحی دستی: افزودن خط سمت راست ثبت و جدول وسط‌چین است', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'سند اصلاحی')
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'سند اصلاحی دستی' })
  const heading = panel.locator('.section-heading')
  const addLine = heading.getByRole('button', { name: 'افزودن خط' })
  const submit = heading.getByRole('button', { name: 'ثبت سند اصلاحی' })
  await expect(addLine).toBeVisible()
  await expect(submit).toBeVisible()
  const addBox = await addLine.boundingBox()
  const submitBox = await submit.boundingBox()
  expect(addBox).not.toBeNull()
  expect(submitBox).not.toBeNull()
  // در چیدمان راست‌به‌چپ، افزودن خط باید سمت راست ثبت سند باشد
  expect(addBox!.x).toBeGreaterThan(submitBox!.x)
  expect(Math.abs(addBox!.y - submitBox!.y)).toBeLessThanOrEqual(2)
  const rowsBefore = await panel.locator('table.inner tbody tr').count()
  await addLine.click()
  await expect(panel.locator('table.inner tbody tr')).toHaveCount(rowsBefore + 1)
  const styles = await panel.locator('table.inner').evaluate((table) => {
    const cs = getComputedStyle(table)
    const th = table.querySelector('th')
    const td = table.querySelector('td')
    return {
      marginLeft: cs.marginLeft,
      marginRight: cs.marginRight,
      thAlign: th ? getComputedStyle(th).textAlign : '',
      tdAlign: td ? getComputedStyle(td).textAlign : '',
      width: table.getBoundingClientRect().width,
      panelWidth: table.parentElement!.getBoundingClientRect().width,
    }
  })
  expect(styles.thAlign).toBe('center')
  expect(styles.tdAlign).toBe('center')
  expect(Math.abs(styles.width - styles.panelWidth)).toBeLessThanOrEqual(2)
})

test('تنظیمات: توضیح تکراری هم‌نام با برچسب نمایش داده نمی‌شود', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'تنظیمات')
  await page.getByRole('tab', { name: 'فروشگاه' }).click()
  const panel = page.locator('section.settings-tab-panel')
  await expect(panel.locator('.setting-field-copy label', { hasText: 'واحد پول پایه' })).toBeVisible()
  await expect(panel.locator('.setting-field-copy span.muted', { hasText: /^واحد پول پایه$/ })).toHaveCount(0)
  await page.getByRole('tab', { name: 'رابط کاربری' }).click()
  await expect(panel.locator('.setting-field-copy label', { hasText: 'تقویم نمایش' })).toBeVisible()
  await expect(panel.locator('.setting-field-copy label', { hasText: 'زبان رابط کاربری' })).toBeVisible()
  await expect(panel.locator('.setting-field-copy span.muted', { hasText: /^تقویم نمایش$/ })).toHaveCount(0)
  await expect(panel.locator('.setting-field-copy span.muted', { hasText: /^زبان رابط کاربری$/ })).toHaveCount(0)
})

test('سند اصلاحی دستی: تاریخ سند به‌صورت placeholder داخل ورودی است', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'گزارش‌ها')
  await openReportsTab(page, 'سند اصلاحی')
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'سند اصلاحی دستی' })
  await expect(panel.locator('.date-label')).toHaveCount(0)
  const dateInput = panel.locator('.date-field input.date-text')
  await expect(dateInput).toHaveAttribute('placeholder', 'تاریخ سند')
  await expect(dateInput).toHaveValue(/^[۰-۹]{4}\/[۰-۹]{2}\/[۰-۹]{2}$/)
})

test('چک‌ها: ورودی مبلغ میلیاردی با جداکننده هزارگان و ثبت درست', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'چک‌ها')
  const form = page.locator('#cheque-create-form')
  const amountInput = form.getByLabel('مبلغ چک')
  await expect(amountInput).toBeVisible()
  await amountInput.fill('1250000000')
  await expect(amountInput).toHaveValue('1,250,000,000')
  const contactSelect = form.locator('select').nth(1)
  await contactSelect.selectOption({ index: 1 })
  const chequeNo = `CHK-BIG-${Date.now()}`
  await form.getByPlaceholder('شماره چک').fill(chequeNo)
  await form.getByPlaceholder('بانک').fill('ملت')
  await page.getByRole('button', { name: 'ثبت چک' }).click()
  await expect(page.locator('.alert.ok')).toContainText('چک ثبت شد')
  const row = page.locator('tbody tr', { hasText: chequeNo })
  await expect(row).toContainText('1٬250٬000٬000')
})

test('ورودی مبلغ هزینه و چک: جای‌نگهدار 100,000,000 ریال و ظرفیت ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'هزینه‌ها')
  const panel = page.locator('section.panel:not(.page-help)', { hasText: 'ثبت هزینه' })
  const amount = panel.getByLabel('مبلغ هزینه')
  await expect(amount).toHaveAttribute('placeholder', '100,000,000 ریال')
  await amount.fill('999999999999')
  await expect(amount).toHaveValue('999,999,999,999')
  await amount.fill('1234567890123')
  await expect(amount).toHaveValue('999,999,999,999')

  await navigateTo(page, 'چک‌ها')
  const chequeAmount = page.locator('#cheque-create-form').getByLabel('مبلغ چک')
  await expect(chequeAmount).toHaveAttribute('placeholder', '100,000,000 ریال')
  await chequeAmount.fill('999999999999')
  await expect(chequeAmount).toHaveValue('999,999,999,999')
})

test('ورودی قیمت کالا: جای‌نگهدار 100,000,000 ریال و ظرفیت ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'ایمپورت و کالای جدید')
  const price = page.locator('section.product-create').getByLabel('قیمت فروش')
  await expect(price).toHaveAttribute('placeholder', '100,000,000 ریال')
  await price.fill('999999999999')
  await expect(price).toHaveValue('999,999,999,999')
  await price.fill('1234567890123')
  await expect(price).toHaveValue('999,999,999,999')
})

test('ورودی قیمت واحد فروش: جای‌نگهدار 100,000,000 ریال و ظرفیت ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')
  const barcode = page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید')
  await barcode.fill('6260102345674')
  await barcode.press('Enter')
  const unitPrice = page.locator('.numpad-input').first()
  await expect(unitPrice).toHaveAttribute('placeholder', '100,000,000 ریال')
  await unitPrice.fill('999999999999')
  await expect(unitPrice).toHaveValue('999,999,999,999')
})

test('انتخابگر تاریخ شناور است و اسکرول صفحه را تغییر نمی‌دهد؛ تپ روی ورودی خالی تاریخ امروز را پر می‌کند', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'کالاها و انبار')
  await openProductsTab(page, 'ایمپورت و کالای جدید')
  const form = page.locator('section.product-create')
  const dateInput = form.locator('.date-field input.date-text')
  await expect(dateInput).toHaveValue('')
  // کلیک روی ورودی خالی، تاریخ امروز را پیش‌فرض پر می‌کند
  await dateInput.click()
  await expect(dateInput).toHaveValue(/^[۰-۹]{4}\/[۰-۹]{2}\/[۰-۹]{2}$/)

  const before = await page.evaluate(() => document.documentElement.scrollHeight)
  await form.locator('.date-field .date-picker').click()
  const popover = form.locator('.date-popover')
  await expect(popover).toBeVisible()
  const geom = await popover.evaluate((el) => {
    const style = getComputedStyle(el)
    const rect = el.getBoundingClientRect()
    return { position: style.position, top: rect.top, bottom: rect.bottom, left: rect.left, right: rect.right, vw: window.innerWidth, vh: window.innerHeight }
  })
  expect(geom.position).toBe('fixed')
  expect(geom.top).toBeGreaterThanOrEqual(0)
  expect(geom.left).toBeGreaterThanOrEqual(0)
  expect(geom.right).toBeLessThanOrEqual(geom.vw)
  expect(geom.bottom).toBeLessThanOrEqual(geom.vh)
  const after = await page.evaluate(() => document.documentElement.scrollHeight)
  expect(Math.abs(after - before)).toBeLessThanOrEqual(1)
  await page.keyboard.press('Escape')
  await expect(popover).toHaveCount(0)
})

test('تم تیره: دکمهٔ جست‌وجوی فاکتورها و دکمهٔ حذف در پاپ‌آپ کنتراست کافی دارند', async ({ page }) => {
  await page.goto('/')
  await page.addStyleTag({ content: '* { transition: none !important; }' })
  await page.evaluate(() => { document.documentElement.dataset.theme = 'dark' })
  const contrast = async (selector: string) => page.evaluate((sel) => {
    const el = document.querySelector(sel) as HTMLElement | null
    if (!el) return null
    const style = getComputedStyle(el)
    const luminance = (color: string) => {
      const channels = color.match(/[\d.]+/g)?.slice(0, 3).map(Number) ?? []
      const linear = channels.map((value) => {
        const channel = value / 255
        return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4
      })
      return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
    }
    const values = [luminance(style.color), luminance(style.backgroundColor)].sort((a, b) => b - a)
    return { ratio: (values[0] + 0.05) / (values[1] + 0.05), color: style.color, bg: style.backgroundColor }
  }, selector)

  await navigateTo(page, 'فاکتورها')
  const search = await contrast('form button[type="submit"]')
  expect(search, 'invoices search button').not.toBeNull()
  expect(search!.ratio, JSON.stringify(search)).toBeGreaterThanOrEqual(4.5)

  await navigateTo(page, 'کالاها و انبار')
  const name = `دسته تم تیره ${Date.now()}`
  await page.getByPlaceholder('نام دسته‌بندی').fill(name)
  await page.getByRole('button', { name: 'افزودن دسته' }).click()
  await expect(page.getByText(`دسته‌بندی «${name}» ثبت شد`)).toBeVisible()
  await page.locator('.chip', { hasText: name }).locator('.chip-del').click()
  const dialog = page.locator('.confirm-dialog')
  await expect(dialog).toBeVisible()
  const danger = await contrast('.confirm-dialog button.danger')
  expect(danger, 'delete category danger button').not.toBeNull()
  expect(danger!.ratio, JSON.stringify(danger)).toBeGreaterThanOrEqual(4.5)
  await dialog.getByRole('button', { name: 'انصراف' }).click()
})

test('بخش تسویهٔ فروش و خرید کارت‌بندی مرتب دارد: خلاصهٔ مبالغ، پرداخت، مشتری و ثبت', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  const pos = page.locator('.totals.pos-settlement')
  await expect(pos.locator('.settlement-summary .settlement-row.pos-grand-total')).toContainText('مبلغ کل')
  await expect(pos.locator('.settlement-summary')).toContainText('مبلغ کالا پس از تخفیف سطری')
  await expect(pos.locator('.settlement-payment .numpad-field', { hasText: 'دریافتی' })).toBeVisible()
  await expect(pos.locator('.settlement-customer label', { hasText: 'مشتری:' })).toBeVisible()
  await expect(pos.locator('.settlement-actions button.primary')).toContainText('ثبت فاکتور')
  const posSummary = await pos.locator('.settlement-summary').boundingBox()
  const posPayment = await pos.locator('.settlement-payment').boundingBox()
  expect(posSummary).not.toBeNull()
  expect(posPayment).not.toBeNull()
  // در چیدمان راست‌به‌چپ، خلاصهٔ مبالغ ستون راست و پرداخت ستون چپ است
  expect(posSummary!.x).toBeGreaterThan(posPayment!.x + 40)
  // کارت ثبت فشرده است: تاریخ و دکمه در یک ردیف و ارتفاع کل کم
  const posActions = await pos.locator('.settlement-actions').boundingBox()
  expect(posActions).not.toBeNull()
  expect(posActions!.height).toBeLessThanOrEqual(64)
  expect(Math.round(posActions!.height)).toBeLessThan(posSummary!.height)

  await navigateTo(page, 'خرید')
  await page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید').fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()
  const pur = page.locator('.totals.purchase-settlement')
  await expect(pur.locator('.settlement-summary .settlement-row.purchase-grand-total')).toContainText('مبلغ کل')
  await expect(pur.locator('.settlement-summary')).toContainText('جمع خالص اقلام')
  await expect(pur.locator('.settlement-payment .numpad-field', { hasText: 'پرداختی نقدی' })).toBeVisible()
  await expect(pur.locator('.settlement-actions button.primary')).toContainText('ثبت خرید')
  const purSummary = await pur.locator('.settlement-summary').boundingBox()
  const purPayment = await pur.locator('.settlement-payment').boundingBox()
  expect(purSummary).not.toBeNull()
  expect(purPayment).not.toBeNull()
  expect(purSummary!.x).toBeGreaterThan(purPayment!.x + 40)
  const purActions = await pur.locator('.settlement-actions').boundingBox()
  expect(purActions).not.toBeNull()
  expect(purActions!.height).toBeLessThanOrEqual(64)
})

test('اقلام فاکتور فروش: کلید نیم‌پد حذف شده و چیدمان فشرده است', async ({ page }) => {
  await page.goto('/')
  await navigateTo(page, 'فروش')
  const barcode = page.getByPlaceholder('بارکد را اسکن کنید یا نام/کد کالا را بنویسید')
  await barcode.fill('6260102345674')
  await page.getByRole('button', { name: 'افزودن' }).click()

  const basket = page.locator('.pos-basket-panel')
  const itemsTable = basket.locator('table')
  await expect(itemsTable.locator('tbody tr')).toHaveCount(1)
  await expect(itemsTable.locator('.numpad-toggle')).toHaveCount(0)
  await expect(itemsTable.locator('.numpad-input')).toHaveCount(1)
  await expect(itemsTable.locator('.price-save-btn')).toHaveText('ثبت قیمت')

  const rowBox = await itemsTable.locator('tbody tr').first().boundingBox()
  expect(rowBox).not.toBeNull()
  expect(rowBox!.height).toBeLessThanOrEqual(52)
  const inputBox = await itemsTable.locator('.numpad-input').first().boundingBox()
  expect(inputBox).not.toBeNull()
  expect(Math.round(inputBox!.height)).toBeLessThanOrEqual(36)
})
