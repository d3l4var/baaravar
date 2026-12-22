import PageHelp from '../components/PageHelp'
import JalaliDateInput from '../components/JalaliDateInput'
import { useEffect, useState } from 'react'
import { api, rial, setCurrencyDisplay, type BackupInfo, type FiscalPeriod, type Setting } from '../api'
import { gregorianToJalali } from '../jalali'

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
  currency_display: 'واحد نمایش مبالغ',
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

  // پشتیبان‌ها
  const [backups, setBackups] = useState<BackupInfo[]>([])
  const [backupBusy, setBackupBusy] = useState(false)
  const [backupError, setBackupError] = useState<string | null>(null)
  const [backupMessage, setBackupMessage] = useState<string | null>(null)

  function loadBackups() {
    api
      .backups()
      .then((list) => setBackups(Array.isArray(list) ? list : []))
      .catch((e: Error) => setBackupError(e.message))
  }

  async function createBackup() {
    setBackupBusy(true)
    setBackupError(null)
    setBackupMessage(null)
    try {
      const info = await api.createBackup()
      setBackupMessage(`پشتیبان ساخته شد: ${info.path} (${humanSize(info.sizeBytes)})`)
      loadBackups()
    } catch (err) {
      setBackupError((err as Error).message)
    } finally {
      setBackupBusy(false)
    }
  }

  function humanSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} بایت`
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} کیلوبایت`
    return `${(bytes / (1024 * 1024)).toFixed(1)} مگابایت`
  }

  // دوره‌های مالی
  const [periods, setPeriods] = useState<FiscalPeriod[]>([])
  const [periodBusy, setPeriodBusy] = useState<string | null>(null)
  const [periodError, setPeriodError] = useState<string | null>(null)
  const [periodMessage, setPeriodMessage] = useState<string | null>(null)
  const [periodFormOpen, setPeriodFormOpen] = useState(false)
  const [periodEditingId, setPeriodEditingId] = useState<string | null>(null)
  const [periodName, setPeriodName] = useState('')
  const [periodStart, setPeriodStart] = useState('')
  const [periodEnd, setPeriodEnd] = useState('')
  const [periodFormBusy, setPeriodFormBusy] = useState(false)

  function openNewPeriod() {
    setPeriodEditingId(null)
    setPeriodName('')
    setPeriodStart('')
    setPeriodEnd('')
    setPeriodError(null)
    setPeriodMessage(null)
    setPeriodFormOpen(true)
  }

  function openEditPeriod(p: FiscalPeriod) {
    setPeriodEditingId(p.id)
    setPeriodName(p.name)
    setPeriodStart(p.startDate)
    setPeriodEnd(p.endDate)
    setPeriodError(null)
    setPeriodMessage(null)
    setPeriodFormOpen(true)
  }

  async function savePeriod(e: React.FormEvent) {
    e.preventDefault()
    if (!periodName.trim() || !periodStart || !periodEnd) {
      setPeriodError('نام و بازهٔ دوره الزامی است')
      return
    }
    setPeriodFormBusy(true)
    setPeriodError(null)
    setPeriodMessage(null)
    try {
      if (periodEditingId) {
        const p = await api.updatePeriod(periodEditingId, {
          name: periodName.trim(),
          startDate: periodStart,
          endDate: periodEnd,
        })
        setPeriodMessage(`دوره «${p.name}» ویرایش شد`)
      } else {
        const p = await api.createPeriod({
          name: periodName.trim(),
          startDate: periodStart,
          endDate: periodEnd,
        })
        setPeriodMessage(`دوره «${p.name}» ساخته شد`)
      }
      setPeriodFormOpen(false)
      loadPeriods()
    } catch (err) {
      setPeriodError((err as Error).message)
    } finally {
      setPeriodFormBusy(false)
    }
  }

  function loadPeriods() {
    api
      .periods()
      .then((list) => setPeriods(Array.isArray(list) ? list : []))
      .catch((e: Error) => setPeriodError(e.message))
  }

  async function closePeriod(p: FiscalPeriod) {
    const reason = window.prompt('دلیل بستن دوره:', 'پایان دوره مالی')
    if (reason === null) return
    setPeriodBusy(p.id)
    setPeriodError(null)
    setPeriodMessage(null)
    try {
      const res = await api.closePeriod(p.id, reason)
      setPeriodMessage(
        `دوره «${p.name}» بسته شد — سود خالص ${rial(res.netProfit)} در ${res.closedAccounts} حساب`,
      )
      loadPeriods()
    } catch (err) {
      setPeriodError((err as Error).message)
    } finally {
      setPeriodBusy(null)
    }
  }

  async function reopenPeriod(p: FiscalPeriod) {
    const reason = window.prompt('دلیل بازگشایی دوره (الزامی):', '')
    if (reason === null) return
    if (!reason.trim()) {
      setPeriodError('برای بازگشایی، دلیل الزامی است')
      return
    }
    setPeriodBusy(p.id)
    setPeriodError(null)
    setPeriodMessage(null)
    try {
      await api.reopenPeriod(p.id, reason)
      setPeriodMessage(`دوره «${p.name}» بازگشایی شد`)
      loadPeriods()
    } catch (err) {
      setPeriodError((err as Error).message)
    } finally {
      setPeriodBusy(null)
    }
  }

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
  useEffect(loadPeriods, [])
  useEffect(loadBackups, [])

  async function save(s: Setting) {
    const id = `${s.category}/${s.key}`
    setBusyKey(id)
    setError(null)
    setMessage(null)
    try {
      const value = draft[id] ?? s.value
      await api.updateSetting({ category: s.category, key: s.key, value })
      if (s.category === 'ui' && s.key === 'currency_display') {
        setCurrencyDisplay(value)
      }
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
      <PageHelp
        title="تنظیمات"
        steps={[
      "اطلاعات فروشگاه (نام، تلفن، نشانی) روی سربرگ فاکتورهای چاپی می‌آید.",
      "مالیات را می‌توانید فعال/غیرفعال و نرخ آن را تعیین کنید؛ در جمع سبد فروش اعمال می‌شود.",
      "پشتیبان‌گیری خودکار را فعال کنید و بازهٔ آن را تنظیم کنید.",
      "دورهٔ مالی جاری اینجا نمایش داده می‌شود و بستن دوره از همین صفحه انجام می‌شود.",
        ]}
        note="پیش از بستن دوره، همهٔ اسناد باید متوازن و بدون کسری موقت باشند."
      />
      <section className="panel">
        <h2>پشتیبان‌گیری</h2>
        <div className="row" style={{ marginBottom: 10 }}>
          <button className="primary" disabled={backupBusy} onClick={createBackup}>
            {backupBusy ? 'در حال پشتیبان‌گیری…' : 'پشتیبان‌گیری اکنون'}
          </button>
          <span className="muted">
            پشتیبان‌گیری خودکار بر اساس تنظیمات «پشتیبان‌گیری» انجام می‌شود.
          </span>
        </div>
        {backupError && <div className="alert error">{backupError}</div>}
        {backupMessage && <div className="alert ok">{backupMessage}</div>}
        {backups.length === 0 ? (
          <p className="muted">هنوز پشتیبانی ساخته نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>فایل</th>
                <th>تاریخ</th>
                <th>حجم</th>
              </tr>
            </thead>
            <tbody>
              {backups.map((b) => (
                <tr key={b.path}>
                  <td>{b.path}</td>
                  <td>{b.createdAt.slice(0, 19).replace('T', ' ')}</td>
                  <td>{humanSize(b.sizeBytes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="panel">
        <h2>دوره‌های مالی</h2>
        <div className="row" style={{ marginBottom: 10 }}>
          <button className="primary" onClick={openNewPeriod}>
            دورهٔ مالی جدید
          </button>
        </div>
        {periodFormOpen && (
          <form className="panel" onSubmit={savePeriod} style={{ marginBottom: 10 }}>
            <div className="row">
              <input
                className="grow"
                aria-label="نام دورهٔ مالی"
                placeholder="نام دوره (مثلاً سال مالی ۱۴۰۶)"
                value={periodName}
                onChange={(e) => setPeriodName(e.target.value)}
              />
              <JalaliDateInput value={periodStart} onChange={setPeriodStart} label="شروع دوره" />
              <JalaliDateInput value={periodEnd} onChange={setPeriodEnd} label="پایان دوره" />
            </div>
            <div className="row" style={{ marginTop: 8 }}>
              <button className="primary" type="submit" disabled={periodFormBusy}>
                {periodFormBusy
                  ? 'در حال ذخیره…'
                  : periodEditingId
                    ? 'ذخیرهٔ ویرایش'
                    : 'ثبت دوره'}
              </button>
              <button
                className="ghost"
                type="button"
                onClick={() => setPeriodFormOpen(false)}
              >
                انصراف
              </button>
            </div>
          </form>
        )}
        {periodError && <div className="alert error">{periodError}</div>}
        {periodMessage && <div className="alert ok">{periodMessage}</div>}
        {periods.length === 0 ? (
          <p className="muted">دوره‌ای ثبت نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>دوره</th>
                <th>از</th>
                <th>تا</th>
                <th>وضعیت</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {periods.map((p) => (
                <tr key={p.id}>
                  <td>
                    {p.name}
                    {p.isCurrent && <span className="badge ok" style={{ marginInlineStart: 6 }}>جاری</span>}
                  </td>
                  <td title={p.startDate}>{gregorianToJalali(p.startDate)}</td>
                  <td title={p.endDate}>{gregorianToJalali(p.endDate)}</td>
                  <td>
                    <span className={p.status === 'open' ? 'badge ok' : 'badge warn'}>
                      {p.status === 'open' ? 'باز' : 'بسته'}
                    </span>
                  </td>
                  <td>
                    <span className="row">
                      {p.status === 'open' && (
                        <button
                          className="ghost"
                          disabled={periodBusy === p.id}
                          onClick={() => openEditPeriod(p)}
                        >
                          ویرایش
                        </button>
                      )}
                      {p.status === 'open' ? (
                        <button
                          className="ghost"
                          disabled={periodBusy === p.id}
                          onClick={() => closePeriod(p)}
                        >
                          {periodBusy === p.id ? 'در حال بستن…' : 'بستن دوره'}
                        </button>
                      ) : (
                        <button
                          className="ghost"
                          disabled={periodBusy === p.id}
                          onClick={() => reopenPeriod(p)}
                        >
                          {periodBusy === p.id ? 'در حال بازگشایی…' : 'بازگشایی'}
                        </button>
                      )}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <p className="muted">
          بستن دوره سند اختتامیه می‌زند و سود/زیان را به حساب سود انباشته منتقل می‌کند؛
          تا تعیین تکلیف ارزش‌گذاری معلق مجاز نیست.
        </p>
      </section>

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
                      ) : s.category === 'ui' && s.key === 'currency_display' ? (
                        <select
                          aria-label="واحد نمایش مبالغ"
                          value={value}
                          onChange={(e) => setDraft({ ...draft, [id]: e.target.value })}
                        >
                          <option value="rial">ریال</option>
                          <option value="toman">تومان</option>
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
