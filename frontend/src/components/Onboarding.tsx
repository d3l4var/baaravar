import { useState } from 'react'

export type TabId =
  | 'dashboard'
  | 'sales'
  | 'invoices'
  | 'purchases'
  | 'products'
  | 'stocktake'
  | 'contacts'
  | 'cash'
  | 'expenses'
  | 'settings'
  | 'reports'

interface Step {
  title: string
  body: string
  action?: { label: string; tab: TabId }
}

const STEPS: Step[] = [
  {
    title: 'به بارآور خوش آمدید',
    body:
      'بارآور حساب‌های فروشگاه را خودکار نگه می‌دارد: هر فروش، خرید و هزینه، سند حسابداری و گردش انبار خودش را می‌سازد. برای شروع، پنج قدم کوتاه را ببینید.',
  },
  {
    title: '۱) کالاها را وارد کنید',
    body:
      'اگر کالاها زیاد است، فایل CSV با ستون‌های sku,name,barcode,sale_price,min_stock,unit بسازید و در صفحهٔ «کالاها و انبار» ایمپورت کنید. برای چند کالا، همان‌جا دستی اضافه کنید.',
    action: { label: 'رفتن به کالاها', tab: 'products' },
  },
  {
    title: '۲) موجودی و خرید را ثبت کنید',
    body:
      'موجودی اولیه را از صفحهٔ کالاها (تعدیل انبار → موجودی اولیه) یا با ثبت فاکتور خرید وارد کنید. بدون موجودی، فروش کالا با خطای «بهای تمام‌شده نامشخص» متوقف می‌شود.',
    action: { label: 'رفتن به خرید', tab: 'purchases' },
  },
  {
    title: '۳) فروش را ثبت کنید',
    body:
      'در صفحهٔ فروش، بارکد را اسکن کنید و Enter بزنید. F2 روی فیلد بارکد تمرکز می‌کند و F9 فاکتور را ثبت می‌کند. فروش نقدی و نسیه هر دو پشتیبانی می‌شوند.',
    action: { label: 'رفتن به فروش', tab: 'sales' },
  },
  {
    title: '۴) پایان روز گزارش بگیرید',
    body:
      'در داشبورد دکمهٔ «تهیه گزارش امروز» خلاصهٔ روز را می‌سازد: تعداد فاکتور، نقدی، نسیه، سود روز و مانده صندوق. قابل چاپ است.',
    action: { label: 'رفتن به داشبورد', tab: 'dashboard' },
  },
  {
    title: '۵) پشتیبان‌گیری را فراموش نکنید',
    body:
      'در تنظیمات، پشتیبان‌گیری خودکار را فعال کنید. نسخهٔ پشتیبان در همان رایانه ذخیره می‌شود و با «بازیابی» قابل برگشت است.',
    action: { label: 'رفتن به تنظیمات', tab: 'settings' },
  },
]

const STORAGE_KEY = 'baravar.onboarding.v1'

export function shouldShowOnboarding(): boolean {
  try {
    return localStorage.getItem(STORAGE_KEY) !== 'done'
  } catch {
    return false
  }
}

export function markOnboardingDone() {
  try {
    localStorage.setItem(STORAGE_KEY, 'done')
  } catch {
    /* ذخیره‌سازی اختیاری است */
  }
}

interface Props {
  onNavigate: (tab: TabId) => void
  onClose: () => void
}

export default function Onboarding({ onNavigate, onClose }: Props) {
  const [step, setStep] = useState(0)
  const s = STEPS[step]
  const last = step === STEPS.length - 1

  function finish() {
    markOnboardingDone()
    onClose()
  }

  function go(tab: TabId) {
    markOnboardingDone()
    onNavigate(tab)
    onClose()
  }

  return (
    <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label="راهنمای شروع">
      <div className="modal">
        <div className="row" style={{ justifyContent: 'space-between' }}>
          <strong>
            راهنمای شروع ({step + 1} از {STEPS.length})
          </strong>
          <button className="ghost" onClick={finish} title="بستن راهنما">
            بستن
          </button>
        </div>

        <h2 style={{ marginTop: 8 }}>{s.title}</h2>
        <p className="muted" style={{ lineHeight: 1.9 }}>
          {s.body}
        </p>

        {s.action && (
          <button className="primary" onClick={() => go(s.action!.tab)}>
            {s.action.label}
          </button>
        )}

        <div className="row" style={{ justifyContent: 'space-between', marginTop: 16 }}>
          <button className="ghost" disabled={step === 0} onClick={() => setStep(step - 1)}>
            قبلی
          </button>
          <div className="row" aria-hidden="true">
            {STEPS.map((_, i) => (
              <span
                key={i}
                style={{
                  width: 8,
                  height: 8,
                  borderRadius: 4,
                  background: i === step ? 'var(--accent, #14b8a6)' : '#d1d5db',
                }}
              />
            ))}
          </div>
          {last ? (
            <button className="primary" onClick={finish}>
              شروع کار
            </button>
          ) : (
            <button className="primary" onClick={() => setStep(step + 1)}>
              بعدی
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
