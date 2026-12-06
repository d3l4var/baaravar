import { useEffect, useState } from 'react'
import { gregorianToJalali, jalaliToGregorian, normalizeJalaliInput, toPersianDigits } from '../jalali'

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

/**
 * ورودی تاریخ شمسی. کاربر «۱۴۰۵/۰۹/۱۳» می‌بیند و می‌نویسد؛ مقدار ذخیره‌شده
 * همیشه میلادی است (ADR-005). ورودی نامعتبر با قاب قرمز مشخص می‌شود.
 */
export default function JalaliDateInput({ value, onChange, label, className, placeholder }: Props) {
  const [text, setText] = useState(() => (value ? gregorianToJalali(value) : ''))
  const [invalid, setInvalid] = useState(false)

  // اگر مقدار از بیرون تغییر کند (مثلاً بعد از ثبت و پاک‌سازی فرم)
  useEffect(() => {
    setText(value ? gregorianToJalali(value) : '')
    setInvalid(false)
  }, [value])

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

  return (
    <label className={className}>
      {label ?? 'تاریخ:'}{' '}
      <input
        dir="ltr"
        inputMode="numeric"
        placeholder={placeholder ?? '۱۴۰۵/۰۹/۱۳'}
        value={text}
        aria-invalid={invalid}
        style={invalid ? { borderColor: '#dc2626' } : undefined}
        onChange={(e) => setText(e.target.value)}
        onBlur={(e) => commit(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            commit((e.target as HTMLInputElement).value)
          }
        }}
      />
      {invalid && <span className="muted"> تاریخ نامعتبر است </span>}
    </label>
  )
}

/** نمایش کوتاه تاریخ شمسی برای برچسب‌ها */
export function jalaliLabel(iso: string): string {
  return toPersianDigits(gregorianToJalali(iso))
}

/** نرمال‌سازی ورودی برای آزمون‌ها */
export { normalizeJalaliInput }
