import { useEffect, useRef } from 'react'

/**
 * یکسان‌سازی بارکد ورودی: ارقام فارسی/عربی به ASCII و حذف نویسه‌های نامرئی.
 * بارکدخوان USB با کیبورد فارسی ارقام را فارسی می‌فرستد.
 */
export function normalizeBarcode(input: string): string {
  let out = ''
  for (const ch of input.trim()) {
    const code = ch.codePointAt(0) ?? 0
    if (code >= 0x06f0 && code <= 0x06f9) out += String(code - 0x06f0)
    else if (code >= 0x0660 && code <= 0x0669) out += String(code - 0x0660)
    else if (code === 0x200c || code === 0x200e || code === 0x200f || code === 0xfeff || code === 0x00a0) continue
    else out += ch
  }
  return out.trim()
}

/**
 * ضبط بارکد بدون نیاز به فوکوس روی فیلد.
 *
 * بارکدخوان‌ها کاراکترها را با فاصله چند میلی‌ثانیه و در انتها Enter می‌فرستند؛
 * انسان معمولاً کندتر تایپ می‌کند. بنابراین بافر با شرط «حداقل ۶ کاراکتر و
 * میانگین فاصله کمتر از ۴۰ میلی‌ثانیه» به‌عنوان اسکن شناسایی می‌شود.
 */
export function useBarcodeScanner(onScan: (code: string) => void, enabled = true) {
  const handlerRef = useRef(onScan)
  handlerRef.current = onScan

  useEffect(() => {
    if (!enabled) return
    let buffer = ''
    let lastAt = 0
    let startedAt = 0

    function onKeyDown(e: KeyboardEvent) {
      const now = Date.now()
      if (e.ctrlKey || e.altKey || e.metaKey) return

      if (e.key === 'Enter' || e.key === 'Tab') {
        const elapsed = now - startedAt
        const avg = buffer.length > 0 ? elapsed / buffer.length : Number.POSITIVE_INFINITY
        // اگر همان بارکد داخل یک فیلد گرفته شده باشد، همان فیلد (فرم) آن را
        // پردازش می‌کند؛ پردازش دوباره اینجا باعث افزودن تکراری می‌شد.
        const target = e.target as HTMLInputElement | null
        const capturedByField =
          !!target &&
          (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA') &&
          target.value.trim() === buffer
        if (buffer.length >= 6 && avg < 40 && !capturedByField) {
          e.preventDefault()
          handlerRef.current(normalizeBarcode(buffer))
        }
        buffer = ''
        lastAt = 0
        startedAt = 0
        return
      }

      if (e.key.length !== 1) return
      if (buffer === '' || now - lastAt > 120) {
        buffer = e.key
        startedAt = now
      } else {
        buffer += e.key
      }
      lastAt = now
    }

    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [enabled])
}
