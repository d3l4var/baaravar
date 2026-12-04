import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type BalanceSheet,
  type PnL,
  type ProductSales,
  type SalesDaily,
  type TrialBalance,
} from '../api'
import { gregorianToJalali } from '../jalali'

export default function Reports() {
  const [pnl, setPnl] = useState<PnL | null>(null)
  const [tb, setTb] = useState<TrialBalance | null>(null)
  const [daily, setDaily] = useState<SalesDaily[]>([])
  const [byProduct, setByProduct] = useState<ProductSales[]>([])
  const [bs, setBs] = useState<BalanceSheet | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    Promise.all([api.pnl(), api.trialBalance(), api.dailySales(), api.productSales(), api.balanceSheet()])
      .then(([p, t, d, ps, b]) => {
        setPnl(p)
        setTb(t)
        setDaily(Array.isArray(d) ? d : [])
        setByProduct(Array.isArray(ps) ? ps : [])
        setBs(b)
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
            <Row label="هزینه‌های عملیاتی" value={pnl.operatingExpenses} />
            <Row label="سود خالص" value={pnl.netProfit} strong />
          </tbody>
        </table>
      </section>

      {bs && (
        <section className="panel">
          <h2>
            ترازنامه{' '}
            {bs.balanced ? (
              <span className="badge ok">متوازن</span>
            ) : (
              <span className="badge bad">نامتوازن</span>
            )}
          </h2>
          <div className="row">
            <div className="grow">
              <h3>دارایی‌ها</h3>
              <table>
                <tbody>
                  {bs.assets.map((l) => (
                    <tr key={l.code}>
                      <td>{l.code}</td>
                      <td>{l.name}</td>
                      <td>{rial(l.amount)}</td>
                    </tr>
                  ))}
                  <tr className="total-row">
                    <td />
                    <td>جمع دارایی‌ها</td>
                    <td>{rial(bs.totalAssets)}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div className="grow">
              <h3>بدهی‌ها و حقوق مالکانه</h3>
              <table>
                <tbody>
                  {bs.liabilities.map((l) => (
                    <tr key={l.code}>
                      <td>{l.code}</td>
                      <td>{l.name}</td>
                      <td>{rial(l.amount)}</td>
                    </tr>
                  ))}
                  <tr className="total-row">
                    <td />
                    <td>جمع بدهی‌ها</td>
                    <td>{rial(bs.totalLiabilities)}</td>
                  </tr>
                  {bs.equity.map((l) => (
                    <tr key={l.code}>
                      <td>{l.code}</td>
                      <td>{l.name}</td>
                      <td>{rial(l.amount)}</td>
                    </tr>
                  ))}
                  <tr>
                    <td />
                    <td>سود دوره جاری</td>
                    <td>{rial(bs.currentProfit)}</td>
                  </tr>
                  <tr className="total-row">
                    <td />
                    <td>جمع حقوق مالکانه</td>
                    <td>{rial(bs.totalEquity + bs.currentProfit)}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>
      )}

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
        <h2>فروش خالص به تفکیک کالا</h2>
        {byProduct.length === 0 ? (
          <p className="muted">فروشی ثبت نشده است.</p>
        ) : (
          <>
            <table>
              <thead>
                <tr>
                  <th>کد</th>
                  <th>کالا</th>
                  <th>تعداد</th>
                  <th>درآمد</th>
                  <th>برگشت</th>
                  <th>خالص</th>
                  <th>بهای تمام‌شده</th>
                  <th>سود ناخالص</th>
                  <th>وضعیت بهای</th>
                </tr>
              </thead>
              <tbody>
                {byProduct.map((r) => (
                  <tr key={r.productId}>
                    <td>{r.sku}</td>
                    <td>{r.name}</td>
                    <td>{r.quantitySold}</td>
                    <td>{rial(r.revenue)}</td>
                    <td>{r.returns > 0 ? rial(r.returns) : '—'}</td>
                    <td>{rial(r.netRevenue)}</td>
                    <td>{rial(r.cogs)}</td>
                    <td>{rial(r.grossProfit)}</td>
                    <td>
                      {r.provisional ? (
                        <span className="badge warn">بهای موقت</span>
                      ) : r.adjusted ? (
                        <span className="badge warn">تعدیل‌شده</span>
                      ) : (
                        <span className="badge ok">قطعی</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            <p className="muted">
              بهای تمام‌شده این گزارش از اقلام اسناد است؛ اگر ردیفی «تعدیل‌شده» باشد،
              تعدیل کسری در دفتر کل ثبت شده و سود ناخالص این ردیف با گزارش سود و زیان
              اختلاف جزئی دارد — جمع کل دفتر کل ملاک است.
            </p>
          </>
        )}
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
