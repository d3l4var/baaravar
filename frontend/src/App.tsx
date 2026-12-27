import { useEffect, useRef, useState, type CSSProperties } from 'react'
import './navigation.css'
import NavIcon, { type NavIconName } from './components/NavIcon'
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
import { HelpContext, type HelpContent } from './HelpContext'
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

const NAV_GROUPS: { id: string; label: string; icon: NavIconName; primary: Tab; ids: Tab[] }[] = [
  { id: 'operations', label: 'عملیات', icon: 'operations', primary: 'sales', ids: ['sales', 'purchases', 'invoices'] },
  { id: 'inventory', label: 'کالا و انبار', icon: 'inventory', primary: 'products', ids: ['products', 'stocktake'] },
  { id: 'finance', label: 'مالی', icon: 'finance', primary: 'cash', ids: ['cash', 'contacts', 'expenses', 'cheques'] },
  { id: 'analysis', label: 'تحلیل', icon: 'analysis', primary: 'reports', ids: ['reports'] },
  { id: 'management', label: 'مدیریت', icon: 'management', primary: 'settings', ids: ['settings'] },
]

const TAB_ICONS: Record<Tab, NavIconName> = {
  dashboard: 'dashboard',
  sales: 'sales',
  invoices: 'invoices',
  purchases: 'purchases',
  products: 'products',
  stocktake: 'stocktake',
  cheques: 'cheques',
  contacts: 'contacts',
  cash: 'cash',
  expenses: 'expenses',
  settings: 'settings',
  reports: 'reports',
}

const NAV_DESCRIPTIONS: Partial<Record<Tab, string>> = {
  sales: 'ثبت و تکمیل فروش روزانه',
  purchases: 'ثبت خرید و دریافت کالا',
  invoices: 'مشاهده و پیگیری اسناد',
  products: 'مدیریت کالا، قیمت و بارکد',
  stocktake: 'شمارش و کنترل موجودی',
  cash: 'حساب صندوق، بانک و گردش وجوه',
  contacts: 'مدیریت مشتریان و تأمین‌کنندگان',
  expenses: 'ثبت و پیگیری هزینه‌ها',
  cheques: 'مدیریت چک‌های دریافتی و پرداختی',
  reports: 'گزارش‌های مالی و عملیاتی',
  settings: 'تنظیمات فروشگاه و برنامه',
}

const WEEKDAY_NAMES = ['یکشنبه', 'دوشنبه', 'سه‌شنبه', 'چهارشنبه', 'پنجشنبه', 'جمعه', 'شنبه']

function weekdayName(date: Date): string {
  return WEEKDAY_NAMES[date.getDay()] ?? ''
}

function tabFromHash(): Tab {
  const id = window.location.hash.slice(1)
  return TABS.some((item) => item.id === id) ? (id as Tab) : 'dashboard'
}

export default function App() {
  const [tab, setTab] = useState<Tab>(() => tabFromHash())
  const [openGroup, setOpenGroup] = useState<string | null>(null)
  const [pinnedGroup, setPinnedGroup] = useState(false)
  const navRef = useRef<HTMLElement | null>(null)

  useEffect(() => {
    if (openGroup && pinnedGroup) {
      navRef.current?.querySelector<HTMLButtonElement>('.nav-menu-item')?.focus()
    }
  }, [openGroup, pinnedGroup])

  useEffect(() => {
    const closeOnOutsidePointer = (event: PointerEvent) => {
      if (navRef.current && !navRef.current.contains(event.target as Node)) {
        setOpenGroup(null)
        setPinnedGroup(false)
      }
    }
    document.addEventListener('pointerdown', closeOnOutsidePointer)
    return () => document.removeEventListener('pointerdown', closeOnOutsidePointer)
  }, [])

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
  const [help, setHelp] = useState<HelpContent | null>(null)
  const [helpOpen, setHelpOpen] = useState(false)
  const [tokenInput, setTokenInput] = useState('')
  useEffect(() => {
    const onUnauthorized = () => setNeedToken(true)
    window.addEventListener('baravar:unauthorized', onUnauthorized)
    return () => window.removeEventListener('baravar:unauthorized', onUnauthorized)
  }, [])

  // ساعت جاری برای نمایش تاریخ و ساعت در سرصفحه
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    setHelpOpen(false)
  }, [help?.title])
  useEffect(() => {
    if (!helpOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setHelpOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [helpOpen])
  useEffect(() => {
    const t = window.setInterval(() => setNow(new Date()), 30000)
    return () => window.clearInterval(t)
  }, [])

  return (
    <HelpContext.Provider value={{ setHelp }}>
    <div className="app">
      <header className="topbar">
        <div className="topbar-top">
          <div className="brand">
            <span className="brand-name">بارآور</span>
            {help && (
              <button
                type="button"
                className={helpOpen ? 'help-bubble active' : 'help-bubble'}
                onClick={() => setHelpOpen((v) => !v)}
                title={helpOpen ? 'پنهان‌کردن راهنمای این بخش' : 'نمایش راهنمای این بخش'}
                aria-expanded={helpOpen}
              >
                راهنما
              </button>
            )}
          </div>
          <div className="topbar-actions">
            <button
              className="theme-toggle"
              type="button"
              onClick={toggleTheme}
              title={theme === 'light' ? 'روز است؛ برای شب کلیک کنید' : 'شب است؛ برای روز کلیک کنید'}
              aria-label={`${weekdayName(now)} — تغییر به ${theme === 'light' ? 'شب' : 'روز'}`}
              aria-pressed={theme === 'dark'}
            >
              <span className="theme-toggle-day">{weekdayName(now)}</span>
              <span className="theme-toggle-icon" aria-hidden="true">{theme === 'light' ? '☼' : '☾'}</span>
            </button>
            <div className="today" title="تاریخ و ساعت">
            <span className="today-date">{todayJalali()}</span>
            <span className="today-time">
              {new Intl.DateTimeFormat('fa-IR-u-nu-arabext', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(now)}
            </span>
            </div>
          </div>
        </div>
        <nav
          ref={navRef}
          className={openGroup ? 'tabs app-nav is-expanded' : 'tabs app-nav'}
          aria-label="ناوبری اصلی"
          onKeyDown={(event) => {
            if (event.key === 'Escape') {
              setOpenGroup(null)
              setPinnedGroup(false)
            }
          }}
        >
          <div className={openGroup ? 'nav-rail is-expanded' : 'nav-rail'}>
            <button
              type="button"
              className={tab === 'dashboard' ? 'nav-home active' : 'nav-home'}
              aria-current={tab === 'dashboard' ? 'page' : undefined}
              onClick={() => {
                setTab('dashboard')
                setOpenGroup(null)
                setPinnedGroup(false)
              }}
            >
              <span className="nav-home-icon"><NavIcon name={TAB_ICONS.dashboard} /></span>
              <span>میزکار</span>
            </button>
            {NAV_GROUPS.map((group) => {
              const active = group.ids.includes(tab)
              const expanded = openGroup === group.id
              return (
                <button
                  type="button"
                  key={group.id}
                  className={active ? 'nav-trigger active' : 'nav-trigger'}
                  aria-current={active ? 'page' : undefined}
                  aria-expanded={expanded}
                  aria-controls="expanded-navigation-panel"
                  onClick={() => {
                    if (openGroup === group.id && pinnedGroup) {
                      setOpenGroup(null)
                      setPinnedGroup(false)
                    } else {
                      setTab(group.primary)
                      setOpenGroup(group.id)
                      setPinnedGroup(true)
                    }
                  }}
                >
                  <span className="nav-trigger-icon"><NavIcon name={group.icon} /></span>
                  <span>{group.label}</span>
                </button>
              )
            })}
          </div>
          {openGroup && (() => {
            const group = NAV_GROUPS.find((item) => item.id === openGroup)
            if (!group) return null
            return (
              <section
                id="expanded-navigation-panel"
                className={NAV_GROUPS.findIndex((item) => item.id === group.id) < 2 ? 'nav-expanded-panel' : 'nav-expanded-panel is-right'}
                style={(() => {
                  const index = NAV_GROUPS.findIndex((item) => item.id === group.id)
                  // پنل در سمتی باز می‌شود که فضای بیشتری دارد و با فاصلهٔ ۱۰px از گروه فعال شروع می‌شود.
                  if (index < 2) {
                    return {
                      '--nav-offset': `calc((100% + 10px) / 6 * ${index + 2})`,
                      '--nav-width': `calc(100% - (100% + 10px) / 6 * ${index + 2})`,
                    } as CSSProperties
                  }
                  return {
                    '--nav-offset': '0px',
                    '--nav-width': `calc((100% + 10px) / 6 * ${index + 1} - 10px)`,
                    flexDirection: 'row-reverse',
                  } as CSSProperties
                })()}
                aria-label={`زیرصفحه‌های ${group.label}`}
              >
                <div className="nav-expanded-items">
                  {group.ids.map((id) => {
                    const item = TABS.find((entry) => entry.id === id)!
                    return (
                      <button
                        type="button"
                        key={id}
                        className={tab === id ? 'nav-menu-item active' : 'nav-menu-item'}
                        aria-current={tab === id ? 'page' : undefined}
                        onClick={() => {
                          setTab(id)
                          setPinnedGroup(true)
                        }}
                      >
                        <span className="nav-menu-item-icon"><NavIcon name={TAB_ICONS[id]} /></span>
                        <span className="nav-menu-item-text">
                          <span className="nav-menu-item-title">{item.label}</span>
                          <span className="nav-menu-item-description">{NAV_DESCRIPTIONS[id] ?? 'مدیریت و مشاهده اطلاعات'}</span>
                        </span>
                      </button>
                    )
                  })}
                </div>
              </section>
            )
          })()}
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
      {help && helpOpen && (
        <div className="help-overlay" role="presentation" onClick={() => setHelpOpen(false)}>
          <section
            className="panel page-help help-modal"
            role="dialog"
            aria-modal="true"
            aria-label={`راهنمای ${help.title}`}
            onClick={(e) => e.stopPropagation()}
          >
            <h2 className="page-help-title">راهنمای {help.title}</h2>
            <div className="help-section">
              <h3>در این بخش می‌توانید</h3>
              <ul className="page-help-steps">
                {help.can.map((item) => <li key={item}>{item}</li>)}
              </ul>
            </div>
            <div className="help-section">
              <h3>تأثیر سایر بخش‌ها بر این بخش</h3>
              <ul className="page-help-steps">
                {help.affectedBy.map((item) => <li key={item}>{item}</li>)}
              </ul>
            </div>
            <div className="help-section">
              <h3>تأثیر این بخش بر سایر بخش‌ها</h3>
              <ul className="page-help-steps">
                {help.affects.map((item) => <li key={item}>{item}</li>)}
              </ul>
            </div>
            {help.note && <p className="muted page-help-note">{help.note}</p>}
            <div className="row" style={{ justifyContent: 'flex-end' }}>
              <button type="button" className="primary" onClick={() => setHelpOpen(false)}>بستن راهنما</button>
            </div>
          </section>
        </div>
      )}
    </div>
    </HelpContext.Provider>
  )
}
