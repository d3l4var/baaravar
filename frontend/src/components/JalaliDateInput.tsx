import { useEffect, useMemo, useRef, useState } from 'react'
import { gregorianToJalali, jalaliToGregorian, normalizeJalaliInput, toLatinDigits, toPersianDigits, todayJalali } from '../jalali'

interface Props {
  /** تاریخ میلادی YYYY-MM-DD */
  value: string
  /** مقدار جدید میلادی؛ برای ورودی نامعتبر فراخوانی نمی‌شود */
  onChange: (iso: string) => void
  label?: string
  className?: string
  /** متن راهنمای داخل ورودی (وقتی برچسب بیرونی حذف شده است) */
  placeholder?: string
}

const MONTHS = ['فروردین', 'اردیبهشت', 'خرداد', 'تیر', 'مرداد', 'شهریور', 'مهر', 'آبان', 'آذر', 'دی', 'بهمن', 'اسفند']
const WEEKDAYS = ['ش', 'ی', 'د', 'س', 'چ', 'پ', 'ج']
const pad2 = (n: number) => String(n).padStart(2, '0')
const POPOVER_WIDTH = 272
const POPOVER_HEIGHT = 348

function parseJalali(text: string): { jy: number; jm: number; jd: number } | null {
  const parts = toLatinDigits(text).split('/').map(Number)
  if (parts.length !== 3 || parts.some((n) => !Number.isFinite(n))) return null
  const [jy, jm, jd] = parts
  if (jm < 1 || jm > 12 || jd < 1 || jd > 31) return null
  return { jy, jm, jd }
}

function daysInMonth(jy: number, jm: number): number {
  if (jm <= 6) return 31
  if (jm <= 11) return 30
  return jalaliToGregorian(`${jy}/12/30`) ? 30 : 29
}

function firstWeekdayOffset(jy: number, jm: number): number {
  const iso = jalaliToGregorian(`${jy}/${pad2(jm)}/01`)
  if (!iso) return 0
  const day = new Date(`${iso}T00:00:00`).getDay() // 0=Sun..6=Sat
  return (day + 1) % 7 // Saturday first
}

/**
 * ورودی تاریخ شمسی با انتخابگر تقویم شمسی. کاربر «۱۴۰۵/۰۹/۱۳» می‌بیند و می‌نویسد؛
 * مقدار ذخیره‌شده همیشه میلادی است (ADR-005). ورودی نامعتبر با قاب قرمز و متن
 * راهنمای «تاریخ نامعتبر است» داخل خود ورودی مشخص می‌شود.
 *
 * - کلیک/تپ روی ورودی خالی، تاریخ امروز را به‌صورت پیش‌فرض در ورودی می‌گذارد.
 * - تقویم به‌صورت لایهٔ شناور (position: fixed) کنار دکمه باز می‌شود تا باز شدنش
 *   چیدمان یا ارتفاع صفحه را تغییر ندهد و باعث اسکرول بخش نشود.
 */
export default function JalaliDateInput({ value, onChange, label, className, placeholder }: Props) {
  const [text, setText] = useState(() => (value ? gregorianToJalali(value) : ''))
  const [invalid, setInvalid] = useState(false)
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null)
  const rootRef = useRef<HTMLSpanElement>(null)
  const pickerRef = useRef<HTMLButtonElement>(null)

  const today = useMemo(() => parseJalali(todayJalali()) ?? { jy: 1405, jm: 1, jd: 1 }, [])
  const selected = parseJalali(text) ?? parseJalali(value ? gregorianToJalali(value) : '')
  const [view, setView] = useState(() => {
    const base = selected ?? today
    return { jy: base.jy, jm: base.jm }
  })

  // اگر مقدار از بیرون تغییر کند (مثلاً بعد از ثبت و پاک‌سازی فرم)
  useEffect(() => {
    setText(value ? gregorianToJalali(value) : '')
    setInvalid(false)
  }, [value])

  useEffect(() => {
    if (!open) return
    const onOutside = (event: PointerEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    // با اسکرول یا تغییر اندازه، لایهٔ شناور بسته می‌شود تا جدا از دکمه نماند
    const onViewportChange = () => setOpen(false)
    document.addEventListener('pointerdown', onOutside)
    document.addEventListener('keydown', onKey)
    window.addEventListener('scroll', onViewportChange, true)
    window.addEventListener('resize', onViewportChange)
    return () => {
      document.removeEventListener('pointerdown', onOutside)
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('scroll', onViewportChange, true)
      window.removeEventListener('resize', onViewportChange)
    }
  }, [open])

  function commit(raw: string) {
    const iso = jalaliToGregorian(raw)
    if (!iso) {
      setInvalid(true)
      return
    }
    setInvalid(false)
    setText(gregorianToJalali(iso))
    onChange(iso)
  }

  /** کلیک/تپ روی ورودی خالی، تاریخ امروز را پیش‌فرض پر می‌کند */
  function fillTodayIfEmpty() {
    if (text.trim() !== '') return
    const iso = jalaliToGregorian(todayJalali())
    if (!iso) return
    setInvalid(false)
    setText(gregorianToJalali(iso))
    onChange(iso)
  }

  function openPicker() {
    const base = selected ?? today
    setView({ jy: base.jy, jm: base.jm })
    if (!open) {
      const button = pickerRef.current
      if (button) {
        const rect = button.getBoundingClientRect()
        const viewportW = window.innerWidth
        const viewportH = window.innerHeight
        const width = Math.min(POPOVER_WIDTH, viewportW - 16)
        let left = rect.left
        if (left + width > viewportW - 8) left = viewportW - width - 8
        if (left < 8) left = 8
        let top = rect.bottom + 6
        if (top + POPOVER_HEIGHT > viewportH - 8) {
          const above = rect.top - POPOVER_HEIGHT - 6
          top = above >= 8 ? above : Math.max(8, viewportH - POPOVER_HEIGHT - 8)
        }
        setPos({ top, left })
      }
    }
    setOpen((v) => !v)
  }

  function shiftMonth(delta: number) {
    setView((current) => {
      let jm = current.jm + delta
      let jy = current.jy
      if (jm < 1) {
        jm = 12
        jy -= 1
      } else if (jm > 12) {
        jm = 1
        jy += 1
      }
      return { jy, jm }
    })
  }

  function pickDay(day: number) {
    const iso = jalaliToGregorian(`${view.jy}/${pad2(view.jm)}/${pad2(day)}`)
    if (!iso) return
    setInvalid(false)
    setText(gregorianToJalali(iso))
    onChange(iso)
    setOpen(false)
  }

  const total = daysInMonth(view.jy, view.jm)
  const offset = firstWeekdayOffset(view.jy, view.jm)

  return (
    <span className={className ? `date-field ${className}` : 'date-field'} ref={rootRef}>
      {label !== '' && <span className="date-label">{label ?? 'تاریخ:'}</span>}
      <span className="date-control">
        <input
          dir="ltr"
          inputMode="numeric"
          className={invalid ? 'date-text invalid' : 'date-text'}
          placeholder={invalid ? 'تاریخ نامعتبر است' : (placeholder ?? '۱۴۰۵/۰۹/۱۳')}
          value={text}
          aria-invalid={invalid}
          onClick={fillTodayIfEmpty}
          onFocus={fillTodayIfEmpty}
          onChange={(e) => {
            setText(e.target.value)
            if (invalid) setInvalid(false)
          }}
          onBlur={(e) => commit(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              commit((e.target as HTMLInputElement).value)
            }
          }}
        />
        <button
          ref={pickerRef}
          type="button"
          className="date-picker"
          aria-label="انتخاب تاریخ"
          aria-expanded={open}
          onClick={openPicker}
        >
          🗓
        </button>
        {open && (
          <div
            className="date-popover"
            role="dialog"
            aria-label="تقویم شمسی"
            style={pos ? { top: pos.top, left: pos.left } : undefined}
          >
            <div className="date-popover-head">
              <button type="button" className="date-nav" aria-label="ماه قبل" onClick={() => shiftMonth(-1)}>‹</button>
              <strong className="date-popover-title">
                {MONTHS[view.jm - 1]} {toPersianDigits(view.jy)}
              </strong>
              <button type="button" className="date-nav" aria-label="ماه بعد" onClick={() => shiftMonth(1)}>›</button>
            </div>
            <div className="date-weekdays" aria-hidden="true">
              {WEEKDAYS.map((d) => <span key={d}>{d}</span>)}
            </div>
            <div className="date-grid">
              {Array.from({ length: offset }).map((_, i) => (
                <span key={`blank-${i}`} className="date-blank" />
              ))}
              {Array.from({ length: total }).map((_, i) => {
                const day = i + 1
                const isToday = today.jy === view.jy && today.jm === view.jm && today.jd === day
                const isSelected = selected?.jy === view.jy && selected?.jm === view.jm && selected?.jd === day
                return (
                  <button
                    key={day}
                    type="button"
                    className={isSelected ? 'date-day selected' : isToday ? 'date-day today' : 'date-day'}
                    aria-pressed={isSelected}
                    onClick={() => pickDay(day)}
                  >
                    {toPersianDigits(day)}
                  </button>
                )
              })}
            </div>
          </div>
        )}
      </span>
    </span>
  )
}

/** نمایش کوتاه تاریخ شمسی برای برچسب‌ها */
export function jalaliLabel(iso: string): string {
  return toPersianDigits(gregorianToJalali(iso))
}

/** نرمال‌سازی ورودی برای آزمون‌ها */
export { normalizeJalaliInput }
