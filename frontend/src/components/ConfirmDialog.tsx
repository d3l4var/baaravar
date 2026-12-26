import { useEffect, useState, type FormEvent } from 'react'

interface Props {
  title: string
  message: string
  confirmLabel?: string
  cancelLabel?: string
  danger?: boolean
  input?: { label: string; defaultValue?: string; required?: boolean; placeholder?: string }
  onConfirm: (value: string) => void
  onCancel: () => void
}

/** دیالوگ تأیید درون‌برنامه‌ای (جایگزین window.confirm/prompt) */
export default function ConfirmDialog({
  title,
  message,
  confirmLabel = 'تأیید',
  cancelLabel = 'انصراف',
  danger,
  input,
  onConfirm,
  onCancel,
}: Props) {
  const [value, setValue] = useState(input?.defaultValue ?? '')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onCancel()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onCancel])

  function submit(e: FormEvent) {
    e.preventDefault()
    if (input?.required && !value.trim()) {
      setError('این فیلد الزامی است')
      return
    }
    onConfirm(value)
  }

  return (
    <div className="modal-backdrop" role="presentation" onClick={onCancel}>
      <form
        className="modal confirm-dialog"
        role="alertdialog"
        aria-modal="true"
        aria-label={title}
        onClick={(e) => e.stopPropagation()}
        onSubmit={submit}
      >
        <h2>{title}</h2>
        <p className="muted">{message}</p>
        {input && (
          <label className="stack">
            <span>{input.label}</span>
            <input
              autoFocus
              value={value}
              placeholder={input.placeholder}
              onChange={(e) => {
                setValue(e.target.value)
                setError(null)
              }}
            />
          </label>
        )}
        {error && <div className="alert error">{error}</div>}
        <div className="row" style={{ justifyContent: 'flex-end' }}>
          <button type="button" className="ghost" onClick={onCancel}>
            {cancelLabel}
          </button>
          <button type="submit" className={danger ? 'danger' : 'primary'}>
            {confirmLabel}
          </button>
        </div>
      </form>
    </div>
  )
}
