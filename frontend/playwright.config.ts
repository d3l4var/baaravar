import { defineConfig, devices } from '@playwright/test'

// آزمون مرورگری روی سرور محلی بارآور.
// آدرس سرور با متغیر محیطی BASE_URL قابل تغییر است (پیش‌فرض: کانتینر آزمایشی).
export default defineConfig({
  testDir: './tests',
  timeout: 30_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  reporter: [['list']],
  use: {
    baseURL: process.env.BASE_URL ?? 'http://10.39.99.175:8090',
    locale: 'fa-IR',
    timezoneId: 'Asia/Tehran',
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
