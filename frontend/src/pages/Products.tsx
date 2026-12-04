import { useEffect, useState } from 'react'
import { api, rial, type ProductListItem, type StockRow, type Unit } from '../api'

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
                step={1000}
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
                      step={1000}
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
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  )
}
