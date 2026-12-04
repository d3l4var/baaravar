import { useEffect, useState } from 'react'
import { api, rial, type PnL, type StockRow } from '../api'

export default function Dashboard() {
  const [pnl, setPnl] = useState<PnL | null>(null)
  const [low, setLow] = useState<StockRow[]>([])
  const [balanced, setBalanced] = useState<boolean | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    Promise.all([api.pnl(), api.lowStock(), api.trialBalance()])
      .then(([p, l, tb]) => {
        setPnl(p)
        // API ممکن است null بدهد؛ آرایه خالی جایگزین می‌شود تا رندر نشکند
        setLow(Array.isArray(l) ? l : [])
        setBalanced(tb.balanced)
      })
      .catch((e: Error) => setError(e.message))
  }, [])

  if (error) return <div className="alert error">{error}</div>
  if (!pnl) return <div className="muted">در حال بارگذاری…</div>

  return (
    <div className="stack">
      <div className="cards">
        <Card title="درآمد خالص" value={rial(pnl.netRevenue)} />
        <Card title="بهای تمام‌شده" value={rial(pnl.cogs)} />
        <Card title="سود ناخالص" value={rial(pnl.grossProfit)} highlight />
        <Card
          title="تراز دفتر کل"
          value={balanced ? 'متوازن' : 'نامتوازن'}
          tone={balanced ? 'ok' : 'bad'}
        />
      </div>

      {pnl.hasProvisional && (
        <div className="alert warn">
          بهای موقت حل‌نشده: {rial(pnl.provisionalCost)} — تا تسویه کسری، بستن دوره مجاز نیست.
        </div>
      )}

      <section className="panel">
        <h2>هشدار کاهش موجودی</h2>
        {low.length === 0 ? (
          <p className="muted">هیچ کالایی زیر حداقل موجودی نیست.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>کد</th>
                <th>نام</th>
                <th>موجودی</th>
                <th>حداقل</th>
                <th>تأمین‌کننده پیشنهادی</th>
              </tr>
            </thead>
            <tbody>
              {low.map((r) => (
                <tr key={r.productId}>
                  <td>{r.sku}</td>
                  <td>{r.name}</td>
                  <td className="bad">{r.quantity}</td>
                  <td>{r.minStock}</td>
                  <td>
                    {r.supplierName ? (
                      <>
                        {r.supplierName}
                        {r.supplierPhone && (
                          <span className="muted" dir="ltr">
                            {' '}
                            — {r.supplierPhone}
                          </span>
                        )}
                      </>
                    ) : (
                      <span className="muted">ثبت نشده</span>
                    )}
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

function Card(props: { title: string; value: string; highlight?: boolean; tone?: 'ok' | 'bad' }) {
  const cls = `card${props.highlight ? ' highlight' : ''}${props.tone ? ` ${props.tone}` : ''}`
  return (
    <div className={cls}>
      <div className="card-title">{props.title}</div>
      <div className="card-value">{props.value}</div>
    </div>
  )
}
