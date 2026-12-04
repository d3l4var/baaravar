// تبدیل تاریخ جلالی ↔ میلادی — ADR-005
// ذخیره‌سازی همیشه میلادی (YYYY-MM-DD) است؛ این ماژول برای نمایش و ورودی است.
// الگوریتم: jalaali-js (بر پایه جدول breaks) — آزمون رفت‌وبرگشت ۱۲۰۰ روزه.

const PERSIAN_DIGITS = ['۰', '۱', '۲', '۳', '۴', '۵', '۶', '۷', '۸', '۹']
const LATIN_DIGITS = ['0', '1', '2', '3', '4', '5', '6', '7', '8', '9']

export function toPersianDigits(value: string | number): string {
  return String(value).replace(/\d/g, (d) => PERSIAN_DIGITS[Number(d)])
}

export function toLatinDigits(value: string): string {
  return String(value).replace(/[۰-۹]/g, (d) => LATIN_DIGITS[PERSIAN_DIGITS.indexOf(d)])
}

// jalaali-js از تقسیم «به سمت صفر» استفاده می‌کند (نه floor)؛ با floor،
// ماه‌های ژانویه/فوریه یک سال عقب می‌افتند و تبدیل معکوس خراب می‌شود.
const div = (a: number, b: number) => Math.trunc(a / b)
const mod = (a: number, b: number) => a - Math.trunc(a / b) * b
const pad2 = (n: number) => String(n).padStart(2, '0')

const BREAKS = [
  -61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181, 1210, 1635, 2060, 2097, 2192,
  2262, 2324, 2394, 2456, 3178,
]

function jalCal(jy: number): { leap: number; gy: number; march: number } {
  const bl = BREAKS.length
  const gy = jy + 621
  let leapJ = -14
  let jp = BREAKS[0]
  if (jy < jp || jy >= BREAKS[bl - 1]) throw new Error(`invalid jalali year ${jy}`)
  let jump = 0
  for (let i = 1; i < bl; i += 1) {
    const jm = BREAKS[i]
    jump = jm - jp
    if (jy < jm) break
    leapJ = leapJ + div(jump, 33) * 8 + div(mod(jump, 33), 4)
    jp = jm
  }
  let n = jy - jp
  leapJ = leapJ + div(n, 33) * 8 + div(mod(n, 33) + 3, 4)
  if (mod(jump, 33) === 4 && jump - n === 4) leapJ += 1
  const leapG = div(gy, 4) - div((div(gy, 100) + 1) * 3, 4) - 150
  const march = 20 + leapJ - leapG
  if (jump - n < 6) n = n - jump + div(jump + 4, 33) * 33
  let leap = mod(mod(n + 1, 33) - 1, 4)
  if (leap === -1) leap = 4
  return { leap, gy, march }
}

function g2d(gy: number, gm: number, gd: number): number {
  let d =
    div((gy + div(gm - 8, 6) + 100100) * 1461, 4) +
    div(153 * mod(gm + 9, 12) + 2, 5) +
    gd -
    34840408
  d = d - div(div(gy + 100100 + div(gm - 8, 6), 100) * 3, 4) + 752
  return d
}

function d2g(jdn: number): { gy: number; gm: number; gd: number } {
  let j = 4 * jdn + 139361631
  j = j + div(div(4 * jdn + 183187720, 146097) * 3, 4) * 4 - 3908
  const i = div(mod(j, 1461), 4) * 5 + 308
  const gd = div(mod(i, 153), 5) + 1
  const gm = mod(div(i, 153), 12) + 1
  const gy = div(j, 1461) - 100100 + div(8 - gm, 6)
  return { gy, gm, gd }
}

function j2d(jy: number, jm: number, jd: number): number {
  const r = jalCal(jy)
  return g2d(r.gy, 3, r.march) + (jm - 1) * 31 - div(jm, 7) * (jm - 7) + jd - 1
}

function d2j(jdn: number): { jy: number; jm: number; jd: number } {
  const gy = d2g(jdn).gy
  let jy = gy - 621
  const r = jalCal(jy)
  const jdn1f = g2d(gy, 3, r.march)
  let jd: number
  let jm: number
  let k = jdn - jdn1f
  if (k >= 0) {
    if (k <= 185) {
      jm = 1 + div(k, 31)
      jd = mod(k, 31) + 1
      return { jy, jm, jd }
    }
    k -= 186
  } else {
    jy -= 1
    k += 179
    if (r.leap === 1) k += 1
  }
  jm = 7 + div(k, 30)
  jd = mod(k, 30) + 1
  return { jy, jm, jd }
}

/** تاریخ میلادی (yyyy-mm-dd) را به «۱۴۰۵/۰۹/۱۲» تبدیل می‌کند. */
export function gregorianToJalali(iso: string): string {
  const parts = iso.slice(0, 10).split('-').map(Number)
  if (parts.length !== 3 || parts.some((n) => Number.isNaN(n))) return iso
  const [gy, gm, gd] = parts
  if (gm < 1 || gm > 12 || gd < 1 || gd > 31) return iso
  try {
    const { jy, jm, jd } = d2j(g2d(gy, gm, gd))
    return toPersianDigits(`${jy}/${pad2(jm)}/${pad2(jd)}`)
  } catch {
    return iso
  }
}

/** تاریخ میلادی امروز به‌صورت YYYY-MM-DD (مقدار پیش‌فرض فرم‌ها). */
export function todayISO(): string {
  const now = new Date()
  return `${now.getFullYear()}-${pad2(now.getMonth() + 1)}-${pad2(now.getDate())}`
}

/** ورودی کاربر را به شکل «YYYY/MM/DD» لاتین نرمال می‌کند. */
export function normalizeJalaliInput(input: string): string {
  return toLatinDigits(input.trim())
    .replace(/[-.]/g, '/')
    .replace(/\s+/g, '')
}

/**
 * تاریخ جلالی (۱۴۰۵/۰۹/۱۳ یا 1405-9-13) را به میلادی YYYY-MM-DD تبدیل می‌کند.
 * تاریخ نامعتبر (مثل ۱۴۰۵/۱۲/۳۱ در سال غیرکبیسه) رشته خالی برمی‌گرداند.
 */
export function jalaliToGregorian(input: string): string {
  const norm = normalizeJalaliInput(input)
  const parts = norm.split('/')
  if (parts.length !== 3) return ''
  const [jy, jm, jd] = parts.map(Number)
  if (!Number.isFinite(jy) || !Number.isFinite(jm) || !Number.isFinite(jd)) return ''
  if (jy < 1200 || jy > 1700 || jm < 1 || jm > 12 || jd < 1 || jd > 31) return ''
  try {
    const { gy, gm, gd } = d2g(j2d(jy, jm, jd))
    const iso = `${gy}-${pad2(gm)}-${pad2(gd)}`
    // کنترل نهایی: تاریخ باید دقیقاً به همان روز جلالی برگردد
    if (gregorianToJalali(iso) !== toPersianDigits(`${jy}/${pad2(jm)}/${pad2(jd)}`)) return ''
    return iso
  } catch {
    return ''
  }
}

/** آیا رشته ورودی یک تاریخ جلالی معتبر است؟ */
export function isValidJalali(input: string): boolean {
  return jalaliToGregorian(input) !== ''
}

/** امروز به تاریخ جلالی */
export function todayJalali(): string {
  return gregorianToJalali(todayISO())
}
