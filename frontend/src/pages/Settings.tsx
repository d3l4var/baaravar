import PageHelp from '../components/PageHelp'
import ConfirmDialog from '../components/ConfirmDialog'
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
  calendar: 'تقویم نمایش',
  language: 'زبان رابط کاربری',
  currency_display: 'واحد نمایش مبالغ',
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
  const [activeTab, setActiveTab] = useState('ui')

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
  const [periodDialog, setPeriodDialog] = useState<{ mode: 'close' | 'reopen'; period: FiscalPeriod } | null>(null)
  const [periodError, setPeriodError] = useState<string | null>(null)
  const [periodMessage, setPeriodMessage] = useState<string | null>(null)

  function loadPeriods() {
    api
      .periods()
      .then((list) => setPeriods(Array.isArray(list) ? list : []))
      .catch((e: Error) => setPeriodError(e.message))
  }

  async function closePeriod(p: FiscalPeriod, reason: string) {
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

  async function reopenPeriod(p: FiscalPeriod, reason: string) {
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
  const settingTabs = [
    { id: 'general', label: 'فروشگاه' }, { id: 'financial', label: 'مالی' },
    { id: 'tax', label: 'مالیات' }, { id: 'ui', label: 'رابط کاربری' },
    { id: 'barcode', label: 'بارکد' }, { id: 'backup', label: 'پشتیبان‌گیری' },
    { id: 'periods', label: 'دوره مالی' },
  ]
  const editableSystemKeys = new Set([
    'ui/calendar', 'ui/language', 'ui/currency_display',
    'backup/auto_enabled', 'backup/interval_hours', 'backup/max_versions',
    'general/shop_name', 'general/shop_phone', 'general/shop_address',
  ])
  const visibleRows = grouped[activeTab] ?? []

  return (
    <div className="stack settings-page">
      <PageHelp
        title="تنظیمات"
        can={[
          "تنظیمات را در زبانه‌های فروشگاه، مالی، مالیات، رابط کاربری، بارکد، پشتیبان‌گیری و دوره مالی مدیریت کنید.",
          "برای هر مورد مقدار را تغییر دهید و همان مورد را ذخیره کنید؛ واحد نمایش ریال/تومان را می‌توانید عوض کنید.",
          "از زبانهٔ پشتیبان‌گیری پشتیبان فوری بگیرید و از زبانهٔ دوره مالی دوره را ببندید یا بازگشایی کنید.",
        ]}
        inputs={[
          "واحد پول پایه و برخی کلیدهای سیستمی محافظت‌شده‌اند و تغییرشان ممکن نیست.",
          "پشتیبان‌گیری خودکار به زمان‌بندی و فایل‌های پشتیبان قبلی وابسته است.",
        ]}
        outputs={[
          "نرخ مالیات از سند بعدی روی فروش و خرید اعمال می‌شود و در سود و زیان اثر دارد.",
          "واحد نمایش مبالغ روی همهٔ صفحه‌ها و گزارش‌ها اثر می‌گذارد.",
          "بستن دوره سند اختتامیه می‌زند، سود/زیان را به سود انباشته می‌برد و ثبت سند در آن دوره را می‌بندد؛ بازگشایی دوباره آن را باز می‌کند.",
          "پشتیبان‌گیری فایل نسخهٔ پشتیبان پایگاه‌داده را می‌سازد.",
        ]}
        note="پیش از بستن دوره، همهٔ اسناد باید متوازن و بدون کسری موقت باشند."
      />
      <div className="settings-tabs" role="tablist" aria-label="دسته‌بندی تنظیمات">
        {settingTabs.map((item) => <button key={item.id} type="button" role="tab"
          id={`settings-tab-${item.id}`} aria-selected={activeTab === item.id}
          aria-controls="settings-tab-panel" className={activeTab === item.id ? 'settings-tab active' : 'settings-tab'}
          onClick={() => setActiveTab(item.id)}>{item.label}</button>)}
      </div>
      <section id="settings-tab-panel" className="panel settings-tab-panel" role="tabpanel" aria-labelledby={`settings-tab-${activeTab}`}>
        {activeTab === 'periods' ? <>
          <div className="section-heading"><h2>دوره‌های مالی</h2></div>
          {periodError && <div className="alert error">{periodError}</div>}
          {periodMessage && <div className="alert ok">{periodMessage}</div>}
          {periods.length === 0 ? <p className="muted">دوره‌ای ثبت نشده است.</p> : (
            <table><thead><tr><th>دوره</th><th>از</th><th>تا</th><th>وضعیت</th><th></th></tr></thead>
              <tbody>{periods.map((p) => <tr key={p.id}>
                <td>{p.name}{p.isCurrent && <span className="badge ok" style={{ marginInlineStart: 6 }}>جاری</span>}</td>
                <td title={p.startDate}>{gregorianToJalali(p.startDate)}</td><td title={p.endDate}>{gregorianToJalali(p.endDate)}</td>
                <td><span className={p.status === 'open' ? 'badge ok' : 'badge warn'}>{p.status === 'open' ? 'باز' : 'بسته'}</span></td>
                <td>{p.status === 'open' ? <button className="ghost" disabled={periodBusy === p.id} onClick={() => setPeriodDialog({ mode: 'close', period: p })}>{periodBusy === p.id ? 'در حال بستن…' : 'بستن دوره'}</button> :
                  <button className="ghost" disabled={periodBusy === p.id} onClick={() => setPeriodDialog({ mode: 'reopen', period: p })}>{periodBusy === p.id ? 'در حال بازگشایی…' : 'بازگشایی'}</button>}</td>
              </tr>)}</tbody>
            </table>
          )}
          <p className="muted">بستن دوره سند اختتامیه می‌زند و سود/زیان را به حساب سود انباشته منتقل می‌کند؛ تا تعیین تکلیف ارزش‌گذاری معلق مجاز نیست.</p>
        </> : activeTab === 'backup' ? <>
          <div className="section-heading"><h2>پشتیبان‌گیری</h2>
            <button className="primary" disabled={backupBusy} onClick={createBackup}>{backupBusy ? 'در حال پشتیبان‌گیری…' : 'پشتیبان‌گیری اکنون'}</button>
          </div>
          <p className="muted">پشتیبان‌گیری خودکار بر اساس تنظیمات همین زبانه انجام می‌شود.</p>
          {error && <div className="alert error">{error}</div>}
          {message && <div className="alert ok">{message}</div>}
          {backupError && <div className="alert error">{backupError}</div>}
          {backupMessage && <div className="alert ok">{backupMessage}</div>}
          {backups.length === 0 ? <p className="muted">هنوز پشتیبانی ساخته نشده است.</p> : (
            <table><thead><tr><th>فایل</th><th>تاریخ</th><th>حجم</th></tr></thead>
              <tbody>{backups.map((b) => <tr key={b.path}><td>{b.path}</td><td>{gregorianToJalali(b.createdAt.slice(0, 10))} {b.createdAt.slice(11, 16)}</td><td>{humanSize(b.sizeBytes)}</td></tr>)}</tbody>
            </table>
          )}
          <div className="settings-backup-config">
            <div className="section-heading"><h3>تنظیمات پشتیبان‌گیری</h3></div>
            <div className="settings-fields">
              {visibleRows.map((s) => {
                const id = `${s.category}/${s.key}`, value = draft[id] ?? s.value
                const changed = value !== s.value
                return <div className="setting-field" key={id}>
                  <div className="setting-field-copy"><label>{KEY_LABEL[s.key] ?? s.key}</label>{s.description && <span className="muted">{s.description}</span>}</div>
                  <div className="setting-field-control">
                    {s.valueType === 'bool' ? <select aria-label={KEY_LABEL[s.key] ?? s.key} value={value} onChange={(e) => setDraft({ ...draft, [id]: e.target.value })}><option value="1">فعال</option><option value="0">غیرفعال</option></select> :
                      <input aria-label={KEY_LABEL[s.key] ?? s.key} type="number" min="1" max={s.key === 'interval_hours' ? 720 : 1000} value={value} onChange={(e) => setDraft({ ...draft, [id]: e.target.value })} />}
                    <button className={changed ? 'primary' : 'ghost'} disabled={!changed || busyKey === id} onClick={() => save(s)}>{busyKey === id ? 'در حال ذخیره…' : 'ذخیره'}</button>
                  </div>
                </div>
              })}
            </div>
          </div>
        </> : <>
          <div className="section-heading"><h2>{CATEGORY_LABEL[activeTab] ?? 'تنظیمات'}</h2></div>
          {activeTab === 'ui' && <p className="muted">رابط فعلی فارسی و تقویم عملیاتی شمسی است. گزینه‌های جایگزین تا پشتیبانی کامل در موتور تاریخ و ترجمه غیرفعال‌اند.</p>}
          {error && <div className="alert error">{error}</div>}{message && <div className="alert ok">{message}</div>}
          {visibleRows.length === 0 ? <p className="muted">تنظیمی در این دسته وجود ندارد.</p> : (
            <div className="settings-fields">
              {visibleRows.map((s) => {
                const id = `${s.category}/${s.key}`, value = draft[id] ?? s.value
                const changed = value !== s.value, canEdit = !s.isSystem || editableSystemKeys.has(id)
                let control
                if (id === 'general/currency') control = <select aria-label="واحد پول پایه" value={value} disabled><option value="RIAL">ریال (RIAL)</option></select>
                else if (id === 'ui/calendar') control = <select aria-label="تقویم نمایش" value={value} disabled><option value="jalali">هجری شمسی</option></select>
                else if (id === 'ui/language') control = <select aria-label="زبان رابط کاربری" value={value} disabled><option value="fa">فارسی</option></select>
                else if (id === 'ui/currency_display') control = <select aria-label="واحد نمایش مبالغ" value={value} onChange={(e) => setDraft({ ...draft, [id]: e.target.value })}><option value="rial">ریال</option><option value="toman">تومان</option></select>
                else if (s.valueType === 'bool') control = <select aria-label={KEY_LABEL[s.key] ?? s.key} value={value} onChange={(e) => setDraft({ ...draft, [id]: e.target.value })}><option value="1">فعال</option><option value="0">غیرفعال</option></select>
                else if (s.valueType === 'int') control = <input aria-label={KEY_LABEL[s.key] ?? s.key} type="number" min="1" max={s.key === 'interval_hours' ? 720 : 1000} value={value} onChange={(e) => setDraft({ ...draft, [id]: e.target.value })} />
                else control = <input aria-label={KEY_LABEL[s.key] ?? s.key} value={value} disabled={!canEdit} onChange={(e) => setDraft({ ...draft, [id]: e.target.value })} />
                return <div className="setting-field" key={id}>
                  <div className="setting-field-copy"><label>{KEY_LABEL[s.key] ?? s.key}</label>
                    {s.description && <span className="muted">{s.description}</span>}
                    {!canEdit && <span className="muted">این مقدار سیستمی و محافظت‌شده است.</span>}
                    {(id === 'ui/calendar' || id === 'ui/language') && <span className="muted">گزینه‌های دیگر هنوز در کل برنامه پشتیبانی نمی‌شوند.</span>}
                  </div>
                  <div className="setting-field-control">{control}
                    <button className={changed ? 'primary' : 'ghost'} disabled={!canEdit || !changed || busyKey === id} onClick={() => save(s)}>{busyKey === id ? 'در حال ذخیره…' : 'ذخیره'}</button>
                  </div>
                </div>
              })}
            </div>
          )}
        </>}
      </section>
      {rows.length === 0 && !error && <p className="muted">تنظیمی یافت نشد.</p>}
      {periodDialog && (
        <ConfirmDialog
          title={periodDialog.mode === 'close' ? 'بستن دوره مالی' : 'بازگشایی دوره مالی'}
          message={periodDialog.mode === 'close'
            ? `دوره «${periodDialog.period.name}» بسته شود؟ سند اختتامیه صادر می‌شود.`
            : `دوره «${periodDialog.period.name}» بازگشایی شود؟ دلیل بازگشایی الزامی است.`}
          confirmLabel={periodDialog.mode === 'close' ? 'بستن دوره' : 'بازگشایی'}
          danger={periodDialog.mode === 'close'}
          input={{
            label: periodDialog.mode === 'close' ? 'دلیل بستن دوره' : 'دلیل بازگشایی دوره (الزامی)',
            defaultValue: periodDialog.mode === 'close' ? 'پایان دوره مالی' : '',
            required: true,
            placeholder: 'دلیل را بنویسید',
          }}
          onConfirm={(reason) => {
            const d = periodDialog
            setPeriodDialog(null)
            if (d.mode === 'close') void closePeriod(d.period, reason)
            else void reopenPeriod(d.period, reason)
          }}
          onCancel={() => setPeriodDialog(null)}
        />
      )}
    </div>
  )
}
