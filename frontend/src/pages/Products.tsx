import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type Category,
  type Contact,
  type ProductListItem,
  type StockAdjustment,
  type StockCardex,
  type StockRow,
  type Unit,
  type ImportResult,
} from '../api'
import { gregorianToJalali, todayISO } from '../jalali'
import JalaliDateInput from '../components/JalaliDateInput'

export default function Products() {
  const [rows, setRows] = useState<StockRow[]>([])
  const [products, setProducts] = useState<ProductListItem[]>([])
  const [units, setUnits] = useState<Unit[]>([])
  const [error, setError] = useState<string | null>(null)
  const [importResult, setImportResult] = useState<ImportResult | null>(null)
  const [importBusy, setImportBusy] = useState(false)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // فرم کالای جدید
  const [sku, setSku] = useState('')
  const [name, setName] = useState('')
  const [unitId, setUnitId] = useState('')
  const [price, setPrice] = useState(0)
  const [barcode, setBarcode] = useState('')
  const [barcodeType, setBarcodeType] = useState('internal')
  const [minStock, setMinStock] = useState(0)
  const [costMethod, setCostMethod] = useState('moving_average')
  const [priceDraft, setPriceDraft] = useState<Record<string, number>>({})
  const [cardex, setCardex] = useState<StockCardex | null>(null)
  const [adjKind, setAdjKind] = useState('opening')
  const [adjProduct, setAdjProduct] = useState('')
  const [adjQty, setAdjQty] = useState(0)
  const [adjCost, setAdjCost] = useState(0)
  const [adjReason, setAdjReason] = useState('')
  const [adjustments, setAdjustments] = useState<StockAdjustment[]>([])
  const [categories, setCategories] = useState<Category[]>([])
  const [suppliers, setSuppliers] = useState<Contact[]>([])
  const [supplierId, setSupplierId] = useState('')
  const [categoryId, setCategoryId] = useState('')
  const [adjDate, setAdjDate] = useState(todayISO())
  const [filterCategory, setFilterCategory] = useState('')
  const [newCatCode, setNewCatCode] = useState('')
  const [newCatName, setNewCatName] = useState('')
  const [cardexBusy, setCardexBusy] = useState(false)

  function reloadCategories() {
    api
      .categories()
      .then((list) => setCategories(Array.isArray(list) ? list : []))
      .catch(() => setCategories([]))
  }

  function reloadAdjustments() {
    api
      .stockAdjustments()
      .then((list) => setAdjustments(Array.isArray(list) ? list : []))
      .catch(() => setAdjustments([]))
  }

  async function submitAdjustment(e: React.FormEvent) {
    e.preventDefault()
    if (!adjProduct || adjQty <= 0) {
      setError('کالا و مقدار مثبت الزامی است')
      return
    }
    if ((adjKind === 'opening' || adjKind === 'in') && adjCost <= 0) {
      setError('برای ورود موجودی، بهای واحد الزامی است')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      const res = await api.createStockAdjustment({
        kind: adjKind,
        productId: adjProduct,
        quantity: adjQty,
        unitCost: adjKind === 'opening' || adjKind === 'in' ? adjCost : undefined,
        financialDate: adjDate,
        reason: adjReason || undefined,
      })
      setMessage(`تعدیل انبار ثبت شد — مقدار ${res.quantity}، ارزش ${rial(res.value)}`)
      setAdjQty(0)
      setAdjCost(0)
      setAdjReason('')
      reloadAdjustments()
      api.stock().then((list) => setRows(Array.isArray(list) ? list : [])).catch(() => undefined)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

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
    api
      .productList()
      .then((list) => setProducts(Array.isArray(list) ? list : []))
      .catch(() => setProducts([]))
    reloadAdjustments()
    reloadCategories()
    api
      .contacts('supplier')
      .then((list) => setSuppliers(Array.isArray(list) ? list : []))
      .catch(() => setSuppliers([]))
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
        barcodeType: barcode.trim() ? barcodeType : undefined,
        categoryId: categoryId || undefined,
        defaultSupplierId: supplierId || undefined,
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

  async function importCSV(file: File) {
    setImportBusy(true)
    setError(null)
    setImportResult(null)
    try {
      const text = await file.text()
      const res = await api.importProducts(text)
      setImportResult(res)
      reload()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setImportBusy(false)
    }
  }

  return (
    <div className="stack">
      <section className="panel">
        <h2>ایمپورت دسته‌ای از CSV</h2>
        <p className="muted">
          ستون‌ها: <code>sku,name,barcode,sale_price,min_stock,unit</code> — سطر
          سربرگ اختیاری است. SKU تکراری نادیده گرفته می‌شود.
        </p>
        <div className="row">
          <input
            type="file"
            accept=".csv,text/csv"
            disabled={importBusy}
            onChange={(e) => {
              const f = e.target.files?.[0]
              if (f) importCSV(f)
              e.target.value = ''
            }}
          />
          {importBusy && <span className="muted">در حال ایمپورت…</span>}
        </div>
        {importResult && (
          <div className="alert ok">
            ساخته‌شده: {importResult.created} — رد‌شده (تکراری): {importResult.skipped}
            {importResult.errors.length > 0 && (
              <ul>
                {importResult.errors.slice(0, 20).map((er) => (
                  <li key={`${er.line}-${er.message}`}>
                    سطر {er.line}: {er.message}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </section>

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
            <select value={categoryId} onChange={(e) => setCategoryId(e.target.value)}>
              <option value="">بدون دسته</option>
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
            <select value={supplierId} onChange={(e) => setSupplierId(e.target.value)}>
              <option value="">تأمین‌کننده پیش‌فرض…</option>
              {suppliers.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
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
            <select value={barcodeType} onChange={(e) => setBarcodeType(e.target.value)}>
              <option value="internal">بارکد داخلی</option>
              <option value="ean13">EAN-13</option>
              <option value="ean8">EAN-8</option>
              <option value="upc">UPC</option>
              <option value="code128">Code 128</option>
            </select>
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
            <button title="کالای جدید را با واحد پایه و قیمت فروش ثبت می‌کند" className="primary" type="submit" disabled={busy}>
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
        <h2>موجودی اولیه و تعدیل انبار</h2>
        <form onSubmit={submitAdjustment} className="stack">
          <div className="row">
            <label>
              نوع:{' '}
              <select value={adjKind} onChange={(e) => setAdjKind(e.target.value)}>
                <option value="opening">موجودی اولیه</option>
                <option value="in">اضافه‌شمارش</option>
                <option value="out">کسری شمارش</option>
                <option value="damage">ضایعات</option>
              </select>
            </label>
            <label>
              کالا:{' '}
              <select value={adjProduct} onChange={(e) => setAdjProduct(e.target.value)}>
                <option value="">— انتخاب کنید —</option>
                {products.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.sku} — {p.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              مقدار:{' '}
              <input
                type="number"
                min={1}
                step={1}
                className="qty"
                value={adjQty}
                onChange={(e) => setAdjQty(Number(e.target.value))}
              />
            </label>
            <JalaliDateInput value={adjDate} onChange={setAdjDate} />
            {(adjKind === 'opening' || adjKind === 'in') && (
              <label>
                بهای واحد (ریال):{' '}
                <input
                  type="number"
                  min={1}
                  step={1}
                  className="qty"
                  value={adjCost}
                  onChange={(e) => setAdjCost(Number(e.target.value))}
                />
              </label>
            )}
          </div>
          <div className="row">
            <input
              className="grow"
              placeholder="دلیل (اختیاری)"
              value={adjReason}
              onChange={(e) => setAdjReason(e.target.value)}
            />
            <button className="primary" type="submit" disabled={busy}>
              ثبت تعدیل
            </button>
          </div>
        </form>
        <p className="muted">
          ورودی‌ها با بهای اعلامی شما و خروجی‌ها با بهای تمام‌شده فعلی ارزش‌گذاری می‌شوند تا
          ارزش انبار همیشه با حساب ۱۳۰۱ برابر بماند.
        </p>
        {adjustments.length > 0 && (
          <table>
            <thead>
              <tr>
                <th>تاریخ</th>
                <th>نوع</th>
                <th>کالا</th>
                <th>مقدار</th>
                <th>دلیل</th>
              </tr>
            </thead>
            <tbody>
              {adjustments.slice(0, 10).map((a) => (
                <tr key={a.stockDocumentId}>
                  <td title={a.financialDate}>{gregorianToJalali(a.financialDate)}</td>
                  <td>{adjustmentLabel(a.kind)}</td>
                  <td>
                    {a.sku} — {a.productName}
                  </td>
                  <td>{a.quantity > 0 ? `+${a.quantity}` : a.quantity}</td>
                  <td className="muted">{a.reason || '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section className="panel">
        <h2>دسته‌بندی کالا</h2>
        <form
          className="row"
          onSubmit={async (e) => {
            e.preventDefault()
            if (!newCatCode.trim() || !newCatName.trim()) {
              setError('کد و نام دسته‌بندی الزامی است')
              return
            }
            setBusy(true)
            setError(null)
            try {
              await api.createCategory({ code: newCatCode.trim(), name: newCatName.trim() })
              setMessage(`دسته‌بندی «${newCatName.trim()}» ثبت شد`)
              setNewCatCode('')
              setNewCatName('')
              reloadCategories()
            } catch (err) {
              setError((err as Error).message)
            } finally {
              setBusy(false)
            }
          }}
        >
          <input
            placeholder="کد دسته (مثلاً CAT-01)"
            value={newCatCode}
            onChange={(e) => setNewCatCode(e.target.value)}
          />
          <input
            className="grow"
            placeholder="نام دسته‌بندی"
            value={newCatName}
            onChange={(e) => setNewCatName(e.target.value)}
          />
          <button className="primary" type="submit" disabled={busy}>
            افزودن دسته
          </button>
        </form>
        {categories.length > 0 && (
          <div className="totals">
            {categories.map((c) => (
              <div key={c.id}>
                {c.name} <span className="muted">({c.productCount} کالا)</span>
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="panel">
        <div className="row">
          <h2 className="grow">فهرست کالاها ({products.length})</h2>
          <select
            value={filterCategory}
            onChange={(e) => {
              setFilterCategory(e.target.value)
              api
                .productList(e.target.value ? { categoryId: e.target.value } : undefined)
                .then((list) => setProducts(Array.isArray(list) ? list : []))
                .catch(() => undefined)
            }}
          >
            <option value="">همه دسته‌ها</option>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </div>
        {products.length === 0 ? (
          <p className="muted">کالایی در فهرست نیست.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>کد</th>
                <th>نام</th>
                <th>واحد</th>
                <th>دسته</th>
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
                  <td>{p.categoryName || <span className="muted">—</span>}</td>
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



function adjustmentLabel(kind: string): string {
  const map: Record<string, string> = {
    opening: 'موجودی اولیه',
    in: 'اضافه‌شمارش',
    out: 'کسری شمارش',
    damage: 'ضایعات',
  }
  return map[kind] ?? kind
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
