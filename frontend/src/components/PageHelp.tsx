import { useState } from 'react'

interface Props {
  title: string
  steps: string[]
  /** نکتهٔ تکمیلی که در پایین راهنما نمایش داده می‌شود */
  note?: string
}

/**
 * راهنمای درون‌بخشی: کلید حبابی کوچک در بالای بخش، و متن راهنما زیر آن.
 * هر بخش راهنمای خودش را دارد و وضعیت باز/بسته محلی است.
 */
export default function PageHelp({ title, steps, note }: Props) {
  const [open, setOpen] = useState(false)

  return (
    <div className="help-wrap">
      <button
        type="button"
        className={open ? 'help-bubble active' : 'help-bubble'}
        onClick={() => setOpen((v) => !v)}
        title={open ? 'پنهان‌کردن راهنمای این بخش' : 'نمایش راهنمای این بخش'}
        aria-expanded={open}
      >
        راهنما
      </button>
      {open && (
        <section className="panel page-help" aria-label={`راهنمای ${title}`}>
          <h2 className="page-help-title">راهنمای {title}</h2>
          <ol className="page-help-steps">
            {steps.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ol>
          {note && <p className="muted page-help-note">{note}</p>}
        </section>
      )}
    </div>
  )
}
