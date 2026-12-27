import { useEffect, useState } from 'react'

/** سقف پیش‌فرض مبلغ: ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال */
export const AMOUNT_MAX = 999999999999
/** متن راهنمای پیش‌فرض ورودی مبلغ */
export const AMOUNT_PLACEHOLDER = '100,000,000 ریال'

interface Props {
  value: number
  onChange: (v: number) => void
  max?: number
  placeholder?: string
  className?: string
  /** جداکنندهٔ هزارگان در نمایش */
  grouped?: boolean
  ariaLabel?: string
}

/**
 * ورودی مبلغ ساده و خوانا: فقط رقم می‌پذیرد و با جداکنندهٔ هزارگان نمایش
 * می‌دهد (بدون صفحه‌کلید داخلی و بدون چرخ‌های +/-). ظرفیت پیش‌فرض مبلغ
 * ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹ ریال است.
 */
export default function AmountInput({
  value,
  onChange,
  max = AMOUNT_MAX,
  placeholder = AMOUNT_PLACEHOLDER,
  className,
  grouped = true,
  ariaLabel,
}: Props) {
  const [text, setText] = useState(() => (value ? String(value) : ''))

  useEffect(() => {
    setText(value ? String(value) : '')
  }, [value])

  function commit(raw: string) {
    const digits = raw.replace(/[^\d]/g, '')
    let n = digits === '' ? 0 : Number(digits)
    if (n > max) n = max
    onChange(n)
    setText(n === 0 ? '' : String(n))
  }

  const display = grouped && value > 0 ? value.toLocaleString('en-US') : text

  return (
    <input
      className={`amount-input ${className ?? ''}`}
      type="text"
      inputMode="numeric"
      dir="ltr"
      aria-label={ariaLabel}
      placeholder={placeholder}
      value={display}
      onChange={(e) => commit(e.target.value)}
    />
  )
}
