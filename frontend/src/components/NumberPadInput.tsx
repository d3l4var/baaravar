import { useEffect, useRef, useState } from 'react'

/** سقف پیش‌فرض مبلغ: ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال */
export const AMOUNT_MAX = 999999999999
/** متن راهنمای پیش‌فرض ورودی مبلغ */
export const AMOUNT_PLACEHOLDER = '100,000,000 ریال'
const MAX_DIGITS = 12

interface Props {
  value: number
  onChange: (v: number) => void
  /** حداکثر مقدار مجاز (پیش‌فرض: ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال) */
  max?: number
  placeholder?: string
  label?: string
  className?: string
  /** نمایش جداکنندهٔ هزارگان در ورودی */
  grouped?: boolean
  /** پنهان‌کردن کلید صفحه‌کلید عددی (صفحه‌کلید با فوکوس باز می‌شود) */
  hideToggle?: boolean
}

const GROUP = (n: number) => n.toLocaleString('en-US')

/**
 * ورودی عددی با صفحه‌کلید داخلی. چرخ‌های +/- مرورگر حذف شده‌اند و کاربر با
 * صفحه‌کلید لمسی عدد را وارد می‌کند؛ مقدار نمایشی با جداکنندهٔ هزارگان است.
 * ظرفیت پیش‌فرض ۱۲ رقم (۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال) است.
 */
export default function NumberPadInput({
  value,
  onChange,
  max = AMOUNT_MAX,
  placeholder = AMOUNT_PLACEHOLDER,
  label,
  className,
  grouped = true,
  hideToggle = false,
}: Props) {
  const [open, setOpen] = useState(false)
  const [text, setText] = useState(() => (value ? String(value) : ''))
  const boxRef = useRef<HTMLDivElement>(null)
  const closeTimer = useRef<number | null>(null)

  function cancelClose() {
    if (closeTimer.current !== null) {
      window.clearTimeout(closeTimer.current)
      closeTimer.current = null
    }
  }

  // با ترک فیلد، صفحه‌کلید کمی بعد بسته می‌شود تا کلیک روی دکمه‌هایش از دست نرود
  function scheduleClose() {
    cancelClose()
    closeTimer.current = window.setTimeout(() => setOpen(false), 180)
  }

  // مقدار بیرونی (مثلاً پاک‌سازی فرم) را آینه می‌کند
  useEffect(() => {
    setText(value ? String(value) : '')
  }, [value])

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (boxRef.current && !boxRef.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  function commit(raw: string) {
    const digits = raw.replace(/[^\d]/g, '').slice(0, MAX_DIGITS)
    let n = digits === '' ? 0 : Number(digits)
    if (n > max) n = max
    onChange(n)
    setText(n === 0 ? '' : String(n))
  }

  function press(key: string) {
    if (key === 'back') {
      commit(text.slice(0, -1))
      return
    }
    if (key === 'clear') {
      commit('')
      return
    }
    if (text.length >= MAX_DIGITS) return
    commit(text + key)
  }

  const display = grouped && value > 0 ? GROUP(value) : text

  return (
    <div className={`numpad-field ${className ?? ''}`} ref={boxRef}>
      {label && <span className="numpad-label">{label}</span>}
      <div className="numpad-row">
        <input
          className="numpad-input"
          type="text"
          inputMode="numeric"
          dir="ltr"
          placeholder={placeholder}
          value={display}
          onChange={(e) => commit(e.target.value)}
          onFocus={() => {
            cancelClose()
            setOpen(true)
          }}
          onBlur={scheduleClose}
        />
        {!hideToggle && (
          <button
            type="button"
            className="numpad-toggle"
            title="صفحه‌کلید عددی"
            aria-label="صفحه‌کلید عددی"
            onMouseDown={(e) => {
              e.preventDefault()
              cancelClose()
            }}
            onClick={() => setOpen((v) => !v)}
          >
            ⌨
          </button>
        )}
      </div>
      {open && (
        <div
          className="numpad"
          role="group"
          aria-label="صفحه‌کلید عددی"
          onMouseDown={(e) => {
            // جلوگیری از از دست رفتن فوکوس هنگام کلیک روی کلیدها
            e.preventDefault()
            cancelClose()
          }}
        >
          {['7', '8', '9', '4', '5', '6', '1', '2', '3', '0'].map((k) => (
            <button type="button" key={k} onClick={() => press(k)}>
              {k}
            </button>
          ))}
          <button type="button" onClick={() => press('back')} title="حذف آخرین رقم">
            ⌫
          </button>
          <button type="button" onClick={() => press('clear')} title="پاک‌کردن">
            C
          </button>
        </div>
      )}
    </div>
  )
}
