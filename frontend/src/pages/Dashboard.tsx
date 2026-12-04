import { useEffect, useState } from 'react'
import { api, rial, type LowStockAlert, type PnL, type StockRow } from '../api'

export default function Dashboard() {
  const [pnl, setPnl] = useState<PnL | null>(null)
  const [low, setLow] = useState<StockRow[]>([])
  const [balanced, setBalanced] = useState<boolean | null>(null)
  const [alerts, setAlerts] = useState<LowStockAlert[]>([])
  const [alertMsg, setAlertMsg] = useState<string | null>(null)
  const [alertBusy, setAlertBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    Promise.all([api.pnl(), api.lowStock(), api.trialBalance(), api.alerts()])
      .then(([p, l, tb, al]) => {
        setAlerts(Array.isArray(al) ? al : [])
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
        <div className="row no-print">
          <button
            className="ghost"
            disabled={alertBusy}
            onClick={async () => {
              setAlertBusy(true)
              setAlertMsg(null)
              try {
                const res = await api.syncAlerts()
                setAlertMsg(
                  `هشدارها به‌روز شد — جدید: ${res.created}، به‌روز: ${res.updated}، حل‌شده: ${res.resolved}`,
                )
                setAlerts(await api.alerts())
              } catch (e) {
                setAlertMsg((e as Error).message)
              } finally {
                setAlertBusy(false)
              }
            }}
          >
            {alertBusy ? 'در حال به‌روزرسانی…' : 'به‌روزرسانی اعلان‌ها'}
          </button>
          {alertMsg && <span className="muted">{alertMsg}</span>}
        </div>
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

        {alerts.length > 0 && (
          <>
            <h3>اعلان‌های فعال ({alerts.length})</h3>
            <table>
              <thead>
                <tr>
                  <th>کد</th>
                  <th>کالا</th>
                  <th>موجودی</th>
                  <th>تأمین‌کننده</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {alerts.map((a) => (
                  <tr key={a.id}>
                    <td>{a.sku}</td>
                    <td>{a.productName}</td>
                    <td className="bad">{a.currentStock}</td>
                    <td>
                      {a.supplierName || <span className="muted">ثبت نشده</span>}
                    </td>
                    <td>
                      <button
                        className="ghost"
                        onClick={async () => {
                          try {
                            await api.dismissAlert(a.id)
                            setAlerts((prev) => prev.filter((x) => x.id !== a.id))
                          } catch (e) {
                            setAlertMsg((e as Error).message)
                          }
                        }}
                      >
                        کنار گذاشتن
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </>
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
