import { chromium } from '@playwright/test'
import { mkdirSync } from 'node:fs'

const BASE = process.env.BASE_URL ?? 'http://127.0.0.1:8093'
const OUT = 'docs/screenshots'

const pages = [
  { file: 'dashboard.png', nav: 'داشبورد' },
  { file: 'sales.png', nav: 'فروش' },
  { file: 'products.png', nav: 'کالاها و انبار' },
  { file: 'reports.png', nav: 'گزارش‌ها' },
  { file: 'cash.png', nav: 'صندوق و بانک' },
  { file: 'contacts.png', nav: 'طرف حساب‌ها' },
]

async function main() {
  mkdirSync(OUT, { recursive: true })
  const browser = await chromium.launch()
  const page = await browser.newPage({
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 2,
    locale: 'fa-IR',
  })
  await page.goto(BASE, { waitUntil: 'networkidle' })
  for (const p of pages) {
    await page.getByRole('button', { name: p.nav, exact: true }).click()
    await page.waitForTimeout(900)
    await page.screenshot({ path: `${OUT}/${p.file}`, fullPage: false })
    console.log('saved', p.file)
  }
  await browser.close()
}

main().catch((e) => {
  console.error(e)
  process.exit(1)
})
