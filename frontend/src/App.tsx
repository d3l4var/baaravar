import { useEffect, useState } from 'react'
import { api, setAccessToken, setCurrencyDisplay } from './api'
import Dashboard from './pages/Dashboard'
import Sales from './pages/Sales'
import Invoices from './pages/Invoices'
import Purchases from './pages/Purchases'
import Products from './pages/Products'
import Stocktake from './pages/Stocktake'
import Cheques from './pages/Cheques'
import Contacts from './pages/Contacts'
import Cash from './pages/Cash'
import Expenses from './pages/Expenses'
import Settings from './pages/Settings'
import Reports from './pages/Reports'
import { todayJalali } from './jalali'
import ErrorBoundary from './ErrorBoundary'

type Tab =
  | 'dashboard'
  | 'sales'
  | 'invoices'
  | 'purchases'
  | 'products'
  | 'stocktake'
  | 'cheques'
  | 'contacts'
  | 'cash'
  | 'expenses'
  | 'settings'
  | 'reports'

const TABS: { id: Tab; label: string }[] = [
  { id: 'dashboard', label: 'داشبورد' },
  { id: 'sales', label: 'فروش' },
  { id: 'invoices', label: 'فاکتورها' },
  { id: 'purchases', label: 'خرید' },
  { id: 'products', label: 'کالاها و انبار' },
  { id: 'stocktake', label: 'انبارگردانی' },
  { id: 'cheques', label: 'چک‌ها' },
  { id: 'contacts', label: 'طرف حساب‌ها' },
  { id: 'cash', label: 'صندوق و بانک' },
  { id: 'expenses', label: 'هزینه‌ها' },
  { id: 'settings', label: 'تنظیمات' },
  { id: 'reports', label: 'گزارش‌ها' },
]

function tabFromHash(): Tab {
  const id = window.location.hash.slice(1)
  return TABS.some((item) => item.id === id) ? (id as Tab) : 'dashboard'
}

export default function App() {
  const [tab, setTab] = useState<Tab>(() => tabFromHash())

  useEffect(() => {
    const syncTab = () => setTab(tabFromHash())
    window.addEventListener('hashchange', syncTab)
    return () => window.removeEventListener('hashchange', syncTab)
  }, [])

  useEffect(() => {
    if (tab === 'dashboard' && !window.location.hash) return
    const nextHash = `#${tab}`
    if (window.location.hash !== nextHash) window.location.hash = tab
  }, [tab])

  const [theme, setTheme] = useState<'light' | 'dark'>(() => {
    try {
      const saved = window.localStorage.getItem('baaravar:theme')
      if (saved === 'light' || saved === 'dark') return saved
    } catch { /* Storage is optional; use the default theme. */ }
    return 'dark'
  })
  useEffect(() => {
    document.documentElement.dataset.theme = theme
    document.documentElement.style.colorScheme = theme
  }, [theme])
  const toggleTheme = () => setTheme((current) => {
    const next = current === 'light' ? 'dark' : 'light'
    try { window.localStorage.setItem('baaravar:theme', next) } catch { /* Optional persistence. */ }
    return next
  })

  const [, setCurrencyTick] = useState(0)

  // واحد نمایش مبالغ از تنظیمات خوانده می‌شود (ذخیره‌سازی همیشه ریال است)
  useEffect(() => {
    api
      .settings()
      .then((list) => {
        const row = (Array.isArray(list) ? list : []).find(
          (s) => s.category === 'ui' && s.key === 'currency_display',
        )
        setCurrencyDisplay(row?.value === 'toman' ? 'toman' : 'rial')
        // برای اعمال فوری روی رندر بعدی
        setCurrencyTick((v) => v + 1)
      })
      .catch(() => undefined)
  }, [])
  // کد دسترسی فقط وقتی لازم می‌شود که سرور با --host غیرمحلی و توکن اجرا شده باشد
  const [needToken, setNeedToken] = useState(false)
  const [tokenInput, setTokenInput] = useState('')
  useEffect(() => {
    const onUnauthorized = () => setNeedToken(true)
    window.addEventListener('baravar:unauthorized', onUnauthorized)
    return () => window.removeEventListener('baravar:unauthorized', onUnauthorized)
  }, [])

  // ساعت جاری برای نمایش تاریخ و ساعت در سرصفحه
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const t = window.setInterval(() => setNow(new Date()), 30000)
    return () => window.clearInterval(t)
  }, [])

  return (
    <div className="app">
      <header className="topbar">
        <div className="topbar-top">
          <div className="brand">
            <span className="brand-name">بارآور</span>
            <span className="brand-sub">حسابداری و مدیریت فروشگاه</span>
          </div>
          <div className="topbar-actions">
            <button className="theme-toggle" type="button" onClick={toggleTheme} aria-label={theme === 'light' ? 'فعال‌سازی تم تیره' : 'فعال‌سازی تم روشن'} aria-pressed={theme === 'dark'}>
              {theme === 'light' ? 'تم تیره ☾' : 'تم روشن ☼'}
            </button>
            <div className="today" title="تاریخ و ساعت">
            <span className="today-date">{todayJalali()}</span>
            <span className="today-time">
              {String(now.getHours()).padStart(2, '0')}:{String(now.getMinutes()).padStart(2, '0')}
            </span>
            </div>
          </div>
        </div>
        <nav className="tabs app-nav" aria-label="ناوبری اصلی">
          <button className={tab === 'dashboard' ? 'tab active' : 'tab'} aria-current={tab === 'dashboard' ? 'page' : undefined} onClick={() => setTab('dashboard')}>میزکار</button>
          {[
            { label: 'عملیات', ids: ['sales', 'purchases', 'invoices'] as Tab[] },
            { label: 'کالا و انبار', ids: ['products', 'stocktake'] as Tab[] },
            { label: 'مالی', ids: ['cash', 'contacts', 'expenses', 'cheques'] as Tab[] },
            { label: 'تحلیل', ids: ['reports'] as Tab[] },
            { label: 'مدیریت', ids: ['settings'] as Tab[] },
          ].map((group) => {
            const active = group.ids.includes(tab)
            return (
              <details name="primary-navigation" className={active ? 'nav-group active' : 'nav-group'} key={group.label}>
                <summary aria-current={active ? 'page' : undefined}>
                  {group.label}<span className="nav-chevron" aria-hidden="true">⌄</span>
                </summary>
                <div className="nav-menu">
                  {group.ids.map((id) => {
                    const item = TABS.find((entry) => entry.id === id)!
                    return (
                      <button
                        type="button"
                        key={id}
                        className={tab === id ? 'nav-menu-item active' : 'nav-menu-item'}
                        aria-current={tab === id ? 'page' : undefined}
                        onClick={(event) => {
                          setTab(id)
                          event.currentTarget.closest('details')?.removeAttribute('open')
                        }}
                      >
                        <span>{item.label}</span>
                        {tab === id && <span aria-hidden="true">●</span>}
                      </button>
                    )
                  })}
                </div>
              </details>
            )
          })}
        </nav>
      </header>

      {needToken && (
        <div className="modal-backdrop">
          <form
            className="modal"
            onSubmit={(e) => {
              e.preventDefault()
              if (!tokenInput.trim()) return
              setAccessToken(tokenInput.trim())
              setNeedToken(false)
              window.location.reload()
            }}
          >
            <h2>کد دسترسی</h2>
            <p className="muted">
              این نسخه روی شبکه اجرا شده است؛ برای دیدن داده‌ها کد دسترسی را وارد کنید.
            </p>
            <input
              type="password"
              autoFocus
              placeholder="کد دسترسی"
              value={tokenInput}
              onChange={(e) => setTokenInput(e.target.value)}
            />
            <button className="primary" type="submit">
              ورود
            </button>
          </form>
        </div>
      )}
      <main className="content">
        <ErrorBoundary>
        {tab === 'dashboard' && <Dashboard />}
        {tab === 'sales' && <Sales />}
        {tab === 'invoices' && <Invoices />}
        {tab === 'purchases' && <Purchases />}
        {tab === 'products' && <Products />}
        {tab === 'stocktake' && <Stocktake />}
        {tab === 'cheques' && <Cheques />}
        {tab === 'contacts' && <Contacts />}
        {tab === 'cash' && <Cash />}
        {tab === 'expenses' && <Expenses />}
        {tab === 'settings' && <Settings />}
        {tab === 'reports' && <Reports />}
        </ErrorBoundary>
      </main>
    </div>
  )
}
