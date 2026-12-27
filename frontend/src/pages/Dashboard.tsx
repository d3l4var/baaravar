import PageHelp from '../components/PageHelp'
import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type Cheque,
  type ExpiringRow,
  type LowStockAlert,
  type PnL,
  type StockRow,
  type ZReport,
} from '../api'
import { todayISO, gregorianToJalali } from '../jalali'

export default function Dashboard() {
  const [pnl, setPnl] = useState<PnL | null>(null)
  const [low, setLow] = useState<StockRow[]>([])
  const [balanced, setBalanced] = useState<boolean | null>(null)
  const [alerts, setAlerts] = useState<LowStockAlert[]>([])
  const [cheques, setCheques] = useState<Cheque[]>([])
  const [expiring, setExpiring] = useState<ExpiringRow[]>([])
  const [toast, setToast] = useState<string | null>(null)
  const [alertBusy, setAlertBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [z, setZ] = useState<ZReport | null>(null)
  const [zBusy, setZBusy] = useState(false)

  useEffect(() => {
    Promise.all([api.pnl(), api.lowStock(), api.trialBalance(), api.alerts(), api.upcomingCheques(7), api.expiring(7)])
      .then(([p, l, tb, al, chq, exp]) => {
        setAlerts(Array.isArray(al) ? al : [])
        setCheques(Array.isArray(chq) ? chq : [])
        setExpiring(Array.isArray(exp) ? exp : [])
        setPnl(p)
        // API ممکن است null بدهد؛ آرایه خالی جایگزین می‌شود تا رندر نشکند
        setLow(Array.isArray(l) ? l : [])
        setBalanced(tb.balanced)
      })
      .catch((e: Error) => setError(e.message))
  }, [])

  async function openZReport() {
    setZBusy(true)
    setError(null)
    try {
      setZ(await api.zReport(todayISO()))
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setZBusy(false)
    }
  }

  if (error) return <div className="alert error">{error}</div>
  if (!pnl) return <div className="muted">در حال بارگذاری…</div>

  return (
    <div className="stack dashboard-page">
      <PageHelp
        title="داشبورد"
        can={[
          "خلاصهٔ مالی دوره را در کارت‌ها می‌بینید: درآمد خالص، بهای تمام‌شده، سود ناخالص و ماندهٔ صندوق‌ها.",
          "با «تهیه گزارش امروز» گزارش پایان روز (Z-Report) را می‌سازید و می‌چاپید.",
          "هشدارهای «کالاهای نزدیک انقضا»، «چک‌های نزدیک سررسید» و «کاهش موجودی» را می‌بینید و با «به‌روزرسانی اعلان‌ها» فهرست کمبود را با انبار همگام می‌کنید.",
        ]}
        inputs={[
          "اعداد کارت‌ها از اسناد ثبت‌شده در فروش، خرید، هزینه‌ها، صندوق و بانک و چک‌ها می‌آید.",
          "موجودی، قیمت و تاریخ انقضای کالاها از بخش کالا و انبار و انبارگردانی می‌آید.",
          "سررسید چک‌ها از بخش چک‌ها و ماندهٔ طلب/بدهی از طرف حساب‌ها خوانده می‌شود.",
        ]}
        outputs={[
          "این صفحه فقط گزارش‌خوان است و هیچ سندی ثبت نمی‌کند؛ تغییری در بخش‌های دیگر ایجاد نمی‌شود.",
          "«به‌روزرسانی اعلان‌ها» فقط فهرست هشدارهای کمبود موجودی را به‌روز می‌کند.",
        ]}
        note="اعداد از دفتر کل خوانده می‌شوند؛ اگر سندی ثبت نشده باشد، صفر نمایش داده می‌شود."
      />
      <div className="cards dashboard-kpis" aria-label="خلاصه مالی">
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

      <section className="panel dashboard-report">
        <div className="row no-print" style={{ justifyContent: 'space-between' }}>
          <h2>گزارش پایان روز</h2>
          <button title="خلاصهٔ امروز: تعداد فاکتور، نقدی، نسیه، سود روز و مانده صندوق — قابل چاپ" className="primary" disabled={zBusy} onClick={openZReport}>
            {zBusy ? 'در حال تهیه…' : 'تهیه گزارش امروز'}
          </button>
        </div>
        {z && (
          <div className="print-area">
            <div className="row" style={{ justifyContent: 'space-between' }}>
              <strong>گزارش پایان روز — {gregorianToJalali(z.date)}</strong>
              <button className="ghost no-print" onClick={() => window.print()}>
                چاپ
              </button>
            </div>
            <table>
              <tbody>
                <tr><td>تعداد فاکتور فروش</td><td>{z.salesCount}</td></tr>
                <tr><td>جمع فروش (با مالیات)</td><td>{rial(z.salesTotal)}</td></tr>
                <tr><td>دریافتی نقدی</td><td>{rial(z.cashReceived)}</td></tr>
                <tr><td>فروش نسیه</td><td>{rial(z.creditTotal)}</td></tr>
                <tr><td>تعداد برگشت</td><td>{z.returnsCount}</td></tr>
                <tr><td>مبلغ برگشت</td><td>{rial(z.returnsTotal)}</td></tr>
                <tr><td>درآمد خالص</td><td>{rial(z.revenue)}</td></tr>
                <tr><td>بهای تمام‌شده</td><td>{rial(z.cogs)}</td></tr>
                <tr><td>سود ناخالص</td><td>{rial(z.grossProfit)}</td></tr>
                <tr><td>هزینه‌های روز</td><td>{rial(z.expenses)}</td></tr>
                <tr><td><strong>سود خالص روز</strong></td><td><strong>{rial(z.netProfit)}</strong></td></tr>
                <tr><td>مانده صندوق‌ها</td><td>{rial(z.cashBalance)}</td></tr>
                <tr><td>کالاهای زیر حداقل موجودی</td><td>{z.lowStock}</td></tr>
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="panel dashboard-stock">
        <div className="section-heading">
          <h2>هشدار کاهش موجودی</h2>
          <button title="اعلان‌های کمبود موجودی را با موجودی فعلی همگام می‌کند"
            className="ghost"
            disabled={alertBusy}
            onClick={async () => {
              setAlertBusy(true)
              try {
                const res = await api.syncAlerts()
                const msg = `هشدارها به‌روز شد — جدید: ${res.created}، به‌روز: ${res.updated}، حل‌شده: ${res.resolved}`
                setToast(msg)
                window.setTimeout(() => setToast(null), 1500)
                setAlerts(await api.alerts())
              } catch (e) {
                const msg = (e as Error).message
                setToast(msg)
                window.setTimeout(() => setToast(null), 1500)
              } finally {
                setAlertBusy(false)
              }
            }}
          >
            {alertBusy ? 'در حال به‌روزرسانی…' : 'به‌روزرسانی اعلان‌ها'}
          </button>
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

        {expiring.length > 0 && (
          <section className="panel dashboard-expiring" title="کالاهای منقضی‌شده و کالاهایی که تا ۷ روز آینده منقضی می‌شوند">
            <h2>کالاهای نزدیک انقضا</h2>
            <table>
              <thead>
                <tr>
                  <th>کد</th>
                  <th>نام</th>
                  <th>موجودی</th>
                  <th>انقضا</th>
                  <th>وضعیت</th>
                </tr>
              </thead>
              <tbody>
                {expiring.map((e) => (
                  <tr key={e.productId}>
                    <td>{e.sku}</td>
                    <td>{e.name}</td>
                    <td>{e.quantity}</td>
                    <td>{gregorianToJalali(e.expiryDate)}</td>
                    <td style={{ color: e.expired ? 'var(--bad, #b91c1c)' : 'var(--warn, #b45309)' }}>
                      {e.expired ? `منقضی (${Math.abs(e.daysLeft)} روز پیش)` : `${e.daysLeft} روز مانده`}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {cheques.length > 0 && (
          <section className="panel dashboard-cheques" title="چک‌های در جریان با سررسید تا ۷ روز آینده">
            <h2>چک‌های نزدیک سررسید</h2>
            <table>
              <thead>
                <tr>
                  <th>نوع</th>
                  <th>طرف حساب</th>
                  <th>مبلغ</th>
                  <th>سررسید</th>
                </tr>
              </thead>
              <tbody>
                {cheques.map((c) => (
                  <tr key={c.id}>
                    <td>{c.direction === 'received' ? 'دریافتی' : 'پرداختی'}</td>
                    <td>{c.contactName}</td>
                    <td>{rial(c.amount)}</td>
                    <td style={{ color: c.dueDate < todayISO() ? 'var(--bad, #b91c1c)' : undefined }}>
                      {gregorianToJalali(c.dueDate)}
                      {c.dueDate < todayISO() ? ' (معوق)' : ''}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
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
                            const msg = (e as Error).message
                            setToast(msg)
                            window.setTimeout(() => setToast(null), 1500)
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
      {toast && <div className="toast" role="status">{toast}</div>}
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
