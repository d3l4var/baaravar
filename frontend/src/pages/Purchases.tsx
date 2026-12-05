import { useEffect, useRef, useState } from 'react'
import {
  api,
  rial,
  type Contact,
  type ProductMatch,
  type ProductUnit,
  type PurchaseResult,
  type SaleItemInput,
} from '../api'
import { todayISO } from '../jalali'
import { useBarcodeScanner } from '../useBarcodeScanner'
import JalaliDateInput from '../components/JalaliDateInput'

interface CartLine extends SaleItemInput {
  name: string
  unitName: string
  units: ProductUnit[]
}



export default function Purchases() {
  const [suppliers, setSuppliers] = useState<Contact[]>([])
  const [supplierId, setSupplierId] = useState('')
  const [barcode, setBarcode] = useState('')
  const [sugg, setSugg] = useState<ProductMatch[]>([])
  const [suggOpen, setSuggOpen] = useState(false)
  const [cart, setCart] = useState<CartLine[]>([])
  const [paid, setPaid] = useState(0)
  const [landedCost, setLandedCost] = useState(0)
  const [date, setDate] = useState(todayISO())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [last, setLast] = useState<PurchaseResult | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    api
      .contacts('supplier')
      .then((list) => {
        setSuppliers(list)
        if (list.length > 0) setSupplierId(list[0].id)
      })
      .catch((e: Error) => setError(e.message))
  }, [])

  const goodsTotal = cart.reduce((sum, l) => sum + l.quantity * l.unitPrice - l.lineDiscount, 0)
  // هزینه جانبی (حمل/بیمه) به جمع فاکتور اضافه می‌شود و در بهای تمام‌شده سرشکن می‌گردد
  const total = goodsTotal + Math.max(landedCost, 0)

  async function scan(e: React.FormEvent) {
    e.preventDefault()
    await addByCode(barcode.trim())
  }

  // اسکن بارکد بدون فوکوس روی فیلد
  useBarcodeScanner((code) => {
    void addByCode(code)
  })

  // پیشنهاد زنده: جست‌وجو با نام/کد/بارکد در همان ورودی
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
        const list = sugg.length > 0 ? sugg : await api.searchProducts(code)
        if (!list || list.length === 0) throw new Error('کالایی با این بارکد یا نام یافت نشد')
        m = list[0]
      }
      await addByMatch(m)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  async function addByMatch(m: ProductMatch) {
    try {
      const units = await api.productUnits(m.productId).catch(() => [] as ProductUnit[])
      const base = units.find((u) => u.id === m.productUnitRowId) ?? units.find((u) => u.isBase)
      setCart((prev) => {
        const idx = prev.findIndex((l) => l.productId === m.productId)
        if (idx >= 0) {
          const next = [...prev]
          next[idx] = { ...next[idx], quantity: next[idx].quantity + 1 }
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
            // قیمت خرید از قیمت فروش کالا استنباط نمی‌شود؛ کاربر آن را ویرایش می‌کند
            unitPrice: 0,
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

  function setUnit(productId: string, unitRowId: string) {
    setCart((prev) =>
      prev.map((l) => {
        if (l.productId !== productId) return l
        const u = l.units.find((x) => x.id === unitRowId)
        return { ...l, unitRowId, unitName: u?.unitName ?? l.unitName }
      }),
    )
  }

  function setPrice(productId: string, unitPrice: number) {
    setCart((prev) => prev.map((l) => (l.productId === productId ? { ...l, unitPrice } : l)))
  }

  function remove(productId: string) {
    setCart((prev) => prev.filter((l) => l.productId !== productId))
  }

  function setQty(productId: string, quantity: number) {
    setCart((prev) =>
      prev
        .map((l) => (l.productId === productId ? { ...l, quantity } : l))
        .filter((l) => l.quantity > 0),
    )
  }

  async function finish() {
    if (cart.length === 0 || !supplierId) return
    if (cart.some((l) => l.unitPrice <= 0)) {
      setError('قیمت خرید همه اقلام باید بزرگ‌تر از صفر باشد')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    let draftId: string | null = null
    try {
      const draft = await api.createPurchaseDraft({
        supplierId,
        financialDate: date,
        items: cart.map(({ productId, unitRowId, quantity, unitPrice, lineDiscount }) => ({
          productId,
          unitRowId,
          quantity,
          unitPrice,
          lineDiscount,
        })),
        landedCost: landedCost > 0 ? landedCost : 0,
        paidTotal: paid > 0 ? Math.min(paid, total) : 0,
      })
      draftId = draft.purchaseId
      const result = await api.postPurchase(draft.purchaseId)
      setLast(result)
      setCart([])
      setPaid(0)
      setMessage(`فاکتور خرید ${result.documentNo} ثبت شد — ${rial(result.total)}`)
    } catch (err) {
      setError((err as Error).message)
      if (draftId) {
        try {
          await api.deletePurchaseDraft(draftId)
        } catch {
          /* پاک‌سازی بهترین‌تلاش */
        }
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <section className="panel">
        <h2>ثبت فاکتور خرید</h2>
        <div className="row">
          <label>
            تأمین‌کننده:{' '}
            <select value={supplierId} onChange={(e) => setSupplierId(e.target.value)}>
              {suppliers.length === 0 && <option value="">— تأمین‌کننده‌ای ثبت نشده —</option>}
              {suppliers.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
          </label>
        </div>
        <form onSubmit={scan} className="row" style={{ marginTop: 10, position: 'relative' }}>
          <input
            ref={inputRef}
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
          <button type="submit">افزودن</button>
          {suggOpen && sugg.length > 0 && (
            <ul className="suggest" role="listbox">
              {sugg.map((m) => (
                <li key={m.productId}>
                  <button type="button" onClick={() => void addByMatch(m)}>
                    <span className="suggest-name">{m.name}</span>
                    <span className="muted">
                      {m.sku} · {m.unitName}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </form>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel">
        <h2>اقلام خرید</h2>
        {cart.length === 0 ? (
          <p className="muted">فاکتور خالی است.</p>
        ) : (
          <>
            <table>
              <thead>
                <tr>
                  <th>کالا</th>
                  <th>مقدار</th>
                  <th>قیمت خرید</th>
                  <th>جمع</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {cart.map((l) => (
                  <tr key={l.productId}>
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
                      <input
                        type="number"
                        min={0}
                        step={1}
                        className="qty"
                        value={l.unitPrice}
                        onChange={(e) => setPrice(l.productId, Number(e.target.value))}
                      />
                    </td>
                    <td>{rial(l.quantity * l.unitPrice - l.lineDiscount)}</td>
                    <td>
                      <button
                        className="ghost"
                        title="حذف این قلم از فاکتور پیش‌نویس"
                        onClick={() => remove(l.productId)}
                      >
                        حذف
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>

            <div className="totals">
              <div>
                مبلغ کل: <strong>{rial(total)}</strong>
              </div>
              <JalaliDateInput value={date} onChange={setDate} />
              <label>
                پرداختی نقدی:{' '}
                <input
                  type="number"
                  min={0}
                  max={total}
                  className="qty"
                  value={paid}
                  onChange={(e) => setPaid(Number(e.target.value))}
                />
              </label>
              <label>
                هزینه جانبی (حمل/بیمه):{' '}
                <input
                  type="number"
                  min={0}
                  step={1}
                  className="qty"
                  value={landedCost}
                  onChange={(e) => setLandedCost(Number(e.target.value))}
                />
              </label>
              <div className="muted">بدهی (نسیه): {rial(Math.max(total - paid, 0))}</div>
              <button title="فاکتور خرید را قطعی می‌کند: انبار، بدهی تأمین‌کننده و سند حسابداری" className="primary" disabled={busy} onClick={finish}>
                {busy ? 'در حال ثبت…' : 'ثبت خرید'}
              </button>
            </div>
          </>
        )}
      </section>

      {last && (
        <section className="panel">
          <h2>آخرین خرید</h2>
          <p>
            شماره {last.documentNo} — مبلغ {rial(last.total)}
            {last.costAdjustment !== 0 && (
              <span className="warn"> — تعدیل بهای تمام‌شده: {rial(last.costAdjustment)}</span>
            )}
          </p>
        </section>
      )}
    </div>
  )
}
