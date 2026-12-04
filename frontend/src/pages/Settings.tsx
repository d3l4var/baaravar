import { useEffect, useState } from 'react'
import { api, type Setting } from '../api'

const CATEGORY_LABEL: Record<string, string> = {
  general: 'عمومی',
  financial: 'مالی',
  tax: 'مالیات',
  ui: 'رابط کاربری',
  backup: 'پشتیبان‌گیری',
  barcode: 'بارکد',
}

const KEY_LABEL: Record<string, string> = {
  currency: 'واحد پول پایه',
  calendar: 'تقویم نمایش',
  language: 'زبان رابط کاربری',
  auto_enabled: 'پشتیبان‌گیری خودکار',
  interval_hours: 'فاصله پشتیبان‌گیری (ساعت)',
  max_versions: 'حداکثر نسخه‌های پشتیبان',
}

export default function Settings() {
  const [rows, setRows] = useState<Setting[]>([])
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [busyKey, setBusyKey] = useState<string | null>(null)

  function reload() {
    api
      .settings()
      .then((list) => {
        setRows(Array.isArray(list) ? list : [])
        const next: Record<string, string> = {}
        for (const s of list) next[`${s.category}/${s.key}`] = s.value
        setDraft(next)
      })
      .catch((e: Error) => setError(e.message))
  }

  useEffect(reload, [])

  async function save(s: Setting) {
    const id = `${s.category}/${s.key}`
    setBusyKey(id)
    setError(null)
    setMessage(null)
    try {
      await api.updateSetting({ category: s.category, key: s.key, value: draft[id] ?? s.value })
      setMessage(`تنظیم «${KEY_LABEL[s.key] ?? s.key}» ذخیره شد`)
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusyKey(null)
    }
  }

  const grouped = rows.reduce<Record<string, Setting[]>>((acc, s) => {
    ;(acc[s.category] ??= []).push(s)
    return acc
  }, {})

  return (
    <div className="stack">
      {error && <div className="alert error">{error}</div>}
      {message && <div className="alert ok">{message}</div>}
      {Object.entries(grouped).map(([category, items]) => (
        <section className="panel" key={category}>
          <h2>{CATEGORY_LABEL[category] ?? category}</h2>
          <table>
            <thead>
              <tr>
                <th>تنظیم</th>
                <th>مقدار</th>
                <th>نوع</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {items.map((s) => {
                const id = `${s.category}/${s.key}`
                const value = draft[id] ?? s.value
                const changed = value !== s.value
                return (
                  <tr key={id}>
                    <td>
                      {KEY_LABEL[s.key] ?? s.key}
                      {s.description && <div className="muted">{s.description}</div>}
                    </td>
                    <td>
                      {s.valueType === 'bool' ? (
                        <select
                          value={value}
                          onChange={(e) => setDraft({ ...draft, [id]: e.target.value })}
                        >
                          <option value="1">فعال</option>
                          <option value="0">غیرفعال</option>
                        </select>
                      ) : (
                        <input
                          value={value}
                          onChange={(e) => setDraft({ ...draft, [id]: e.target.value })}
                        />
                      )}
                    </td>
                    <td className="muted">{s.valueType}</td>
                    <td>
                      <button
                        className={changed ? 'primary' : 'ghost'}
                        disabled={!changed || busyKey === id}
                        onClick={() => save(s)}
                      >
                        {busyKey === id ? 'در حال ذخیره…' : 'ذخیره'}
                      </button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </section>
      ))}
      {rows.length === 0 && !error && <p className="muted">تنظیمی یافت نشد.</p>}
    </div>
  )
}
