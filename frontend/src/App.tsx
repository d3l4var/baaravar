import { useState } from 'react'
import Dashboard from './pages/Dashboard'
import Sales from './pages/Sales'
import Products from './pages/Products'
import Reports from './pages/Reports'

type Tab = 'dashboard' | 'sales' | 'products' | 'reports'

const TABS: { id: Tab; label: string }[] = [
  { id: 'dashboard', label: 'داشبورد' },
  { id: 'sales', label: 'فروش' },
  { id: 'products', label: 'کالاها و انبار' },
  { id: 'reports', label: 'گزارش‌ها' },
]

export default function App() {
  const [tab, setTab] = useState<Tab>('dashboard')

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">
          <span className="brand-name">بارآور</span>
          <span className="brand-sub">حسابداری و مدیریت فروشگاه</span>
        </div>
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
        {tab === 'dashboard' && <Dashboard />}
        {tab === 'sales' && <Sales />}
        {tab === 'products' && <Products />}
        {tab === 'reports' && <Reports />}
      </main>
    </div>
  )
}
