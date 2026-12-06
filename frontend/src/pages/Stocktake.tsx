import PageHelp from '../components/PageHelp'
import { useEffect, useState } from 'react'
import {
  api,
  rial,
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

  async function setCount(productId: string, counted: number) {
    if (!detail) return
    try {
      setDetail(await api.setStocktakeCount(detail.header.id, { productId, counted }))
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
    <div className="stack">
      <PageHelp
        title="انبارگردانی"
        steps={[
      "«شمارش جدید» عکس فوری از موجودی سیستم می‌گیرد.",
      "مقدار شمارش‌شدهٔ هر کالا را وارد کنید؛ مغایرت رنگی نمایش داده می‌شود.",
      "«قطعی‌سازی و صدور سند» برای هر مغایرت سند تعدیل انبار می‌سازد و دیگر قابل ویرایش نیست.",
      "برگهٔ شمارش قابل چاپ است تا در انبار استفاده شود.",
        ]}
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
                  <th>موجودی سیستم</th>
                  <th>شمارش‌شده</th>
                  <th>مغایرت</th>
                </tr>
              </thead>
              <tbody>
                {detail.items.map((it) => (
                  <tr key={it.productId}>
                    <td>{it.sku}</td>
                    <td>{it.name}</td>
                    <td>{it.expectedQty}</td>
                    <td>
                      {isDraft ? (
                        <input
                          type="number"
                          min={0}
                          step={1}
                          className="qty"
                          value={it.countedQty}
                          onChange={(e) => setCount(it.productId, Number(e.target.value))}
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
    </div>
  )
}
