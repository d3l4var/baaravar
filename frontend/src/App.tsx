import { useState } from 'react'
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
import Onboarding, { shouldShowOnboarding } from './components/Onboarding'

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

export default function App() {
  const [tab, setTab] = useState<Tab>('dashboard')
  const [showHelp, setShowHelp] = useState<boolean>(() => {
    // ?onboarding=1 برای نمایش دوباره (دمو و آزمون)
    try {
      if (new URLSearchParams(window.location.search).has('onboarding')) return true
    } catch {
      /* noop */
    }
    return shouldShowOnboarding()
  })

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">
          <span className="brand-name">بارآور</span>
          <span className="brand-sub">حسابداری و مدیریت فروشگاه</span>
        </div>
        <div className="today" title="تاریخ امروز (شمسی)">
          {todayJalali()}
        </div>
        <button
          className="tab help"
          onClick={() => setShowHelp(true)}
          title="راهنمای شروع و آموزش گام‌به‌گام"
        >
          راهنما
        </button>
        <nav className="tabs">
          {TABS.map((t) => (
            <button
              key={t.id}
              className={t.id === tab ? 'tab active' : 'tab'}
              onClick={() => setTab(t.id)}
            >
              {t.label}
            </button>
          ))}
        </nav>
      </header>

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

      {showHelp && (
        <Onboarding onNavigate={(t) => setTab(t as Tab)} onClose={() => setShowHelp(false)} />
      )}
    </div>
  )
}
