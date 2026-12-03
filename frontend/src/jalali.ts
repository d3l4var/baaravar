// تبدیل تاریخ میلادی به جلالی (نمایشی) — ADR-005
// ذخیره‌سازی همیشه میلادی است؛ این ماژول فقط برای نمایش است.

const PERSIAN_DIGITS = ['۰', '۱', '۲', '۳', '۴', '۵', '۶', '۷', '۸', '۹']

export function toPersianDigits(value: string | number): string {
  return String(value).replace(/\d/g, (d) => PERSIAN_DIGITS[Number(d)])
}

function div(a: number, b: number): number {
  return Math.floor(a / b)
}

/** تاریخ میلادی (yyyy-mm-dd) را به «۱۴۰۵/۰۹/۱۲» تبدیل می‌کند. */
export function gregorianToJalali(iso: string): string {
  const parts = iso.slice(0, 10).split('-').map(Number)
  if (parts.length !== 3 || parts.some((n) => Number.isNaN(n))) return iso
  let [gy, gm, gd] = parts
  const gDaysInMonth = [31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31]
  if (gm < 1 || gm > 12 || gd < 1 || gd > 31) return iso

  let gy2 = gm > 2 ? gy + 1 : gy
  let days =
    355666 +
    365 * gy +
    div(gy2 + 3, 4) -
    div(gy2 + 99, 100) +
    div(gy2 + 399, 400) +
    gd +
    gDaysInMonth.slice(0, gm - 1).reduce((a, b) => a + b, 0)

  let jy = -1595 + 33 * div(days, 12053)
  days %= 12053
  jy += 4 * div(days, 1461)
  days %= 1461
  if (days > 365) {
    jy += div(days - 1, 365)
    days = (days - 1) % 365
  }

  const jMonthDays = [31, 31, 31, 31, 31, 31, 30, 30, 30, 30, 30, 29]
  let jm = 0
  while (jm < 12 && days >= jMonthDays[jm]) {
    days -= jMonthDays[jm]
    jm += 1
  }
  const jd = days + 1
  const pad = (n: number) => String(n).padStart(2, '0')
  return toPersianDigits(`${jy}/${pad(jm + 1)}/${pad(jd)}`)
}

/** امروز به تاریخ جلالی */
export function todayJalali(): string {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return gregorianToJalali(`${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`)
}
