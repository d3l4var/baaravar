import { useEffect, useState } from 'react'
import { api, rial, type PnL, type SalesDaily, type TrialBalance } from '../api'
import { gregorianToJalali } from '../jalali'

export default function Reports() {
  const [pnl, setPnl] = useState<PnL | null>(null)
  const [tb, setTb] = useState<TrialBalance | null>(null)
  const [daily, setDaily] = useState<SalesDaily[]>([])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    Promise.all([api.pnl(), api.trialBalance(), api.dailySales()])
      .then(([p, t, d]) => {
        setPnl(p)
        setTb(t)
        setDaily(Array.isArray(d) ? d : [])
      })
      .catch((e: Error) => setError(e.message))
  }, [])

  if (error) return <div className="alert error">{error}</div>
  if (!pnl || !tb) return <div className="muted">در حال بارگذاری…</div>

  return (
    <div className="stack">
      <section className="panel">
        <h2>صورت سود و زیان</h2>
        <table>
          <tbody>
            <Row label="درآمد فروش" value={pnl.revenue} />
            <Row label="برگشت از فروش" value={pnl.salesReturns} />
            <Row label="تخفیف فروش" value={pnl.salesDiscounts} />
            <Row label="درآمد خالص" value={pnl.netRevenue} strong />
            <Row label="بهای کالای فروش‌رفته" value={pnl.cogs} />
            <Row label="سود ناخالص" value={pnl.grossProfit} strong />
          </tbody>
        </table>
      </section>

      <section className="panel">
        <h2>
          تراز آزمایشی{' '}
          {tb.balanced ? (
            <span className="badge ok">متوازن</span>
          ) : (
            <span className="badge bad">نامتوازن</span>
          )}
        </h2>
        <table>
          <thead>
            <tr>
              <th>کد</th>
              <th>حساب</th>
              <th>بدهکار</th>
              <th>بستانکار</th>
            </tr>
          </thead>
          <tbody>
            {tb.accounts.map((a) => (
              <tr key={a.code}>
                <td>{a.code}</td>
                <td>{a.name}</td>
                <td>{a.debit ? rial(a.debit) : '—'}</td>
                <td>{a.credit ? rial(a.credit) : '—'}</td>
              </tr>
            ))}
            <tr className="total-row">
              <td colSpan={2}>جمع</td>
              <td>{rial(tb.totalDebit)}</td>
              <td>{rial(tb.totalCredit)}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <section className="panel">
        <h2>فروش روزانه</h2>
        {daily.length === 0 ? (
          <p className="muted">فروشی ثبت نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>تاریخ</th>
                <th>تعداد سند</th>
                <th>مبلغ فروش</th>
              </tr>
            </thead>
            <tbody>
              {daily.map((d) => (
                <tr key={d.date}>
                  <td title={d.date}>{gregorianToJalali(d.date)}</td>
                  <td>{d.count}</td>
                  <td>{rial(d.total)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  )
}

function Row(props: { label: string; value: number; strong?: boolean }) {
  return (
    <tr className={props.strong ? 'total-row' : undefined}>
      <td>{props.label}</td>
      <td>{rial(props.value)}</td>
    </tr>
  )
}
