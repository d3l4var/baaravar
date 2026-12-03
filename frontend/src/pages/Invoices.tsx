import { useEffect, useState } from 'react'
import { api, rial, type SaleListItem } from '../api'
import { gregorianToJalali } from '../jalali'

const STATUS_LABEL: Record<string, string> = {
  posted: 'قطعی',
  draft: 'پیش‌نویس',
  reversed: 'برگشت‌خورده',
}

export default function Invoices() {
  const [rows, setRows] = useState<SaleListItem[]>([])
  const [query, setQuery] = useState('')
  const [showDrafts, setShowDrafts] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)

  function load(q: string, drafts: boolean) {
    setLoading(true)
    api
      .salesList({ q: q || undefined, drafts })
      .then((list) => {
        setRows(list)
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setLoading(false))
  }

  useEffect(() => {
    load('', false)
  }, [])

  const total = rows.reduce((sum, r) => sum + r.total, 0)
  const due = rows.reduce((sum, r) => sum + r.due, 0)

  return (
    <div className="stack">
      <section className="panel">
        <h2>فاکتورهای فروش</h2>
        <form
          className="row"
          onSubmit={(e) => {
            e.preventDefault()
            load(query, showDrafts)
          }}
        >
          <input
            className="grow"
            placeholder="جست‌وجو بر اساس شماره سند یا نام مشتری"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          <label>
            <input
              type="checkbox"
              checked={showDrafts}
              onChange={(e) => {
                setShowDrafts(e.target.checked)
                load(query, e.target.checked)
              }}
            />{' '}
            نمایش پیش‌نویس‌ها
          </label>
          <button type="submit" disabled={loading}>
            {loading ? 'در حال جست‌وجو…' : 'جست‌وجو'}
          </button>
        </form>
        {error && <div className="alert error">{error}</div>}
      </section>

      <section className="panel">
        <div className="totals">
          <div>
            تعداد: <strong>{rows.length}</strong>
          </div>
          <div>
            جمع مبلغ: <strong>{rial(total)}</strong>
          </div>
          <div>
            مانده (نسیه): <strong>{rial(due)}</strong>
          </div>
        </div>
        {rows.length === 0 ? (
          <p className="muted">سندی یافت نشد.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>شماره سند</th>
                <th>تاریخ</th>
                <th>مشتری</th>
                <th>مبلغ</th>
                <th>پرداختی</th>
                <th>مانده</th>
                <th>وضعیت</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.saleId}>
                  <td>{r.documentNo}</td>
                  <td title={r.financialDate}>{gregorianToJalali(r.financialDate)}</td>
                  <td>{r.customerName || <span className="muted">مشتری متفرقه</span>}</td>
                  <td>{rial(r.total)}</td>
                  <td>{rial(r.paid)}</td>
                  <td className={r.due > 0 ? 'warn' : undefined}>{rial(r.due)}</td>
                  <td>
                    <span className={r.status === 'posted' ? 'badge ok' : 'badge warn'}>
                      {STATUS_LABEL[r.status] ?? r.status}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  )
}
