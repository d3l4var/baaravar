// بررسی صحت تبدیل تاریخ میلادی ↔ جلالی با تاریخ‌های مرجع.
// اجرا: npm run check:jalali  (در پوشه frontend)
import { execFileSync } from 'node:child_process'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const dir = mkdtempSync(join(tmpdir(), 'jalali-'))
const out = join(dir, 'jalali.mjs')
execFileSync('./node_modules/.bin/esbuild', ['src/jalali.ts', '--format=esm', `--outfile=${out}`, '--log-level=error'], {
  stdio: 'inherit',
})

const mod = await import(out)

// میلادی → جلالی
const forward = [
  ['2026-12-03', '۱۴۰۵/۰۹/۱۲'],
  ['2026-03-21', '۱۴۰۵/۰۱/۰۱'],
  ['2025-03-21', '۱۴۰۴/۰۱/۰۱'],
  ['2024-03-20', '۱۴۰۳/۰۱/۰۱'],
  ['2000-01-01', '۱۳۷۸/۱۰/۱۱'],
  ['2026-03-20', '۱۴۰۴/۱۲/۲۹'],
]

// جلالی → میلادی (ارقام فارسی/لاتین و جداکننده‌های مختلف)
const backward = [
  ['۱۴۰۵/۰۹/۱۲', '2026-12-03'],
  ['1405/01/01', '2026-03-21'],
  ['۱۴۰۴-۰۱-۰۱', '2025-03-21'],
  ['۱۴۰۳.۰۱.۰۱', '2024-03-20'],
  ['1378/10/11', '2000-01-01'],
  ['۱۴۰۴/۱۲/۲۹', '2026-03-20'],
]

// ورودی‌های نامعتبر باید رشته خالی برگردانند
const invalid = ['۱۴۰۵/۱۲/۳۱', '۱۴۰۵/۱۳/۰۱', 'abc', '۱۴۰۵/۰۹', '']

let failed = 0
for (const [gregorian, expected] of forward) {
  const actual = mod.gregorianToJalali(gregorian)
  if (actual !== expected) {
    failed += 1
    console.error(`FAIL ${gregorian} -> ${actual} (expected ${expected})`)
  }
}

for (const [jalali, expected] of backward) {
  const actual = mod.jalaliToGregorian(jalali)
  if (actual !== expected) {
    failed += 1
    console.error(`FAIL ${jalali} -> ${actual} (expected ${expected})`)
  }
}

for (const bad of invalid) {
  if (mod.jalaliToGregorian(bad) !== '') {
    failed += 1
    console.error(`FAIL invalid input ${JSON.stringify(bad)} was accepted`)
  }
}

// رفت‌وبرگشت روی بازه پیوسته: هر روز میلادی باید دقیقاً به خودش برگردد
const start = Date.UTC(2024, 0, 1)
for (let i = 0; i < 1200; i += 1) {
  const d = new Date(start + i * 86400000)
  const iso = d.toISOString().slice(0, 10)
  const back = mod.jalaliToGregorian(mod.gregorianToJalali(iso))
  if (back !== iso) {
    failed += 1
    console.error(`FAIL round-trip ${iso} -> ${mod.gregorianToJalali(iso)} -> ${back}`)
    break
  }
}

if (failed > 0) {
  console.error(`${failed} case(s) failed`)
  process.exit(1)
}
console.log(
  `jalali conversion OK (${forward.length} forward, ${backward.length} backward, ${invalid.length} invalid, 1200 round-trip)`,
)
