import { useEffect, useState } from 'react'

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
 * می‌دهد (بدون صفحه‌کلید داخلی و بدون چرخ‌های +/-).
 */
export default function AmountInput({
  value,
  onChange,
  max,
  placeholder,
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
    if (max !== undefined && n > max) n = max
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
