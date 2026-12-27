import PageHelp from '../components/PageHelp'
import ConfirmDialog from '../components/ConfirmDialog'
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
  type ProductDetail,
} from '../api'
import { gregorianToJalali, todayISO } from '../jalali'
import JalaliDateInput from '../components/JalaliDateInput'
import AmountInput from '../components/AmountInput'

// رنگ تاریخ انقضا: قرمز = منقضی، نارنجی = تا ۷ روز آینده
function expiryColor(iso?: string): string | undefined {
  if (!iso) return undefined
  const today = todayISO()
  if (iso < today) return 'var(--bad, #b91c1c)'
  const soon = new Date(Date.now() + 7 * 86400000).toISOString().slice(0, 10)
  if (iso <= soon) return 'var(--warn, #b45309)'
  return undefined
}

function expiryTitle(iso?: string): string | undefined {
  if (!iso) return undefined
  if (iso < todayISO()) return 'تاریخ انقضا گذشته است'
  return 'تاریخ انقضا'
}

export default function Products() {
  const [activeTab, setActiveTab] = useState<'create' | 'stock' | 'catalogue'>('catalogue')
  const [rows, setRows] = useState<StockRow[]>([])
  const [products, setProducts] = useState<ProductListItem[]>([])
  const [units, setUnits] = useState<Unit[]>([])
  const [error, setError] = useState<string | null>(null)
  const [importResult, setImportResult] = useState<ImportResult | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [importBusy, setImportBusy] = useState(false)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [pendingCategoryDelete, setPendingCategoryDelete] = useState<Category | null>(null)
  const [confirmProductDelete, setConfirmProductDelete] = useState(false)

  // فرم کالای جدید
  const [sku, setSku] = useState('')
  const [name, setName] = useState('')
  const [unitId, setUnitId] = useState('')
  const [price, setPrice] = useState(0)
  const [barcode, setBarcode] = useState('')
  const [barcodeType, setBarcodeType] = useState('internal')
  const [minStock, setMinStock] = useState(0)
  const [reorderPoint, setReorderPoint] = useState(0)
  const [expiry, setExpiry] = useState('')
  const [costMethod, setCostMethod] = useState('moving_average')
  // پنل جزئیات کالا (پس از کلیک روی کارت)
  const [detail, setDetail] = useState<ProductDetail | null>(null)
  const [detailBusy, setDetailBusy] = useState(false)
  const [editName, setEditName] = useState('')
  const [editCategory, setEditCategory] = useState('')
  const [editMin, setEditMin] = useState(0)
  const [editReorder, setEditReorder] = useState(0)
  const [editExpiry, setEditExpiry] = useState('')
  const [editPrice, setEditPrice] = useState(0)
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
  const [newCatName, setNewCatName] = useState('')
  const [cardexBusy, setCardexBusy] = useState(false)

  function reloadProducts() {
    api
      .productList(filterCategory ? { categoryId: filterCategory } : undefined)
      .then((list) => setProducts(Array.isArray(list) ? list : []))
      .catch(() => undefined)
    api
      .stock()
      .then((list) => setRows(Array.isArray(list) ? list : []))
      .catch(() => undefined)
  }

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
        reorderPoint,
        expiryDate: expiry || undefined,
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

  function applyCategoryFilter(categoryId: string) {
    setFilterCategory(categoryId)
    api
      .productList(categoryId ? { categoryId } : undefined)
      .then((list) => setProducts(Array.isArray(list) ? list : []))
      .catch(() => undefined)
  }

  async function deleteCategory(c: Category) {
    if (c.productCount > 0) {
      setError(`دسته‌بندی «${c.name}» ${c.productCount} کالای فعال دارد و قابل حذف نیست`)
      return
    }
    try {
      await api.deleteCategory(c.id)
      setMessage(`دسته‌بندی «${c.name}» حذف شد`)
      if (filterCategory === c.id) applyCategoryFilter('')
      reloadCategories()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  function closeDetail() {
    setDetail(null)
    setCardex(null)
  }

  useEffect(() => {
    if (!detail) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      if (cardex) setCardex(null)
      else closeDetail()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [detail, cardex])

  async function openDetail(id: string) {
    try {
      const d = await api.productDetail(id)
      setDetail(d)
      setEditName(d.name)
      setEditCategory(d.categoryId ?? '')
      setEditMin(d.minStock)
      setEditReorder(d.reorderPoint ?? 0)
      setEditExpiry(d.expiryDate ?? '')
      setEditPrice(d.salePrice)
      setError(null)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  async function saveDetail() {
    if (!detail) return
    setDetailBusy(true)
    setError(null)
    try {
      const d = await api.updateProduct(detail.id, {
        name: editName.trim(),
        categoryId: editCategory,
        minStock: editMin,
        reorderPoint: editReorder,
        expiryDate: editExpiry,
      })
      // قیمت فقط اگر تغییر کرده باشد ثبت می‌شود تا تاریخچه شلوغ نشود
      if (editPrice !== detail.salePrice && editPrice >= 0 && d.baseUnitRowId) {
        await api.setPrice(detail.id, {
          unitRowId: d.baseUnitRowId,
          priceType: 'sale',
          amount: editPrice,
        })
      }
      setMessage(`کالای «${d.name}» به‌روز شد`)
      closeDetail()
      reloadProducts()
      reloadCategories()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setDetailBusy(false)
    }
  }

  async function removeProduct() {
    if (!detail) return
    setDetailBusy(true)
    try {
      await api.deleteProduct(detail.id)
      setMessage(`کالای «${detail.name}» حذف شد`)
      setDetail(null)
      reloadProducts()
      reloadCategories()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setDetailBusy(false)
    }
  }

  return (
    <div className="stack products-page">
      <PageHelp
        title="کالاها و انبار"
        can={[
          "کالای جدید را با کد، نام، بارکد، واحد، دسته، قیمت فروش، حداقل موجودی و نقطهٔ سفارش ثبت کنید یا از CSV وارد کنید.",
          "فهرست کالاها کارتی است؛ با کلیک روی هر کارت، جزئیات کامل، گردش کالا و ویرایش/حذف باز می‌شود.",
          "چیپ‌های «دسته‌بندی کالا» فهرست را فیلتر می‌کنند و با × می‌توان دستهٔ خالی را حذف کرد.",
          "«موجودی اولیه و تعدیل انبار» برای ورود موجودی بدون فاکتور خرید و ثبت کسری/خسارت است.",
        ]}
        inputs={[
          "موجودی و بهای میانگین از خرید، فروش، برگشت‌ها، انبارگردانی و انتقال بین مکان‌ها می‌آید.",
          "آخرین قیمت خرید و تأمین‌کنندهٔ پیشنهادی از فاکتورهای خرید و طرف حساب‌ها خوانده می‌شود.",
        ]}
        outputs={[
          "کالای جدید در فروش و خرید قابل انتخاب می‌شود و بارکد آن در صندوق فروش کار می‌کند.",
          "موجودی اولیه و تعدیل انبار سند انبار و اثر در ارزش انبار (۱۳۰۱) می‌سازد و در گزارش‌ها دیده می‌شود.",
          "حداقل موجودی و نقطهٔ سفارش، هشدار کاهش موجودی داشبورد و پیشنهاد سفارش خرید در گزارش‌ها را تعیین می‌کند.",
          "غیرفعال‌کردن کالا جلوی فروش و خرید تازه را می‌گیرد اما ارزش موجودی آن در انبار می‌ماند.",
        ]}
        note="بدون موجودی یا بهای تمام‌شده، فروش کالا با خطا متوقف می‌شود."
      />
      <div className="settings-tabs products-tabs" role="tablist" aria-label="بخش‌های کالا و انبار">
        {([
          { id: 'create', label: 'ایمپورت و کالای جدید' },
          { id: 'stock', label: 'موجودی و انبار' },
          { id: 'catalogue', label: 'دسته‌بندی و فهرست کالاها' },
        ] as const).map((item) => (
          <button
            key={item.id}
            type="button"
            role="tab"
            aria-selected={activeTab === item.id}
            className={activeTab === item.id ? 'settings-tab active' : 'settings-tab'}
            onClick={() => setActiveTab(item.id)}
          >
            {item.label}
          </button>
        ))}
      </div>
      {error && <div className="alert error">{error}</div>}
      {message && <div className="alert ok">{message}</div>}
      {activeTab === 'create' && (<>
      <section className="panel products-import">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>ایمپورت دسته‌ای از CSV</h2>
          <button
            className="ghost"
            onClick={() => setImportOpen((v) => !v)}
            title="نمایش یا پنهان‌کردن بخش ایمپورت"
          >
            {importOpen ? 'بستن' : 'ایمپورت از CSV'}
          </button>
        </div>
        {importOpen && (
          <>
            <p className="muted">
              ستون‌ها: <code>sku,name,barcode,sale_price,min_stock,unit,expiry_date</code> — سطر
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
          </>
        )}
      </section>

      <section className="panel product-create">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>کالای جدید</h2>
          <button
            title="کالای جدید را با واحد پایه و قیمت فروش ثبت می‌کند"
            className="primary btn-lg"
            type="submit"
            form="new-product-form"
            disabled={busy}
          >
            {busy ? 'در حال ثبت…' : 'ثبت کالا'}
          </button>
        </div>
        <form id="new-product-form" onSubmit={createProduct} className="stack form-grid">
          <div className="form-row">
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
          </div>

          <div className="form-row">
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
            <select value={supplierId} onChange={(e) => setSupplierId(e.target.value)}>
              <option value="">تأمین‌کننده پیش‌فرض…</option>
              {suppliers.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
            <JalaliDateInput value={expiry} onChange={setExpiry} label="" placeholder="تاریخ انقضا" />
          </div>

          <div className="form-row">
            <label className="inline-label">
              <AmountInput
                value={price}
                onChange={setPrice}
                max={999999999}
                placeholder="قیمت فروش (ریال)"
                ariaLabel="قیمت فروش"
              />
            </label>
            <label className="inline-label">
              <AmountInput
                value={minStock}
                onChange={setMinStock}
                max={9999}
                placeholder="حداقل موجودی"
                ariaLabel="حداقل موجودی"
              />
            </label>
            <label className="inline-label">
              <AmountInput
                value={reorderPoint}
                onChange={setReorderPoint}
                max={9999}
                placeholder="نقطهٔ سفارش"
                ariaLabel="نقطهٔ سفارش"
              />
            </label>
            <label className="inline-label">
              <select
                aria-label="روش بهای تمام‌شده"
                value={costMethod}
                onChange={(e) => setCostMethod(e.target.value)}
              >
                <option value="moving_average">میانگین موزون متحرک</option>
                <option value="fifo">اولین صادره از اولین وارده (FIFO)</option>
              </select>
            </label>
          </div>
        </form>
      </section>

      </>)}
      {activeTab === 'stock' && (<>
      <section className="panel products-stock-overview">
        <h2>موجودی کالاها</h2>
        {rows.length === 0 ? (
          <p className="muted">هنوز کالایی ثبت نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>کد</th>
                <th>نام</th>
                <th>قابل فروش</th>
                <th>قرنطینه</th>
                <th>اسقاط</th>
                <th>ارزش کل</th>
                <th>وضعیت</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.productId}>
                  <td>{r.sku}</td>
                  <td>{r.name}</td>
                  <td className={r.quantity < 0 ? 'bad' : undefined}>{r.quantity}</td>
                  <td>{r.quarantineQuantity}</td>
                  <td>{r.scrapQuantity}</td>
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

      <section className="panel products-adjustments">
        <div className="section-heading"><h2>موجودی اولیه و تعدیل انبار</h2><button className="primary" type="submit" form="stock-adjustment-form" disabled={busy}>ثبت تعدیل</button></div>
        <form id="stock-adjustment-form" onSubmit={submitAdjustment} className="stack">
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
              <label className="inline-label">
                <AmountInput
                  value={adjCost}
                  onChange={setAdjCost}
                  max={999999999}
                  placeholder="بهای واحد (ریال)"
                  ariaLabel="بهای واحد"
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

      </>)}
      {activeTab === 'catalogue' && (<>
      <section className="panel products-categories">
        <div className="section-heading"><h2>دسته‌بندی کالا</h2><button className="primary" type="submit" form="product-category-form" disabled={busy}>افزودن دسته</button></div>
        <form
          id="product-category-form"
          className="row"
          onSubmit={async (e) => {
            e.preventDefault()
            if (!newCatName.trim()) {
              setError('نام دسته‌بندی الزامی است')
              return
            }
            setBusy(true)
            setError(null)
            try {
              await api.createCategory({ code: '', name: newCatName.trim() })
              setMessage(`دسته‌بندی «${newCatName.trim()}» ثبت شد`)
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
            className="grow"
            placeholder="نام دسته‌بندی"
            value={newCatName}
            onChange={(e) => setNewCatName(e.target.value)}
          />
        </form>
        {categories.length > 0 && (
          <div className="chips">
            <button
              className={filterCategory === '' ? 'chip active' : 'chip'}
              onClick={() => applyCategoryFilter('')}
            >
              همه
            </button>
            {categories.map((c) => (
              <span
                key={c.id}
                className={filterCategory === c.id ? 'chip active' : 'chip'}
                onClick={() => applyCategoryFilter(c.id)}
                title="کلیک برای فیلتر فهرست کالا"
              >
                {c.name} <span className="muted">({c.productCount})</span>
                <button
                  className="chip-del"
                  title={
                    c.productCount > 0
                      ? 'دسته‌بندی کالای فعال دارد و قابل حذف نیست'
                      : 'حذف دسته‌بندی'
                  }
                  onClick={(e) => {
                    e.stopPropagation()
                    setPendingCategoryDelete(c)
                  }}
                >
                  ×
                </button>
              </span>
            ))}
          </div>
        )}
      </section>

      <section className="panel products-catalogue">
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
          <div className="cards product-cards">
            {products.map((p) => {
              const stock = rows.find((r) => r.productId === p.id)
              return (
                <button
                  key={p.id}
                  className={detail?.id === p.id ? 'pcard active' : 'pcard'}
                  onClick={() => (detail?.id === p.id ? closeDetail() : void openDetail(p.id))}
                  title="کلیک برای نمایش کامل اطلاعات، ویرایش و حذف"
                >
                  <div className="pcard-img" aria-hidden="true">
                    {p.name.slice(0, 1)}
                  </div>
                  <div className="pcard-body">
                    <strong className="pcard-name">{p.name}</strong>
                    <span className="muted">{p.sku}</span>
                    <span className="muted">{p.categoryName || 'بدون دسته'}</span>
                    <span className="pcard-price">
                      {p.salePrice > 0 ? rial(p.salePrice) : 'بدون قیمت'}
                    </span>
                    <span className={stock && stock.quantity <= 0 ? 'badge bad' : 'badge ok'}>
                      موجودی: {stock ? stock.quantity : 0}
                    </span>
                    {p.expiryDate && (
                      <span style={{ color: expiryColor(p.expiryDate) }} title={expiryTitle(p.expiryDate)}>
                        انقضا: {gregorianToJalali(p.expiryDate)}
                      </span>
                    )}
                  </div>
                </button>
              )
            })}
          </div>
        )}
      </section>

      </>)}
      {detail && (
        <div className="modal-backdrop" role="presentation" onClick={closeDetail}>
        <section className="modal product-modal product-dossier" role="dialog" aria-modal="true" aria-label={`جزئیات کالا — ${detail.name}`} title="اطلاعات کامل کالا" onClick={(e) => e.stopPropagation()}>
          <div className="section-heading">
            <h2>جزئیات کالا — {detail.name}</h2>
            <div className="row">
              <button type="button" className="ghost" disabled={detailBusy} onClick={() => setConfirmProductDelete(true)}>حذف کالا</button>
              <button type="button" className="ghost" onClick={() => void openCardex(detail.id)}>گردش کالا</button>
              <button className="primary" type="button" disabled={detailBusy} onClick={() => void saveDetail()}>{detailBusy ? 'در حال ذخیره…' : 'ذخیره تغییرات'}</button>
            </div>
          </div>

          <div className="detail-grid">
            <div><span className="muted">کد کالا</span><strong>{detail.sku}</strong></div>
            <div><span className="muted">بارکد</span><strong>{detail.barcode || '—'}</strong></div>
            <div><span className="muted">دسته‌بندی</span><strong>{detail.categoryName || 'بدون دسته'}</strong></div>
            <div><span className="muted">واحد پایه</span><strong>{detail.unitName}</strong></div>
            <div><span className="muted">قیمت فروش</span><strong>{detail.salePrice > 0 ? rial(detail.salePrice) : 'بدون قیمت'}</strong></div>
            <div><span className="muted">موجودی قابل فروش</span><strong>{detail.quantity}</strong></div>
            <div><span className="muted">موجودی قرنطینه</span><strong>{detail.quarantineQuantity}</strong></div>
            <div><span className="muted">موجودی اسقاط</span><strong>{detail.scrapQuantity}</strong></div>
            <div><span className="muted">موجودی فیزیکی کل</span><strong>{detail.physicalQuantity}</strong></div>
            <div title="ارزش فعلی بر اساس لایه‌های بهای تمام‌شده است؛ تفکیک کامل ارزش بر اساس محل نگهداری هنوز نیازمند تکمیل موتور بهای تمام‌شده است."><span className="muted">ارزش کل موجودی</span><strong>{rial(detail.stockValue)}</strong></div>
            <div><span className="muted">حداقل موجودی</span><strong>{detail.minStock}</strong></div>
            <div><span className="muted">نقطهٔ سفارش</span><strong>{detail.reorderPoint}</strong></div>
            <div><span className="muted">روش بهای تمام‌شده</span><strong>{detail.costMethod === 'fifo' ? 'FIFO' : 'میانگین موزون'}</strong></div>
            <div>
              <span className="muted">تاریخ انقضا</span>
              <strong style={{ color: expiryColor(detail.expiryDate) }}>
                {detail.expiryDate ? gregorianToJalali(detail.expiryDate) : '—'}
              </strong>
            </div>
          </div>

          <h3>ویرایش اطلاعات</h3>
          <form
            className="stack form-grid product-edit-form"
            onSubmit={(e) => {
              e.preventDefault()
              void saveDetail()
            }}
          >
            <div className="form-row">
              <label className="inline-label">
                نام
                <input value={editName} onChange={(e) => setEditName(e.target.value)} />
              </label>
              <label className="inline-label">
                دسته
                <select value={editCategory} onChange={(e) => setEditCategory(e.target.value)}>
                  <option value="">بدون دسته</option>
                  {categories.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            <div className="form-row">
              <label className="inline-label">
                قیمت فروش (ریال)
                <AmountInput
                  value={editPrice}
                  onChange={setEditPrice}
                  max={999999999}
                  placeholder="۰ تا ۹۹۹٬۹۹۹٬۹۹۹"
                  ariaLabel="قیمت فروش"
                />
              </label>
              <label className="inline-label">
                حداقل موجودی
                <AmountInput
                  value={editMin}
                  onChange={setEditMin}
                  max={9999}
                  placeholder="۰ تا ۹۹۹۹"
                  ariaLabel="حداقل موجودی"
                />
              </label>
              <label className="inline-label">
                نقطهٔ سفارش
                <AmountInput
                  value={editReorder}
                  onChange={setEditReorder}
                  max={9999}
                  placeholder="۰ تا ۹۹۹۹"
                  ariaLabel="نقطهٔ سفارش"
                />
              </label>
              <JalaliDateInput value={editExpiry} onChange={setEditExpiry} label="انقضا:" />
            </div>
          </form>
          <p className="muted">
            قیمت فروش از ستون «تغییر قیمت» در فهرست یا صفحهٔ فروش به‌روز می‌شود تا تاریخچهٔ قیمت حفظ شود.
          </p>
        </section>
        </div>
      )}

      {detail && cardex && (
        <div className="modal-backdrop product-cardex-backdrop" role="presentation" onClick={() => setCardex(null)}>
        <section className="modal product-modal product-cardex" role="dialog" aria-modal="true" aria-label={`گردش کالا — ${cardex.name}`} onClick={(e) => e.stopPropagation()}>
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
        </div>
      )}
      {pendingCategoryDelete && (
        <ConfirmDialog
          title="حذف دسته‌بندی"
          message={`دسته‌بندی «${pendingCategoryDelete.name}» حذف شود؟`}
          confirmLabel="حذف"
          danger
          onConfirm={() => { const c = pendingCategoryDelete; setPendingCategoryDelete(null); void deleteCategory(c) }}
          onCancel={() => setPendingCategoryDelete(null)}
        />
      )}
      {confirmProductDelete && detail && (
        <ConfirmDialog
          title="حذف کالا"
          message={`کالای «${detail.name}» حذف شود؟ اسناد گذشته تغییر نمی‌کنند.`}
          confirmLabel="حذف"
          danger
          onConfirm={() => { setConfirmProductDelete(false); void removeProduct() }}
          onCancel={() => setConfirmProductDelete(false)}
        />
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
