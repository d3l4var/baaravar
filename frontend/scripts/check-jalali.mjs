// بررسی صحت تبدیل تاریخ میلادی → جلالی با تاریخ‌های مرجع.
// اجرا: npm run check:jalali  (در پوشه frontend)
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const dir = mkdtempSync(join(tmpdir(), 'jalali-'))
const out = join(dir, 'jalali.mjs')
execFileSync('./node_modules/.bin/esbuild', ['src/jalali.ts', '--format=esm', `--outfile=${out}`, '--log-level=error'], {
  stdio: 'inherit',
})

const mod = await import(out)
const cases = [
  ['2026-12-03', '۱۴۰۵/۰۹/۱۲'],
  ['2026-03-21', '۱۴۰۵/۰۱/۰۱'],
  ['2025-03-21', '۱۴۰۴/۰۱/۰۱'],
  ['2024-03-20', '۱۴۰۳/۰۱/۰۱'],
  ['2000-01-01', '۱۳۷۸/۱۰/۱۱'],
  ['2026-03-20', '۱۴۰۴/۱۲/۲۹'],
]

let failed = 0
for (const [gregorian, expected] of cases) {
  const actual = mod.gregorianToJalali(gregorian)
  if (actual !== expected) {
    failed += 1
    console.error(`FAIL ${gregorian} -> ${actual} (expected ${expected})`)
  }
}

if (failed > 0) {
  console.error(`${failed} case(s) failed`)
  process.exit(1)
}
console.log(`jalali conversion OK (${cases.length} cases)`)
void readFileSync
