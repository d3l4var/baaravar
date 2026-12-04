import { useEffect, useState } from 'react'
import { api, rial, type ProductListItem, type StockCardex, type StockRow, type Unit } from '../api'
import { gregorianToJalali } from '../jalali'

export default function Products() {
  const [rows, setRows] = useState<StockRow[]>([])
  const [products, setProducts] = useState<ProductListItem[]>([])
  const [units, setUnits] = useState<Unit[]>([])
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // فرم کالای جدید
  const [sku, setSku] = useState('')
  const [name, setName] = useState('')
  const [unitId, setUnitId] = useState('')
  const [price, setPrice] = useState(0)
  const [barcode, setBarcode] = useState('')
  const [minStock, setMinStock] = useState(0)
  const [costMethod, setCostMethod] = useState('moving_average')
  const [priceDraft, setPriceDraft] = useState<Record<string, number>>({})
  const [cardex, setCardex] = useState<StockCardex | null>(null)
  const [cardexBusy, setCardexBusy] = useState(false)

  async function openCardex(productId: string) {
    setCardexBusy(true)
    try {
      setCardex(await api.cardex(productId))
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setCardexBusy(false)
    }
  }

  function reload() {
    api.stock().then((list) => setRows(Array.isArray(list) ? list : [])).catch((e: Error) => setError(e.message))
    api.productList().then((list) => setProducts(Array.isArray(list) ? list : [])).catch(() => setProducts([]))
  }

  useEffect(() => {
    reload()
    api
      .units()
      .then((list) => {
        setUnits(list)
        if (list.length > 0) setUnitId(list[0].id)
      })
      .catch(() => setUnits([]))
  }, [])

  async function savePrice(p: ProductListItem) {
    const amount = priceDraft[p.id]
    if (amount === undefined || amount < 0) {
      setError('قیمت معتبر وارد کنید')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      await api.setPrice(p.id, { unitRowId: p.baseUnitRowId, priceType: 'sale', amount })
      setMessage(`قیمت «${p.name}» به ${rial(amount)} تغییر کرد`)
      setPriceDraft((prev) => {
        const next = { ...prev }
        delete next[p.id]
        return next
      })
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function createProduct(e: React.FormEvent) {
    e.preventDefault()
    if (!sku.trim() || !name.trim() || !unitId) {
      setError('کد، نام و واحد کالا الزامی است')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      await api.createProduct({
        sku: sku.trim(),
        name: name.trim(),
        baseUnitId: unitId,
        costMethod,
        minStock,
        salePrice: price,
        barcode: barcode.trim() || undefined,
        barcodeType: barcode.trim() ? undefined : undefined,
      })
      setMessage(`کالای «${name.trim()}» ثبت شد`)
      setSku('')
      setName('')
      setPrice(0)
      setBarcode('')
      setMinStock(0)
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <section className="panel">
        <h2>کالای جدید</h2>
        <form onSubmit={createProduct} className="stack">
          <div className="row">
            <input
              placeholder="کد کالا (SKU)"
              value={sku}
              onChange={(e) => setSku(e.target.value)}
            />
            <input
              className="grow"
              placeholder="نام کالا"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <select value={unitId} onChange={(e) => setUnitId(e.target.value)}>
              {units.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.name}
                </option>
              ))}
            </select>
          </div>
          <div className="row">
            <input
              placeholder="بارکد (اختیاری)"
              value={barcode}
              onChange={(e) => setBarcode(e.target.value)}
            />
            <label>
              قیمت فروش:{' '}
              <input
                type="number"
                min={0}
                step={1}
                className="qty"
                value={price}
                onChange={(e) => setPrice(Number(e.target.value))}
              />
            </label>
            <label>
              حداقل موجودی:{' '}
              <input
                type="number"
                min={0}
                className="qty"
                value={minStock}
                onChange={(e) => setMinStock(Number(e.target.value))}
              />
            </label>
            <select value={costMethod} onChange={(e) => setCostMethod(e.target.value)}>
              <option value="moving_average">میانگین موزون متحرک</option>
              <option value="fifo">اولین صادره از اولین وارده (FIFO)</option>
            </select>
            <button className="primary" type="submit" disabled={busy}>
              {busy ? 'در حال ثبت…' : 'ثبت کالا'}
            </button>
          </div>
        </form>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel">
        <h2>موجودی کالاها</h2>
        {rows.length === 0 ? (
          <p className="muted">هنوز کالایی ثبت نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>کد</th>
                <th>نام</th>
                <th>موجودی</th>
                <th>ارزش</th>
                <th>وضعیت</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.productId}>
                  <td>{r.sku}</td>
                  <td>{r.name}</td>
                  <td className={r.quantity < 0 ? 'bad' : undefined}>{r.quantity}</td>
                  <td>{rial(r.value)}</td>
                  <td>
                    {r.belowMin ? (
                      <span className="badge warn">زیر حداقل</span>
                    ) : (
                      <span className="badge ok">عادی</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="panel">
        <h2>فهرست کالاها ({products.length})</h2>
        {products.length === 0 ? (
          <p className="muted">کالایی در فهرست نیست.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>کد</th>
                <th>نام</th>
                <th>واحد</th>
                <th>قیمت فروش</th>
                <th>تغییر قیمت</th>
                <th>روش بهای تمام‌شده</th>
                <th>گردش</th>
              </tr>
            </thead>
            <tbody>
              {products.map((p) => (
                <tr key={p.id}>
                  <td>{p.sku}</td>
                  <td>{p.name}</td>
                  <td>{p.unitName}</td>
                  <td>{p.salePrice > 0 ? rial(p.salePrice) : <span className="muted">—</span>}</td>
                  <td>
                    <input
                      type="number"
                      min={0}
                      step={1}
                      className="qty"
                      placeholder={String(p.salePrice)}
                      value={priceDraft[p.id] ?? ''}
                      onChange={(e) =>
                        setPriceDraft({ ...priceDraft, [p.id]: Number(e.target.value) })
                      }
                    />
                    <button
                      className="ghost"
                      disabled={busy || priceDraft[p.id] === undefined}
                      onClick={() => savePrice(p)}
                    >
                      ثبت
                    </button>
                  </td>
                  <td>{p.costMethod === 'fifo' ? 'FIFO' : 'میانگین موزون'}</td>
                  <td>
                    <button className="ghost" onClick={() => openCardex(p.id)}>
                      گردش کالا
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {cardex && (
        <section className="panel">
          <div className="row">
            <h2 className="grow">
              گردش کالا — {cardex.name} ({cardex.sku})
            </h2>
            <button className="ghost" onClick={() => setCardex(null)}>
              بستن
            </button>
          </div>
          {cardexBusy ? (
            <p className="muted">در حال بارگذاری…</p>
          ) : (
            <>
              <div className="totals">
                <div>
                  مانده ابتدا: <strong>{cardex.openingQty}</strong> {cardex.unit}
                </div>
                <div>
                  ورود: <strong>{cardex.totalIn}</strong>
                </div>
                <div>
                  خروج: <strong>{cardex.totalOut}</strong>
                </div>
                <div>
                  مانده پایان: <strong>{cardex.closingQty}</strong> {cardex.unit}
                </div>
              </div>
              {cardex.lines.length === 0 ? (
                <p className="muted">گردشی در این بازه ثبت نشده است.</p>
              ) : (
                <table>
                  <thead>
                    <tr>
                      <th>تاریخ</th>
                      <th>نوع سند</th>
                      <th>شماره سند</th>
                      <th>محل</th>
                      <th>تغییر</th>
                      <th>مانده</th>
                    </tr>
                  </thead>
                  <tbody>
                    {cardex.lines.map((l, i) => (
                      <tr key={i}>
                        <td title={l.date}>{gregorianToJalali(l.date)}</td>
                        <td>{docTypeLabel(l.documentType)}</td>
                        <td>{l.documentNo || '—'}</td>
                        <td>{l.location}</td>
                        <td>{l.quantity > 0 ? `+${l.quantity}` : l.quantity}</td>
                        <td>{l.runningBalance}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </>
          )}
        </section>
      )}
    </div>
  )
}

function docTypeLabel(t: string): string {
  const map: Record<string, string> = {
    purchase_receipt: 'خرید',
    sale_issue: 'فروش',
    sales_return: 'برگشت فروش',
    purchase_return: 'برگشت خرید',
    adjustment_in: 'تعدیل افزایش',
    adjustment_out: 'تعدیل کاهش',
    opening_balance: 'موجودی اولیه',
    damage: 'ضایعات',
    transfer: 'انتقال',
  }
  return map[t] ?? t
}
