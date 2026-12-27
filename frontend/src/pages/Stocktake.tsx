import PageHelp from '../components/PageHelp'
import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type ProductListItem,
  type StocktakeDetail,
  type StocktakeHeader,
} from '../api'
import { gregorianToJalali, todayISO } from '../jalali'
import JalaliDateInput from '../components/JalaliDateInput'

export default function Stocktake() {
  const [list, setList] = useState<StocktakeHeader[]>([])
  const [detail, setDetail] = useState<StocktakeDetail | null>(null)
  const [date, setDate] = useState(todayISO())
  const [notes, setNotes] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)

  // انتقال بین مکان‌های انبار (ADR-005)
  const [products, setProducts] = useState<ProductListItem[]>([])
  const [trProduct, setTrProduct] = useState('')
  const [trFrom, setTrFrom] = useState('loc-main')
  const [trTo, setTrTo] = useState('loc-quarantine')
  const [trQty, setTrQty] = useState(1)
  const [trDate, setTrDate] = useState(todayISO())
  const [trReason, setTrReason] = useState('')
  const [trBusy, setTrBusy] = useState(false)
  const [trError, setTrError] = useState<string | null>(null)
  const [trMessage, setTrMessage] = useState<string | null>(null)

  useEffect(() => {
    api
      .productList()
      .then((list) => setProducts(Array.isArray(list) ? list : []))
      .catch(() => undefined)
  }, [])

  async function submitTransfer(e: React.FormEvent) {
    e.preventDefault()
    if (!trProduct) {
      setTrError('انتخاب کالا الزامی است')
      return
    }
    if (trFrom === trTo) {
      setTrError('مکان مبدأ و مقصد نباید یکسان باشند')
      return
    }
    if (!Number.isInteger(trQty) || trQty <= 0) {
      setTrError('مقدار انتقال باید عدد صحیح مثبت باشد')
      return
    }
    setTrBusy(true)
    setTrError(null)
    setTrMessage(null)
    try {
      const res = await api.stockTransfer({
        productId: trProduct,
        fromLocationId: trFrom,
        toLocationId: trTo,
        quantity: trQty,
        financialDate: trDate,
        reason: trReason.trim() || undefined,
      })
      setTrMessage(`سند انتقال ${res.documentNo} ثبت شد — ارزش منتقل‌شده ${rial(res.valueMoved)}`)
      setTrReason('')
    } catch (err) {
      setTrError((err as Error).message)
    } finally {
      setTrBusy(false)
    }
  }

  function reload() {
    api
      .stocktakes()
      .then((rows) => setList(Array.isArray(rows) ? rows : []))
      .catch((e: Error) => setError(e.message))
  }

  useEffect(reload, [])

  async function createTake() {
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      const d = await api.createStocktake({ financialDate: date, notes: notes.trim() || undefined })
      setDetail(d)
      setMessage(`سند شمارش ${d.header.documentNo} ساخته شد (${d.header.itemCount} کالا)`)
      reload()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function openTake(id: string) {
    setError(null)
    setMessage(null)
    try {
      setDetail(await api.stocktake(id))
    } catch (e) {
      setError((e as Error).message)
    }
  }

  async function setCount(productId: string, locationId: string, counted: number) {
    if (!detail) return
    try {
      setDetail(await api.setStocktakeCount(detail.header.id, { productId, locationId, counted }))
    } catch (e) {
      setError((e as Error).message)
    }
  }

  async function postTake() {
    if (!detail) return
    if (detail.header.diffCount === 0) {
      setMessage('هیچ مغایرتی وجود ندارد؛ سندی صادر نمی‌شود.')
    }
    setBusy(true)
    setError(null)
    try {
      const d = await api.postStocktake(detail.header.id)
      setDetail(d)
      setMessage(`شمارش قطعی شد؛ ${d.header.diffCount} مغایرت تعدیل شد.`)
      reload()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const isDraft = detail?.header.status === 'draft'

  return (
    <div className="stack stocktake-page">
      <PageHelp
        title="انبارگردانی"
        can={[
          "«شمارش جدید» عکس فوری از موجودی سیستم در هر مکان می‌گیرد.",
          "مقدار شمارش‌شدهٔ هر کالا در هر مکان را وارد کنید؛ مغایرت رنگی نمایش داده می‌شود.",
          "«قطعی‌سازی و صدور سند» برای هر مغایرت سند تعدیل انبار می‌سازد و برگه دیگر قابل ویرایش نیست.",
          "برگهٔ شمارش قابل چاپ است و از «انتقال بین مکان‌ها» می‌توان کالا را بین مکان‌ها جابه‌جا کرد.",
        ]}
        inputs={[
          "موجودی سیستم از فروش، خرید، موجودی اولیه، تعدیل‌ها و انتقال‌های قبلی می‌آید.",
          "مکان‌ها (اصلی، قرنطینه، ضایعات) از تنظیمات انبار می‌آید و کالاها از کالاها و انبار.",
        ]}
        outputs={[
          "قطعی‌سازی مغایرت‌ها سند تعدیل انبار می‌سازد، ارزش انبار (۱۳۰۱) و حساب کسری/خسارت (۵۴۰۱) را اصلاح می‌کند و در گزارش‌ها و داشبورد دیده می‌شود.",
          "انتقال بین مکان‌ها موجودی کل را تغییر نمی‌دهد و فقط توزیع مکان‌ها را عوض می‌کند.",
        ]}
        note="پس از قطعی‌سازی، برگهٔ شمارش تغییرناپذیر است."
      />
      <section className="panel">
        <h2>انبارگردانی</h2>
        <div className="row no-print">
          <JalaliDateInput value={date} onChange={setDate} />
          <input
            className="grow"
            placeholder="توضیح (اختیاری)"
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
          />
          <button title="عکس فوری از موجودی می‌گیرد تا مقادیر شمارش‌شده را وارد کنید" className="primary" disabled={busy} onClick={createTake}>
            {busy ? 'در حال ساخت…' : 'شمارش جدید'}
          </button>
        </div>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel">
        <h2>سندهای شمارش</h2>
        {list.length === 0 ? (
          <p className="muted">هنوز سند شمارشی ساخته نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>شماره</th>
                <th>تاریخ</th>
                <th>وضعیت</th>
                <th>اقلام</th>
                <th>مغایرت</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.map((h) => (
                <tr key={h.id}>
                  <td>{h.documentNo}</td>
                  <td>{gregorianToJalali(h.financialDate)}</td>
                  <td>{h.status === 'draft' ? 'پیش‌نویس' : 'قطعی'}</td>
                  <td>{h.itemCount}</td>
                  <td>{h.diffCount}</td>
                  <td>
                    <button className="ghost" onClick={() => openTake(h.id)}>
                      بازکردن
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      {detail && (
        <section className="panel">
          <div className="row no-print" style={{ justifyContent: 'space-between' }}>
            <h2>
              شمارش {detail.header.documentNo} — {gregorianToJalali(detail.header.financialDate)}
            </h2>
            <div className="row">
              <button className="ghost" onClick={() => window.print()}>
                چاپ برگه
              </button>
              {isDraft && (
                <button title="برای هر مغایرت سند تعدیل انبار صادر می‌کند؛ پس از این قابل ویرایش نیست" className="primary" disabled={busy} onClick={postTake}>
                  {busy ? 'در حال قطعی‌سازی…' : 'قطعی‌سازی و صدور سند'}
                </button>
              )}
            </div>
          </div>

          <div className="print-area">
            <table>
              <thead>
                <tr>
                  <th>کد</th>
                  <th>نام</th>
                  <th>مکان</th>
                  <th>موجودی سیستم</th>
                  <th>شمارش‌شده</th>
                  <th>مغایرت</th>
                </tr>
              </thead>
              <tbody>
                {detail.items.map((it) => (
                  <tr key={`${it.productId}:${it.locationId}`}>
                    <td>{it.sku}</td>
                    <td>{it.name}</td>
                    <td>{it.locationName || it.locationId}</td>
                    <td>{it.expectedQty}</td>
                    <td>
                      {isDraft ? (
                        <input
                          type="number"
                          min={0}
                          step={1}
                          className="qty"
                          value={it.countedQty}
                          onChange={(e) => setCount(it.productId, it.locationId, Number(e.target.value))}
                        />
                      ) : (
                        it.countedQty
                      )}
                    </td>
                    <td
                      style={{
                        color:
                          it.difference === 0
                            ? undefined
                            : it.difference > 0
                              ? 'var(--ok, #15803d)'
                              : 'var(--bad, #b91c1c)',
                        fontWeight: it.difference === 0 ? undefined : 600,
                      }}
                    >
                      {it.difference === 0
                        ? '—'
                        : `${it.difference > 0 ? '+' : ''}${it.difference}`}
                      {it.difference > 0 && it.unitCost > 0
                        ? ` (${rial(it.difference * it.unitCost)})`
                        : ''}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      <section className="panel">
        <div className="section-heading"><h2>انتقال بین مکان‌ها</h2><button className="primary" type="submit" form="stock-transfer-form" disabled={trBusy}>{trBusy ? 'در حال ثبت…' : 'ثبت انتقال'}</button></div>
        <p className="muted">
          جابه‌جایی کالا بین مکان‌ها با همان بهای دفتری؛ سند حسابداری/سود و زیانی صادر نمی‌شود.
        </p>
        <form id="stock-transfer-form" onSubmit={submitTransfer} className="stack">
          <div className="row">
            <label>
              کالا
              <select aria-label="کالای انتقال" value={trProduct} onChange={(e) => setTrProduct(e.target.value)}>
                <option value="">— انتخاب کالا —</option>
                {products.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.sku} — {p.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              از مکان
              <select aria-label="مکان مبدأ" value={trFrom} onChange={(e) => setTrFrom(e.target.value)}>
                <option value="loc-main">قابل فروش (loc-main)</option>
                <option value="loc-quarantine">قرنطینه (loc-quarantine)</option>
                <option value="loc-waste">ضایعات (loc-waste)</option>
              </select>
            </label>
            <label>
              به مکان
              <select aria-label="مکان مقصد" value={trTo} onChange={(e) => setTrTo(e.target.value)}>
                <option value="loc-main">قابل فروش (loc-main)</option>
                <option value="loc-quarantine">قرنطینه (loc-quarantine)</option>
                <option value="loc-waste">ضایعات (loc-waste)</option>
              </select>
            </label>
            <label>
              مقدار
              <input
                aria-label="مقدار انتقال"
                type="number"
                min={1}
                step={1}
                value={trQty}
                onChange={(e) => setTrQty(Number(e.target.value))}
              />
            </label>
          </div>
          <div className="row">
            <JalaliDateInput value={trDate} onChange={setTrDate} label="تاریخ انتقال" />
            <input
              className="grow"
              aria-label="توضیح انتقال"
              placeholder="توضیح (اختیاری)"
              value={trReason}
              onChange={(e) => setTrReason(e.target.value)}
            />
          </div>
          {trError && <div className="alert error">{trError}</div>}
          {trMessage && <div className="alert ok">{trMessage}</div>}
        </form>
      </section>
    </div>
  )
}
