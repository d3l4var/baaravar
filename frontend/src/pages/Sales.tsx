import PageHelp from '../components/PageHelp'
import { useEffect, useRef, useState } from 'react'
import {
  api,
  rial,
  type Contact,
  type ContactBalance,
  type CashAccount,
  type ProductMatch,
  type ProductUnit,
  type SaleItemInput,
  type SaleResult,
} from '../api'
import { todayISO } from '../jalali'
import { useBarcodeScanner } from '../useBarcodeScanner'
import JalaliDateInput from '../components/JalaliDateInput'
import NumberPadInput from '../components/NumberPadInput'

interface CartLine extends SaleItemInput {
  name: string
  unitName: string
  units: ProductUnit[]
}

type PendingSaleSubmission = {
  idempotencyKey: string
  draftId?: string
  payload: {
    customerId?: string
    financialDate: string
    items: SaleItemInput[]
    paidTotal: number
    cashAccountId?: string
    invoiceDiscountTotal?: number
  }
}

const PENDING_SALE_STORAGE_KEY = 'baaravar.pending-sale'

export default function Sales() {
  const [barcode, setBarcode] = useState('')
  const [sugg, setSugg] = useState<ProductMatch[]>([])
  const [suggOpen, setSuggOpen] = useState(false)
  const [cart, setCart] = useState<CartLine[]>([])
  const [invoiceDiscount, setInvoiceDiscount] = useState(0)
  const [selected, setSelected] = useState(-1)
  const [clearConfirm, setClearConfirm] = useState(false)
  // paid=null یعنی «کل مبلغ نقد»؛ عدد صریح یعنی همان مبلغ دریافتی (۰ = نسیه کامل)
  const [paid, setPaid] = useState<number | null>(null)
  const [date, setDate] = useState(todayISO())
  const [message, setMessage] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [lastSale, setLastSale] = useState<SaleResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [cashAccounts, setCashAccounts] = useState<CashAccount[]>([])
  const [cashAccountId, setCashAccountId] = useState('cash-main')
  const [pendingSale, setPendingSale] = useState<PendingSaleSubmission | null>(null)
  const [pendingLoaded, setPendingLoaded] = useState(false)
  const submitLock = useRef(false)
  const finishRef = useRef<() => void>(() => undefined)
  const inputRef = useRef<HTMLInputElement>(null)

  // مالیات از تنظیمات خوانده می‌شود تا جمع نمایشی با سند سرور یکی باشد
  // مشتری برای فروش نسیه/جزئی؛ امکان ثبت سریع با شماره همراه
  const [customers, setCustomers] = useState<Contact[]>([])
  const [customerId, setCustomerId] = useState('')
  const [quickOpen, setQuickOpen] = useState(false)
  const [quickName, setQuickName] = useState('')
  const [quickMobile, setQuickMobile] = useState('')
  const [quickBusy, setQuickBusy] = useState(false)
  const [custBalance, setCustBalance] = useState<ContactBalance | null>(null)

  useEffect(() => {
    api
      .contacts('customer')
      .then((list) => setCustomers(Array.isArray(list) ? list : []))
      .catch(() => setCustomers([]))
  }, [])

  useEffect(() => {
    api
      .cashAccounts()
      .then((rows) => {
        const active = (Array.isArray(rows) ? rows : []).filter((account) => account.isActive)
        setCashAccounts(active)
        setCashAccountId((current) =>
          active.some((account) => account.id === current)
            ? current
            : active.find((account) => account.id === 'cash-main')?.id ?? active[0]?.id ?? '',
        )
      })
      .catch(() => setCashAccounts([]))
  }, [])

  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(PENDING_SALE_STORAGE_KEY)
      if (raw) {
        const saved = JSON.parse(raw) as PendingSaleSubmission
        if (saved?.idempotencyKey && saved?.payload) setPendingSale(saved)
      }
    } catch {
      // Storage can be unavailable in restricted embedded contexts.
    } finally {
      setPendingLoaded(true)
    }
  }, [])

  // مانده قبلی مشتری: با انتخاب مشتری خوانده می‌شود تا امکان تسویه همراه فاکتور باشد
  useEffect(() => {
    if (!customerId) {
      setCustBalance(null)
      return
    }
    api
      .contactBalance(customerId)
      .then(setCustBalance)
      .catch(() => setCustBalance(null))
  }, [customerId])

  async function createQuickCustomer() {
    if (!quickName.trim()) {
      setError('نام مشتری را وارد کنید')
      return
    }
    setQuickBusy(true)
    setError(null)
    try {
      const c = await api.createContact({
        name: quickName.trim(),
        type: 'individual',
        roles: ['customer'],
        mobile: quickMobile.trim() || undefined,
      })
      setCustomers((prev) => [...prev, { ...c, type: 'individual', roles: ['customer'] } as Contact])
      setCustomerId(c.id)
      setQuickOpen(false)
      setQuickName('')
      setQuickMobile('')
      setMessage(`مشتری «${c.name}» ثبت و انتخاب شد`)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setQuickBusy(false)
    }
  }

  const [taxCfg, setTaxCfg] = useState({ enabled: false, rateBP: 0 })
  useEffect(() => {
    api
      .settings()
      .then((list) => {
        const map: Record<string, string> = {}
        for (const s of Array.isArray(list) ? list : []) map[`${s.category}.${s.key}`] = s.value
        setTaxCfg({
          enabled: map['tax.enabled'] === '1',
          rateBP: Number(map['tax.rate_bp'] ?? 0) || 0,
        })
      })
      .catch(() => undefined)
  }, [])

  useEffect(() => {
    if (cart.length === 0 && invoiceDiscount !== 0) {
      setInvoiceDiscount(0)
    }
  }, [cart.length, invoiceDiscount])

  const netTotal = cart.reduce((sum, l) => sum + l.quantity * l.unitPrice - l.lineDiscount, 0)
  // توزیع تخفیف کل فاکتور به نسبت خالص هر قلم (همان الگوریتم سرور:
  // جمع تجمعی با تقسیم صحیح و باقی‌مانده روی آخرین قلم)
  const discountWeights = cart.map((l) => l.quantity * l.unitPrice - l.lineDiscount)
  const weightSum = discountWeights.reduce((sum, weight) => sum + weight, 0)
  let cumulativeWeight = 0
  let previousShare = 0
  const invoiceDiscountShares = discountWeights.map((weight, index) => {
    cumulativeWeight += weight
    const cumulativeShare =
      index === discountWeights.length - 1
        ? Math.min(invoiceDiscount, weightSum)
        : weightSum > 0
          ? Math.floor((Math.min(invoiceDiscount, weightSum) * cumulativeWeight) / weightSum)
          : 0
    const share = cumulativeShare - previousShare
    previousShare = cumulativeShare
    return share
  })
  const taxTotal = taxCfg.enabled
    ? cart.reduce((sum, l, index) => {
        const net = l.quantity * l.unitPrice - l.lineDiscount - (invoiceDiscountShares[index] ?? 0)
        return sum + Math.trunc((net * taxCfg.rateBP) / 10000)
      }, 0)
    : 0
  const total = netTotal - invoiceDiscount + taxTotal

  async function scan(e: React.FormEvent) {
    e.preventDefault()
    await addByCode(barcode.trim())
  }

  // اسکن بارکد بدون فوکوس روی فیلد (بارکدخوان‌ها Enter می‌فرستند)
  useBarcodeScanner((code) => {
    void addByCode(code)
  })

  // پیشنهاد زنده: با تایپ نام/کد/بارکد، کالاهای مشابه پیشنهاد می‌شوند
  useEffect(() => {
    const q = barcode.trim()
    if (q.length < 2) {
      setSugg([])
      return
    }
    const t = setTimeout(() => {
      api
        .searchProducts(q)
        .then((list) => {
          setSugg(Array.isArray(list) ? list : [])
          setSuggOpen(true)
        })
        .catch(() => setSugg([]))
    }, 220)
    return () => clearTimeout(t)
  }, [barcode])

  async function addByCode(code: string) {
    if (!code) return
    try {
      let m: ProductMatch
      try {
        m = await api.lookup(code)
      } catch {
        // جست‌وجوی متنی فقط پیشنهاد می‌دهد؛ انتخاب خودکار اولین نتیجه برای فروش ایمن نیست.
        const list = await api.searchProducts(code)
        if (!Array.isArray(list) || list.length === 0) {
          throw new Error('کالایی با این بارکد یا نام یافت نشد')
        }
        setBarcode(code)
        setSugg(list)
        setSuggOpen(true)
        setError(null)
        setMessage('تطبیق دقیق پیدا نشد؛ برای افزودن کالا یکی از پیشنهادها را انتخاب کنید.')
        return
      }
      await addByMatch(m)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  async function addByMatch(m: ProductMatch) {
    try {
      if (!m.hasPrice) {
        setError(`برای «${m.name}» قیمت فروش ثبت نشده است`)
        return
      }
      // واحدهای کالا برای انتخاب در سطر (واحد پایه پیش‌فرض است)
      const units = await api.productUnits(m.productId).catch(() => [] as ProductUnit[])
      const base = units.find((u) => u.id === m.productUnitRowId) ?? units.find((u) => u.isBase)
      setCart((prev) => {
        const existing = prev.findIndex((l) => l.productId === m.productId)
        if (existing >= 0) {
          const next = [...prev]
          next[existing] = { ...next[existing], quantity: next[existing].quantity + 1 }
          return next
        }
        return [
          ...prev,
          {
            productId: m.productId,
            unitRowId: base?.id ?? m.productUnitRowId,
            name: m.name,
            unitName: base?.unitName ?? m.unitName,
            units,
            quantity: 1,
            unitPrice: m.salePrice,
            lineDiscount: 0,
          },
        ]
      })
      setError(null)
      setBarcode('')
      setSugg([])
      setSuggOpen(false)
      inputRef.current?.focus()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  async function savePrice(l: CartLine) {
    if (l.unitPrice <= 0) return
    try {
      await api.setPrice(l.productId, {
        unitRowId: l.unitRowId,
        priceType: 'sale',
        amount: l.unitPrice,
      })
      setMessage(`قیمت «${l.name}» به ${rial(l.unitPrice)} به‌روز شد`)
    } catch (e) {
      setError((e as Error).message)
    }
  }

  function setPrice(productId: string, price: number) {
    setCart((prev) =>
      prev.map((l) => (l.productId === productId ? { ...l, unitPrice: price } : l)),
    )
  }

  function setQty(productId: string, quantity: number) {
    setCart((prev) =>
      prev
        .map((l) => (l.productId === productId ? { ...l, quantity } : l))
        .filter((l) => l.quantity > 0),
    )
  }

  // تغییر واحد سطر: قیمت پیش‌فرض همان واحد انتخاب می‌شود (اگر ثبت شده باشد)
  function setUnit(productId: string, unitRowId: string) {
    setCart((prev) =>
      prev.map((l) => {
        if (l.productId !== productId) return l
        const u = l.units.find((x) => x.id === unitRowId)
        return {
          ...l,
          unitRowId,
          unitName: u?.unitName ?? l.unitName,
          unitPrice: u && u.sellPrice > 0 ? u.sellPrice : l.unitPrice,
        }
      }),
    )
  }

  function remove(productId: string) {
    if (pendingSale) return
    setCart((prev) => prev.filter((l) => l.productId !== productId))
  }

  function clearCart() {
    setCart([])
    setSelected(-1)
    setPaid(null)
    setClearConfirm(false)
    setMessage('سبد فروش پاک شد')
  }

  function adjustQty(index: number, delta: number) {
    if (pendingSale) return
    setCart((prev) =>
      prev.map((l, i) =>
        i === index ? { ...l, quantity: Math.max(1, l.quantity + delta) } : l,
      ),
    )
  }

  // میان‌برهای صندوق: F2 اسکن، F9 ثبت، Esc بستن حالت‌های فرعی، +/- مقدار، Delete حذف
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement | null
      const inField =
        !!el && ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)

      if (e.key === 'F2') {
        e.preventDefault()
        inputRef.current?.focus()
        inputRef.current?.select()
        return
      }
      if (e.key === 'F9' || (e.ctrlKey && e.key === 'Enter')) {
        e.preventDefault()
        finishRef.current()
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        if (inField) (el as HTMLInputElement).blur()
        setSuggOpen(false)
        setQuickOpen(false)
        setClearConfirm(false)
        return
      }
      if (inField) return
      const idx = selected >= 0 ? selected : cart.length - 1
      if (idx < 0) return
      if (e.key === '+' || e.key === '=') {
        e.preventDefault()
        adjustQty(idx, 1)
      } else if (e.key === '-') {
        e.preventDefault()
        adjustQty(idx, -1)
      } else if (e.key === 'Delete') {
        e.preventDefault()
        setCart((prev) => prev.filter((_, i) => i !== idx))
        setSelected(-1)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [cart, selected])

  // بدهی قبلی مشتری (طلب فروشگاه) که با همین دریافت قابل تسویه است
  const priorDebt = Math.max(custBalance?.net ?? 0, 0)
  // سقف دریافتی: مبلغ فاکتور + بدهی قبلی (برای تسویه هم‌زمان)
  const maxPaid = total + (customerId ? priorDebt : 0)
  // مبلغ دریافتی مؤثر: اگر کاربر مقداری وارد نکرده باشد، کل مبلغ نقد فرض می‌شود.
  const effectivePaid = paid === null ? total : Math.min(paid, maxPaid)
  const priorSettle = Math.max(effectivePaid - total, 0)

  async function finish() {
    if (submitLock.current) return
    if (!pendingLoaded) {
      setError('در حال بازیابی وضعیت ثبت قبلی هستیم؛ یک لحظه صبر کنید')
      return
    }
    if (cart.length === 0 && !pendingSale) return
    submitLock.current = true
    setBusy(true)
    setError(null)
    setMessage(null)
    let submission = pendingSale
    try {
      if (!submission) {
        if (!customerId && effectivePaid < total) {
          setError('برای فروش نسیه، انتخاب یا ثبت مشتری الزامی است')
          setQuickOpen(true)
          return
        }
        if (effectivePaid > 0 && !cashAccountId) {
          setError('برای ثبت دریافت، ابتدا یک صندوق یا حساب بانکی فعال انتخاب کنید')
          return
        }
        const payload = {
          customerId: customerId || undefined,
          financialDate: date,
          items: cart.map(({ productId, unitRowId, quantity, unitPrice, lineDiscount }) => ({
            productId,
            unitRowId,
            quantity,
            unitPrice,
            lineDiscount,
          })),
          paidTotal: effectivePaid,
          cashAccountId: effectivePaid > 0 ? cashAccountId : undefined,
          invoiceDiscountTotal: invoiceDiscount,
        }
        submission = {
          idempotencyKey: window.crypto.randomUUID(),
          payload,
        }
        setPendingSale(submission)
        window.localStorage.setItem(PENDING_SALE_STORAGE_KEY, JSON.stringify(submission))
      }

      let draftId = submission.draftId
      if (!draftId) {
        const draft = await api.createSaleDraft({
          ...submission.payload,
          idempotencyKey: submission.idempotencyKey,
        })
        draftId = draft.saleId
        submission = { ...submission, draftId }
        setPendingSale(submission)
        window.localStorage.setItem(PENDING_SALE_STORAGE_KEY, JSON.stringify(submission))
      }

      const result = await api.postSale(draftId)
      setLastSale(result)
      setCart([])
      setInvoiceDiscount(0)
      setPaid(null)
      setPendingSale(null)
      window.localStorage.removeItem(PENDING_SALE_STORAGE_KEY)
      const completedCustomerId = submission.payload.customerId
      if (completedCustomerId) {
        api.contactBalance(completedCustomerId).then(setCustBalance).catch(() => undefined)
      }
      setMessage(`فاکتور ${result.documentNo} ثبت شد — ${rial(result.total)}`)
    } catch (err) {
      setPendingSale(submission)
      if (submission) {
        try {
          window.localStorage.setItem(PENDING_SALE_STORAGE_KEY, JSON.stringify(submission))
        } catch {
          // Server-side idempotency still protects retries within this session.
        }
      }
      setError(
        submission?.draftId
          ? 'پاسخ ثبت فروش نامشخص است؛ پیش‌نویس قبلی حفظ شد. برای تکمیل همان فروش دوباره F9 را بزنید.'
          : 'پاسخ ایجاد پیش‌نویس نامشخص است؛ سبد را تغییر ندهید و با F9 همان درخواست را بازیابی کنید.',
      )
    } finally {
      submitLock.current = false
      setBusy(false)
    }
  }
  finishRef.current = () => {
    void finish()
  }

  return (
    <div className="stack sales-page">
      <PageHelp
        title="فروش"
        can={[
          "بارکد را اسکن یا نام/کد کالا را جست‌وجو کنید و از پیشنهادها کالا را به سبد اضافه کنید.",
          "مشتری را انتخاب یا ثبت کنید، دریافت نقدی/نسیه، تخفیف سطر و تخفیف کل فاکتور را وارد کنید.",
          "با F9 یا دکمهٔ ثبت فاکتور، فروش را قطعی کنید؛ پیش‌نویس و بازیابی ثبت نامشخص پشتیبانی می‌شود.",
          "بدهی قبلی مشتری را با افزایش مبلغ دریافتی همان‌جا تسویه کنید.",
        ]}
        affectedBy={[
          "کالاها و انبار: بدون موجودی یا بهای تمام‌شده، فروش کالا متوقف می‌شود.",
          "طرف حساب‌ها: مانده و بدهی مشتری برای فروش نسیه و تسویه لازم است.",
          "تنظیمات: نرخ مالیات و واحد نمایش ریال/تومان بر جمع نمایشی اثر دارد.",
          "صندوق و بانک: حساب مقصد دریافت باید فعال باشد.",
        ]}
        affects={[
          "فروش قطعی، موجودی و بهای تمام‌شدهٔ انبار را کم و درآمد و دریافتنی/صندوق را زیاد می‌کند.",
          "در داشبورد، گزارش‌ها (سود و زیان، فروش روزانه، Z-Report) و ترازنامه منعکس می‌شود.",
          "در فاکتورها قابل مشاهده، چاپ و برگشت است و در صندوق و بانک به‌عنوان دریافت قابل تخصیص است.",
        ]}
        note="جمع سبد شامل مالیات است؛ مبلغ نمایش‌داده‌شده همان مبلغ سند است."
      />
      {pendingSale && (
        <section className="panel pos-pending">
          <strong>یک فروش در وضعیت نامشخص باقی مانده است.</strong>
          <p className="muted">برای جلوگیری از فاکتور و کاهش موجودی تکراری، همان درخواست ذخیره‌شده را تکمیل کنید؛ درخواست جدید نسازید.</p>
          <button className="primary" disabled={busy || !pendingLoaded} onClick={finish}>
            {busy ? 'در حال بازیابی…' : 'بازیابی و تکمیل فروش قبلی'}
          </button>
        </section>
      )}
      <section className="panel pos-scan-panel">
        <h2>فروش سریع (بارکدخوان)</h2>
        <form onSubmit={scan} className="row">
          <input
            ref={inputRef}
            disabled={busy || pendingSale !== null || !pendingLoaded}
            autoFocus
            className="grow"
            placeholder="بارکد را اسکن کنید یا نام/کد کالا را بنویسید"
            value={barcode}
            onChange={(e) => setBarcode(e.target.value)}
            onFocus={() => setSuggOpen(sugg.length > 0)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                setSuggOpen(false)
                setBarcode('')
              }
            }}
          />
          <button type="submit" className="primary" disabled={busy || pendingSale !== null || !pendingLoaded}>افزودن</button>
        </form>
        {suggOpen && sugg.length > 0 && (
          <div className="suggest-inline" role="listbox" aria-label="پیشنهاد کالا">
            {sugg.map((m) => (
              <button
                key={m.productId}
                type="button"
                className="suggest-item"
                onClick={() => {
                  void addByMatch(m)
                }}
              >
                <span className="suggest-name">{m.name}</span>
                <span className="muted">
                  {m.sku} · {m.unitName} · {m.hasPrice ? rial(m.salePrice) : 'بدون قیمت'}
                </span>
              </button>
            ))}
          </div>
        )}
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel pos-basket-panel">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2>اقلام فاکتور</h2>
          {cart.length > 0 && (
            clearConfirm ? (
              <div className="row">
                <span className="warn">پاک‌کردن همهٔ اقلام؟</span>
                <button type="button" className="ghost" onClick={() => setClearConfirm(false)}>
                  انصراف
                </button>
                <button type="button" className="primary" onClick={clearCart}>
                  تأیید پاک‌سازی
                </button>
              </div>
            ) : (
              <button type="button" className="ghost" onClick={() => setClearConfirm(true)}>
                پاک کردن سبد
              </button>
            )
          )}
        </div>
        {cart.length === 0 ? (
          <p className="muted">فاکتور خالی است.</p>
        ) : (
          <>
            <table>
              <thead>
                <tr>
                  <th>کالا</th>
                  <th>مقدار</th>
                  <th>قیمت واحد</th>
                  <th>جمع</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {cart.map((l) => (
                  <tr
                    key={l.productId}
                    className={selected === cart.indexOf(l) ? 'selected' : undefined}
                    onClick={() => setSelected(cart.indexOf(l))}
                  >
                    <td>{l.name}</td>
                    <td>
                      <input
                        type="number"
                        min={1}
                        className="qty"
                        value={l.quantity}
                        onChange={(e) => setQty(l.productId, Number(e.target.value))}
                      />
                      {l.units.length > 1 ? (
                        <select
                          value={l.unitRowId ?? ''}
                          onChange={(e) => setUnit(l.productId, e.target.value)}
                        >
                          {l.units.map((u) => (
                            <option key={u.id} value={u.id}>
                              {u.unitName}
                            </option>
                          ))}
                        </select>
                      ) : (
                        <span className="muted"> {l.unitName}</span>
                      )}
                    </td>
                    <td>
                      <div className="price-cell">
                        <NumberPadInput
                          value={l.unitPrice}
                          onChange={(v) => setPrice(l.productId, v)}
                          max={999999999999}
                          placeholder="100,000,000 ریال"
                          hideToggle
                        />
                        <button
                          className="ghost price-save-btn"
                          title="ثبت این مبلغ به‌عنوان قیمت فروش کالا"
                          onClick={() => savePrice(l)}
                        >
                          ثبت قیمت
                        </button>
                      </div>
                    </td>
                    <td>{rial(l.quantity * l.unitPrice - l.lineDiscount)}</td>
                    <td>
                      <button className="ghost" onClick={() => remove(l.productId)}>
                        حذف
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>

            <div className="totals pos-settlement">
              <div className="settlement-card settlement-summary">
                <div className="settlement-row">
                  <span>مبلغ کالا پس از تخفیف سطری</span>
                  <strong>{rial(netTotal)}</strong>
                </div>
                <div className="settlement-row settlement-input-row">
                  <NumberPadInput
                    label="تخفیف کل فاکتور (ریال)"
                    value={invoiceDiscount}
                    onChange={setInvoiceDiscount}
                    max={netTotal}
                    placeholder="100,000,000 ریال"
                  />
                </div>
                <div className="settlement-row">
                  <span>مبلغ کالا پس از تخفیف کل</span>
                  <strong>{rial(netTotal - invoiceDiscount)}</strong>
                </div>
                {taxTotal > 0 && (
                  <div className="settlement-row" title={`نرخ ${(taxCfg.rateBP / 100).toFixed(2)}٪`}>
                    <span>مالیات ({(taxCfg.rateBP / 100).toFixed(2)}٪)</span>
                    <strong>{rial(taxTotal)}</strong>
                  </div>
                )}
                <div className="settlement-row pos-grand-total">
                  <span>مبلغ کل</span>
                  <strong>{rial(total)}</strong>
                </div>
              </div>

              <div className="settlement-card settlement-payment">
                <h3>دریافت وجه</h3>
                <div className="settlement-fields">
                  <NumberPadInput
                    label="دریافتی (ریال)"
                    value={effectivePaid}
                    onChange={setPaid}
                    max={maxPaid}
                    placeholder="100,000,000 ریال"
                  />
                  {effectivePaid > 0 && (
                    <label className="settlement-field">
                      <span>حساب دریافت:</span>
                      <select
                        value={cashAccountId}
                        onChange={(e) => setCashAccountId(e.target.value)}
                        disabled={busy || pendingSale !== null || !pendingLoaded}
                      >
                        {cashAccounts.map((account) => (
                          <option key={account.id} value={account.id}>
                            {account.name} — {account.type === 'cash' ? 'نقدی' : account.type === 'pos' ? 'کارت‌خوان' : 'بانکی'}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  <div className="muted pos-credit-balance">
                    مانده (نسیه): {rial(Math.max(total - effectivePaid, 0))}
                    {paid === null && ' — پیش‌فرض: نقدی کامل'}
                  </div>
                  {customerId && priorDebt > 0 && (
                    <div className="muted settlement-note" title="طلب فروشگاه از این مشتری پیش از این فاکتور">
                      بدهی قبلی مشتری: <strong>{rial(priorDebt)}</strong>
                    </div>
                  )}
                  {priorSettle > 0 && (
                    <div className="muted settlement-note" title="بخشی از دریافتی که صرف تسویه بدهی قبلی می‌شود">
                      تسویه بدهی قبلی: <strong>{rial(priorSettle)}</strong>
                    </div>
                  )}
                </div>
              </div>

              <div className="settlement-card settlement-customer">
                <h3>مشتری</h3>
                <div className="settlement-customer-row">
                  <label className="settlement-field">
                    <span>مشتری:</span>
                    <select value={customerId} onChange={(e) => setCustomerId(e.target.value)}>
                      <option value="">— بدون مشتری (فقط نقدی) —</option>
                      {customers.map((c) => (
                        <option key={c.id} value={c.id}>
                          {c.name}
                          {c.mobile ? ` — ${c.mobile}` : ''}
                        </option>
                      ))}
                    </select>
                  </label>
                  <button
                    type="button"
                    className="ghost"
                    title="ثبت سریع مشتری با نام و شماره همراه"
                    onClick={() => setQuickOpen((v) => !v)}
                  >
                    مشتری جدید
                  </button>
                </div>
                {quickOpen && (
                  <div className="quick-customer">
                    <input
                      placeholder="نام مشتری"
                      value={quickName}
                      onChange={(e) => setQuickName(e.target.value)}
                    />
                    <input
                      placeholder="شماره همراه"
                      inputMode="tel"
                      value={quickMobile}
                      onChange={(e) => setQuickMobile(e.target.value)}
                    />
                    <button
                      type="button"
                      className="primary"
                      disabled={quickBusy}
                      onClick={() => void createQuickCustomer()}
                    >
                      {quickBusy ? 'در حال ثبت…' : 'ثبت و انتخاب'}
                    </button>
                  </div>
                )}
              </div>

              <div className="settlement-card settlement-actions">
                <JalaliDateInput value={date} onChange={setDate} />
                <button
                  title="فاکتور را قطعی ثبت می‌کند (میان‌بر F9)"
                  className="primary"
                  disabled={busy || quickBusy || !pendingLoaded}
                  onClick={finish}
                >
                  {busy ? 'در حال ثبت…' : pendingSale ? 'تکمیل همان فاکتور (F9)' : 'ثبت فاکتور'}
                </button>
              </div>
            </div>
          </>
        )}
      </section>

      {lastSale && (
        <section className="panel pos-last-sale">
          <h2>آخرین فاکتور</h2>
          <p>
            شماره {lastSale.documentNo} — مبلغ {rial(lastSale.total)} — بهای تمام‌شده{' '}
            {rial(lastSale.cost)}
            {lastSale.provisional && <span className="warn"> (ارزش‌گذاری موقت)</span>}
          </p>
        </section>
      )}
    </div>
  )
}
