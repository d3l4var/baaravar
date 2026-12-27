import PageHelp from '../components/PageHelp'
import { useEffect, useRef, useState } from 'react'
import {
  api,
  rial,
  type Contact,
  type CashAccount,
  type ProductMatch,
  type ProductUnit,
  type PurchaseResult,
  type SaleItemInput,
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



export default function Purchases() {
  const [suppliers, setSuppliers] = useState<Contact[]>([])
  const [supplierId, setSupplierId] = useState('')
  const [barcode, setBarcode] = useState('')
  const [sugg, setSugg] = useState<ProductMatch[]>([])
  const [suggOpen, setSuggOpen] = useState(false)
  const [sheetText, setSheetText] = useState('')
  const [sheetBusy, setSheetBusy] = useState(false)
  const [sheetOpen, setSheetOpen] = useState(false)
  const [dragOver, setDragOver] = useState(false)
  const [cart, setCart] = useState<CartLine[]>([])
  const [invoiceDiscount, setInvoiceDiscount] = useState(0)
  const [taxCfg, setTaxCfg] = useState({ enabled: false, rateBP: 0 })
  const [paid, setPaid] = useState(0)
  const [cashAccounts, setCashAccounts] = useState<CashAccount[]>([])
  const [cashAccountId, setCashAccountId] = useState('cash-main')
  const [landedCost, setLandedCost] = useState(0)
  const [date, setDate] = useState(todayISO())
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [last, setLast] = useState<PurchaseResult | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (cart.length === 0 && invoiceDiscount !== 0) {
      setInvoiceDiscount(0)
    }
  }, [cart.length, invoiceDiscount])

  useEffect(() => {
    api
      .settings()
      .then((list) => {
        const map: Record<string, string> = {}
        for (const setting of Array.isArray(list) ? list : []) map[`${setting.category}.${setting.key}`] = setting.value
        setTaxCfg({
          enabled: map['tax.enabled'] === '1',
          rateBP: Number(map['tax.rate_bp'] ?? 0) || 0,
        })
      })
      .catch(() => undefined)
  }, [])

  useEffect(() => {
    api
      .contacts('supplier')
      .then((list) => {
        setSuppliers(list)
        if (list.length > 0) setSupplierId(list[0].id)
      })
      .catch((e: Error) => setError(e.message))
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

  const goodsTotal = cart.reduce((sum, l) => sum + l.quantity * l.unitPrice - l.lineDiscount, 0)
  // توزیع تخفیف کل فاکتور به نسبت خالص هر قلم (همان الگوریتم سرور)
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
  // هزینه جانبی (حمل/بیمه) جدا از تخفیف فاکتور است و پس از تخفیف به ارزش خرید افزوده می‌شود
  const total = goodsTotal - invoiceDiscount + taxTotal + Math.max(landedCost, 0)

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
        // جست‌وجوی متنی فقط پیشنهاد می‌دهد؛ انتخاب خودکار اولین نتیجه برای خرید ایمن نیست.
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

  async function addByMatch(m: ProductMatch, qty = 1, price = 0) {
    try {
      const units = await api.productUnits(m.productId).catch(() => [] as ProductUnit[])
      const base = units.find((u) => u.id === m.productUnitRowId) ?? units.find((u) => u.isBase)
      setCart((prev) => {
        const idx = prev.findIndex((l) => l.productId === m.productId)
        if (idx >= 0) {
          const next = [...prev]
          next[idx] = {
            ...next[idx],
            quantity: next[idx].quantity + qty,
            unitPrice: price > 0 ? price : next[idx].unitPrice,
          }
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
            quantity: qty,
            // قیمت خرید از قیمت فروش کالا استنباط نمی‌شود؛ از فایل یا کاربر می‌آید
            unitPrice: price > 0 ? price : 0,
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

  // ورود اقلام از صفحه‌گسترده: هر سطر «کد/بارکد، مقدار، قیمت خرید»
  // جداکنندهٔ تب (کپی از اکسل)، نقطه‌ویرگول یا ویرگول پذیرفته می‌شود.
  async function importSheet(text: string) {
    const lines = text.split(/\r?\n/).map((l) => l.trim()).filter(Boolean)
    if (lines.length === 0) {
      setError('متنی برای ورود وجود ندارد')
      return
    }
    setSheetBusy(true)
    setError(null)
    setMessage(null)
    let added = 0
    const failed: string[] = []
    try {
      for (const line of lines) {
        const delim = line.includes('\t') ? '\t' : line.includes(';') ? ';' : ','
        const cells = line.split(delim).map((c) => c.trim())
        const key = cells[0] ?? ''
        if (!key) continue
        // سطر عنوان نادیده گرفته می‌شود
        if (/^(sku|code|barcode|کد|بارکد|نام)$/i.test(key)) continue
        const qty = Math.max(1, Math.trunc(Number((cells[1] ?? '1').replace(/[^\d.-]/g, '')) || 1))
        const price = Math.max(0, Math.trunc(Number((cells[2] ?? '0').replace(/[^\d.-]/g, '')) || 0))

        let m: ProductMatch | null = null
        let unresolvedReason = ''
        try {
          m = await api.lookup(key)
        } catch {
          const list = await api.searchProducts(key).catch(() => [])
          const exactSku = list.find((x) => x.sku === key)
          if (exactSku) {
            m = exactSku
          } else if (list.length === 1) {
            m = list[0]
          } else if (list.length > 1) {
            unresolvedReason = ' (چند نتیجه؛ انتخاب دستی لازم است)'
          }
        }
        if (!m) {
          failed.push(`${key}${unresolvedReason}`)
          continue
        }
        await addByMatch(m, qty, price)
        added++
      }
      setMessage(
        failed.length === 0
          ? `${added} قلم از صفحه‌گسترده اضافه شد`
          : `${added} قلم اضافه شد؛ موارد نیازمند بررسی: ${failed.join('، ')}`,
      )
      setSheetText('')
    } finally {
      setSheetBusy(false)
    }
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
    if (paid > 0 && !cashAccountId) {
      setError('برای ثبت پرداخت، ابتدا یک صندوق یا حساب بانکی فعال انتخاب کنید')
      return
    }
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
        invoiceDiscountTotal: invoiceDiscount,
        landedCost: landedCost > 0 ? landedCost : 0,
        paidTotal: paid > 0 ? Math.min(paid, total) : 0,
        cashAccountId: paid > 0 ? cashAccountId : undefined,
      })
      draftId = draft.purchaseId
      const result = await api.postPurchase(draft.purchaseId)
      setLast(result)
      setCart([])
      setInvoiceDiscount(0)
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
    <div className="stack purchases-page">
      <PageHelp
        title="خرید"
        can={[
          "تأمین‌کننده و کالاها را انتخاب و قیمت خرید، مقدار، تخفیف و هزینهٔ جانبی را وارد کنید.",
          "برای ورود گروهی از بخش «ورود اقلام از اکسل/CSV» استفاده کنید.",
          "پرداخت نقدی یا نسیه را مشخص کنید؛ پرداخت کمتر از جمع، بدهی تأمین‌کننده می‌سازد.",
          "فاکتور خرید را قطعی کنید تا موجودی و لایهٔ بهای تمام‌شده ساخته شود.",
        ]}
        affectedBy={[
          "کالاها و انبار: کالا و واحد باید تعریف شده باشد.",
          "طرف حساب‌ها: تأمین‌کننده و بدهی او از همین بخش خوانده و به‌روز می‌شود.",
          "تنظیمات: مالیات خرید و واحد نمایش بر جمع اثر دارد.",
          "صندوق و بانک: پرداخت نقدی از حساب فعال انجام می‌شود.",
        ]}
        affects={[
          "موجودی و بهای تمام‌شدهٔ انبار افزایش می‌یابد و مبنای فروش بعدی است.",
          "بدهی/پرداختنی تأمین‌کننده و ماندهٔ صندوق تغییر می‌کند.",
          "در گزارش‌ها (ترازنامه، جریان نقدی، موجودی) و فاکتورهای خرید دیده می‌شود.",
        ]}
        note="ترتیب ستون‌های اکسل: کد یا بارکد، مقدار، قیمت خرید."
      />
      <section className="panel purchase-entry-panel">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>ثبت فاکتور خرید</h2>
          <label className="inline-label" style={{ margin: 0 }}>
            <select
              aria-label="تأمین‌کننده"
              value={supplierId}
              onChange={(e) => setSupplierId(e.target.value)}
            >
              {suppliers.length === 0 && <option value="">— تأمین‌کننده‌ای ثبت نشده —</option>}
              {suppliers.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
          </label>
        </div>
        <form onSubmit={scan} className="row" style={{ marginTop: 10 }}>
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
          <button type="submit" className="primary">افزودن</button>
        </form>
        {suggOpen && sugg.length > 0 && (
          <div className="suggest-inline" role="listbox" aria-label="پیشنهاد کالا">
            {sugg.map((m) => (
              <button
                key={m.productId}
                type="button"
                className="suggest-item"
                onClick={() => void addByMatch(m)}
              >
                <span className="suggest-name">{m.name}</span>
                <span className="muted">
                  {m.sku} · {m.unitName}
                </span>
              </button>
            ))}
          </div>
        )}
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel purchase-import-panel">
        <div className="row" style={{ justifyContent: 'space-between' }}>
          <h2>ورود اقلام از اکسل / صفحه‌گسترده</h2>
          <button
            className="ghost"
            onClick={() => setSheetOpen((v) => !v)}
            title="نمایش یا پنهان‌کردن بخش ورود اقلام"
          >
            {sheetOpen ? 'بستن' : 'نمایش'}
          </button>
        </div>

        {sheetOpen && (
          <>
            <p className="muted">
              سطرهای اکسل را کپی و اینجا بچسبانید، یا فایل CSV ذخیره‌شده از اکسل را داخل کادر
              رها کنید. ترتیب ستون‌ها: کد کالا یا بارکد، مقدار، قیمت خرید (اختیاری).
            </p>
            <div
              className={dragOver ? 'dropzone over' : 'dropzone'}
              onDragOver={(e) => {
                e.preventDefault()
                setDragOver(true)
              }}
              onDragLeave={() => setDragOver(false)}
              onDrop={async (e) => {
                e.preventDefault()
                setDragOver(false)
                const f = e.dataTransfer.files?.[0]
                if (!f) return
                const text = await f.text()
                setSheetText(text)
                await importSheet(text)
              }}
            >
              <span className="dropzone-icon" aria-hidden="true">
                ⤓
              </span>
              <span>فایل CSV/TSV را اینجا رها کنید یا انتخاب کنید</span>
              <label className="file-btn">
                انتخاب فایل
                <input
                  type="file"
                  accept=".csv,.tsv,.txt,text/csv,text/plain"
                  onChange={async (e) => {
                    const f = e.target.files?.[0]
                    if (!f) return
                    const text = await f.text()
                    setSheetText(text)
                    e.target.value = ''
                  }}
                />
              </label>
            </div>
            <textarea
              className="sheet-input"
              rows={4}
              placeholder={'6260102345674\t5\t12000\nSKU-DEMO-1\t3\t95000'}
              value={sheetText}
              onChange={(e) => setSheetText(e.target.value)}
            />
            <div className="row" style={{ marginTop: 8 }}>
              <button
                className="primary"
                disabled={sheetBusy || sheetText.trim() === ''}
                onClick={() => void importSheet(sheetText)}
              >
                {sheetBusy ? 'در حال درج…' : 'درج اقلام در فهرست'}
              </button>
            </div>
          </>
        )}
      </section>

      <section className="panel purchase-basket-panel">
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
                      <NumberPadInput
                        value={l.unitPrice}
                        onChange={(v) => setPrice(l.productId, v)}
                        max={999999999999}
                        placeholder="100,000,000 ریال"
                        grouped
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

            <div className="totals purchase-settlement">
              <div className="settlement-card settlement-summary">
                <div className="settlement-row">
                  <span>جمع خالص اقلام</span>
                  <strong>{rial(goodsTotal)}</strong>
                </div>
                <div className="settlement-row settlement-input-row">
                  <NumberPadInput
                    label="تخفیف کل فاکتور (ریال)"
                    value={invoiceDiscount}
                    onChange={setInvoiceDiscount}
                    max={goodsTotal}
                    placeholder="100,000,000 ریال"
                  />
                </div>
                <div className="settlement-row">
                  <span>مبلغ کالا پس از تخفیف کل</span>
                  <strong>{rial(goodsTotal - invoiceDiscount)}</strong>
                </div>
                {taxTotal > 0 && (
                  <div className="settlement-row">
                    <span>مالیات</span>
                    <strong>{rial(taxTotal)}</strong>
                  </div>
                )}
                <div className="settlement-row settlement-input-row">
                  <NumberPadInput
                    label="هزینه جانبی (حمل/بیمه)"
                    value={landedCost}
                    onChange={setLandedCost}
                    max={999999999999}
                    placeholder="100,000,000 ریال"
                  />
                </div>
                <div className="settlement-row purchase-grand-total">
                  <span>مبلغ کل</span>
                  <strong>{rial(total)}</strong>
                </div>
              </div>

              <div className="settlement-card settlement-payment">
                <h3>پرداخت</h3>
                <div className="settlement-fields">
                  <NumberPadInput
                    label="پرداختی نقدی (ریال)"
                    value={paid}
                    onChange={setPaid}
                    max={999999999999}
                    placeholder="100,000,000 ریال"
                  />
                  {paid > 0 && (
                    <label className="settlement-field">
                      <span>حساب پرداخت:</span>
                      <select
                        value={cashAccountId}
                        onChange={(e) => setCashAccountId(e.target.value)}
                        disabled={busy}
                      >
                        {cashAccounts.map((account) => (
                          <option key={account.id} value={account.id}>
                            {account.name} — {account.type === 'cash' ? 'نقدی' : account.type === 'pos' ? 'کارت‌خوان' : 'بانکی'}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  <div className="muted purchase-credit-balance">بدهی (نسیه): {rial(Math.max(total - paid, 0))}</div>
                </div>
              </div>

              <div className="settlement-card settlement-actions">
                <JalaliDateInput value={date} onChange={setDate} />
                <button
                  title="فاکتور خرید را قطعی می‌کند: انبار، بدهی تأمین‌کننده و سند حسابداری"
                  className="primary"
                  disabled={busy}
                  onClick={finish}
                >
                  {busy ? 'در حال ثبت…' : 'ثبت خرید'}
                </button>
              </div>
            </div>
          </>
        )}
      </section>

      {last && (
        <section className="panel purchase-last-document">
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
