import PageHelp from '../components/PageHelp'
import AmountInput from '../components/AmountInput'
import JalaliDateInput from '../components/JalaliDateInput'
import { todayISO } from '../jalali'
import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type AccountLedger,
  type CategoryProfit,
  type MonthRow,
  type AccountRef,
  type BalanceSheet,
  type CashFlowReport,
  type PurchaseSuggestion,
  type PnL,
  type ProductSales,
  type SalesDaily,
  type TrialBalance,
} from '../api'
import { gregorianToJalali } from '../jalali'
import BarChart from '../components/BarChart'
import LineChart from '../components/LineChart'

export default function Reports() {
  const [pnl, setPnl] = useState<PnL | null>(null)
  const [tb, setTb] = useState<TrialBalance | null>(null)
  const [daily, setDaily] = useState<SalesDaily[]>([])
  const [byProduct, setByProduct] = useState<ProductSales[]>([])
  const [bs, setBs] = useState<BalanceSheet | null>(null)
  const [byCategory, setByCategory] = useState<CategoryProfit[]>([])
  const [monthly, setMonthly] = useState<MonthRow[]>([])
  const [accounts, setAccounts] = useState<AccountRef[]>([])
  const [ledgerAccount, setLedgerAccount] = useState('')
  const [ledger, setLedger] = useState<AccountLedger | null>(null)
  const [cashFlow, setCashFlow] = useState<CashFlowReport | null>(null)
  const [suggestions, setSuggestions] = useState<PurchaseSuggestion[]>([])
  const [error, setError] = useState<string | null>(null)
  const [reportTab, setReportTab] = useState<'statements' | 'sales' | 'ledger' | 'purchase' | 'journal'>('statements')
  const reportTabs: { id: typeof reportTab; label: string }[] = [
    { id: 'statements', label: 'صورت‌های مالی' },
    { id: 'sales', label: 'فروش و سود' },
    { id: 'ledger', label: 'نقدی و دفتر کل' },
    { id: 'purchase', label: 'سفارش خرید' },
    { id: 'journal', label: 'سند اصلاحی دستی' },
  ]

  // سند اصلاحی دستی (P0-0057)
  const [jvDate, setJvDate] = useState(todayISO())
  const [jvDesc, setJvDesc] = useState('')
  const [jvLines, setJvLines] = useState<{ accountCode: string; debit: number; credit: number }[]>([
    { accountCode: '', debit: 0, credit: 0 },
    { accountCode: '', debit: 0, credit: 0 },
  ])
  const [jvBusy, setJvBusy] = useState(false)
  const [jvError, setJvError] = useState<string | null>(null)
  const [jvMessage, setJvMessage] = useState<string | null>(null)

  // حساب‌های دارای زیردفتر/پروجکشن از سند دستی قابل انتخاب نیستند.
  const restrictedJournalCodes = new Set([
    '1301', '1201', '2101', '1202', '2102', '1401', '2300',
  ])
  const journalAccounts = accounts.filter(
    (a) => !a.code.startsWith('110') && !restrictedJournalCodes.has(a.code),
  )
  const jvDebitTotal = jvLines.reduce((sum, l) => sum + l.debit, 0)
  const jvCreditTotal = jvLines.reduce((sum, l) => sum + l.credit, 0)

  async function submitJournal(e: React.FormEvent) {
    e.preventDefault()
    if (!jvDesc.trim()) {
      setJvError('شرح سند الزامی است')
      return
    }
    const lines = jvLines.filter((l) => l.accountCode && (l.debit > 0 || l.credit > 0))
    if (lines.length < 2) {
      setJvError('سند باید حداقل دو خط با حساب و مبلغ داشته باشد')
      return
    }
    if (lines.some((l) => l.debit > 0 && l.credit > 0)) {
      setJvError('هر خط باید فقط بدهکار یا فقط بستانکار داشته باشد')
      return
    }
    if (jvDebitTotal !== jvCreditTotal) {
      setJvError('جمع بدهکار و بستانکار باید برابر باشد')
      return
    }
    setJvBusy(true)
    setJvError(null)
    setJvMessage(null)
    try {
      const res = await api.createJournalEntry({
        financialDate: jvDate,
        description: jvDesc.trim(),
        lines,
      })
      setJvMessage(`سند اصلاحی ${res.documentNo} ثبت شد — جمع ${rial(res.totalDebit)}`)
      setJvDesc('')
      setJvLines([
        { accountCode: '', debit: 0, credit: 0 },
        { accountCode: '', debit: 0, credit: 0 },
      ])
    } catch (err) {
      setJvError((err as Error).message)
    } finally {
      setJvBusy(false)
    }
  }

  useEffect(() => {
    Promise.all([
      api.pnl(),
      api.trialBalance(),
      api.dailySales(),
      api.productSales(),
      api.balanceSheet(),
      api.profitByCategory(),
      api.monthlySales(),
      api.cashFlow(),
      api.purchaseSuggestions(),
    ])
      .then(([p, t, d, ps, b, pc, ms, cf, sg]) => {
        setPnl(p)
        setTb(t)
        setDaily(Array.isArray(d) ? d : [])
        setByProduct(Array.isArray(ps) ? ps : [])
        setBs(b)
        setByCategory(Array.isArray(pc) ? pc : [])
        setMonthly(Array.isArray(ms) ? ms : [])
        setCashFlow(cf)
        setSuggestions(Array.isArray(sg) ? sg : [])
      })
      .catch((e: Error) => setError(e.message))

    api
      .accounts()
      .then((list) => {
        const items = Array.isArray(list) ? list : []
        setAccounts(items)
        const first = items.find((a) => a.code === '1301') ?? items[0]
        if (first) {
          setLedgerAccount(first.code)
          api.ledger(first.code).then(setLedger).catch(() => setLedger(null))
        }
      })
      .catch(() => setAccounts([]))
  }, [])

  if (error) return <div className="alert error">{error}</div>
  if (!pnl || !tb) return <div className="muted">در حال بارگذاری…</div>

  return (
    <div className="stack reports-page">
      <PageHelp
        title="گزارش‌ها"
        can={[
          "با زبانه‌های بالا بین صورت‌های مالی، فروش و سود، نقدی و دفتر کل، سفارش خرید و سند اصلاحی دستی جابه‌جا شوید.",
          "سود و زیان، ترازنامه، تراز آزمایشی، فروش به تفکیک کالا/دسته/ماه/روز، جریان نقدی، دفتر کل و پیشنهاد سفارش خرید را می‌بینید.",
          "در دفتر کل حساب، حساب را انتخاب کنید تا گردش و ماندهٔ تجمعی آن را ببینید.",
          "در «سند اصلاحی دستی» می‌توانید سند متوازن با چند خط ثبت کنید.",
        ]}
        inputs={[
          "همهٔ اعداد از اسناد ثبت‌شده در فروش، خرید، صندوق و بانک، هزینه‌ها، چک‌ها و انبارگردانی می‌آید.",
          "ترازنامه و سود و زیان از دفتر کل خوانده می‌شوند؛ اگر سندی ناقص یا نامتوازن باشد، ترازنامه نامتوازن نمایش داده می‌شود.",
        ]}
        outputs={[
          "گزارش‌ها فقط‌خواندنی‌اند و سندی نمی‌سازند.",
          "تنها «سند اصلاحی دستی» سند جدید در دفتر کل می‌سازد که در ترازنامه، تراز آزمایشی، سود و زیان و دفتر کل حساب‌ها دیده می‌شود.",
          "سند اصلاحی در دورهٔ باز ثبت می‌شود و پس از ثبت تغییرناپذیر است.",
        ]}
        note="ترازنامه باید همیشه متوازن باشد؛ اگر نبود یعنی سندی ناقص ثبت شده است."
      />
      <div className="settings-tabs reports-tabs" role="tablist" aria-label="بخش‌های گزارش">
        {reportTabs.map((item) => (
          <button
            key={item.id}
            type="button"
            role="tab"
            id={`reports-tab-${item.id}`}
            aria-selected={reportTab === item.id}
            className={reportTab === item.id ? 'settings-tab active' : 'settings-tab'}
            onClick={() => setReportTab(item.id)}
          >
            {item.label}
          </button>
        ))}
      </div>
      {reportTab === 'statements' && (<>
      <section className="panel report-pnl">
        <h2>صورت سود و زیان</h2>
        <table>
          <tbody>
            <Row label="درآمد فروش" value={pnl.revenue} />
            <Row label="برگشت از فروش" value={pnl.salesReturns} />
            <Row label="تخفیف فروش" value={pnl.salesDiscounts} />
            <Row label="درآمد خالص" value={pnl.netRevenue} strong />
            <Row label="بهای کالای فروش‌رفته" value={pnl.cogs} />
            <Row label="سود ناخالص" value={pnl.grossProfit} strong />
            <Row label="اضافه‌صندوق" value={pnl.cashOverages} />
            <Row label="هزینه‌های عملیاتی" value={pnl.operatingExpenses} />
            <Row label="سود خالص" value={pnl.netProfit} strong />
          </tbody>
        </table>
      </section>

      {bs && (
        <section className="panel report-balance-sheet">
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

      <section className="panel report-trial-balance">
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
      </>)}

      {reportTab === 'sales' && (<>
      <section className="panel report-net-sales">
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

      <section className="panel report-category-profit">
        <h2>سود به تفکیک دسته</h2>
        {byCategory.length === 0 ? (
          <p className="muted">فروشی ثبت نشده است.</p>
        ) : (
          <>
            <BarChart
              items={byCategory.map((c) => ({ label: c.categoryName, value: c.grossProfit }))}
              format={rial}
            />
            <table>
            <thead>
              <tr>
                <th>دسته</th>
                <th>تعداد فروش</th>
                <th>درآمد خالص</th>
                <th>بهای تمام‌شده</th>
                <th>سود ناخالص</th>
              </tr>
            </thead>
            <tbody>
              {byCategory.map((c) => (
                <tr key={c.categoryId || 'none'}>
                  <td>{c.categoryName}</td>
                  <td>{c.quantitySold}</td>
                  <td>{rial(c.revenue)}</td>
                  <td>{rial(c.cogs)}</td>
                  <td>{rial(c.grossProfit)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          </>
        )}
      </section>

      <section className="panel report-monthly">
        <h2>مقایسه ماهانه (شمسی)</h2>
        {monthly.length === 0 ? (
          <p className="muted">فروشی ثبت نشده است.</p>
        ) : (
          <>
            <LineChart
              points={monthly.map((m) => ({ label: m.label, value: m.revenue }))}
              format={rial}
            />
            <table>
            <thead>
              <tr>
                <th>ماه</th>
                <th>تعداد سند</th>
                <th>فروش</th>
                <th>بهای تمام‌شده</th>
                <th>سود ناخالص</th>
              </tr>
            </thead>
            <tbody>
              {monthly.map((m) => (
                <tr key={m.key}>
                  <td>{m.label}</td>
                  <td>{m.count}</td>
                  <td>{rial(m.revenue)}</td>
                  <td>{rial(m.cogs)}</td>
                  <td>{rial(m.grossProfit)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          </>
        )}
      </section>

      <section className="panel report-daily-sales">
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
      </>)}

      {reportTab === 'purchase' && (<>
      <section className="panel">
        <div className="row no-print" style={{ justifyContent: 'space-between' }}>
          <h2>لیست سفارش تأمین‌کننده</h2>
          <button className="ghost no-print" onClick={() => window.print()}>
            چاپ
          </button>
        </div>
        {suggestions.length === 0 ? (
          <p className="muted">هیچ کالایی زیر حداقل موجودی نیست.</p>
        ) : (
          <div className="print-area">
            <table>
              <thead>
                <tr>
                  <th>کد</th>
                  <th>نام</th>
                  <th>موجودی</th>
                  <th>حداقل</th>
                  <th>پیشنهاد سفارش</th>
                  <th>آخرین قیمت خرید</th>
                  <th>تأمین‌کننده</th>
                </tr>
              </thead>
              <tbody>
                {suggestions.map((r) => (
                  <tr key={r.productId}>
                    <td>{r.sku}</td>
                    <td>{r.name}</td>
                    <td>{r.onHand}</td>
                    <td>{r.minStock}</td>
                    <td>{r.suggestedQty}</td>
                    <td>{r.lastPrice > 0 ? rial(r.lastPrice) : '—'}</td>
                    <td>
                      {r.supplierName || '—'}
                      {r.supplierPhone ? ` (${r.supplierPhone})` : ''}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      </>)}

      {reportTab === 'ledger' && (<>
      <section className="panel report-cashflow">
        <h2>صورت جریان نقدی</h2>
        {cashFlow ? (
          <>
            <table className="table">
              <thead>
                <tr>
                  <th>بخش</th>
                  <th>شرح</th>
                  <th>مبلغ (ریال)</th>
                </tr>
              </thead>
              <tbody>
                {cashFlow.lines.map((l, i) => (
                  <tr key={`${l.section}-${l.label}-${i}`}>
                    <td>
                      {l.section === 'operating'
                        ? 'عملیاتی'
                        : l.section === 'investing'
                          ? 'سرمایه‌گذاری'
                          : 'تأمین مالی'}
                    </td>
                    <td>{l.label}</td>
                    <td>{rial(l.amount)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <div className="totals">
              <div>
                جریان خالص عملیاتی: <strong>{rial(cashFlow.operating)}</strong>
              </div>
              <div>
                جریان خالص تأمین مالی: <strong>{rial(cashFlow.financing)}</strong>
              </div>
              <div>
                تغییر خالص نقد: <strong>{rial(cashFlow.netChange)}</strong>
              </div>
              <div className="muted">
                نقد ابتدای دوره: {rial(cashFlow.openingCash)} — نقد پایان دوره:{' '}
                {rial(cashFlow.closingCash)}
              </div>
            </div>
          </>
        ) : (
          <div className="muted">در حال بارگذاری…</div>
        )}
      </section>

      <section className="panel report-ledger">
        <h2>دفتر کل حساب</h2>
        <div className="row">
          <select
            value={ledgerAccount}
            onChange={(e) => {
              setLedgerAccount(e.target.value)
              api.ledger(e.target.value).then(setLedger).catch(() => setLedger(null))
            }}
          >
            {accounts.map((a) => (
              <option key={a.code} value={a.code}>
                {a.code} — {a.name}
              </option>
            ))}
          </select>
        </div>
        {!ledger ? (
          <p className="muted">حسابی انتخاب نشده است.</p>
        ) : (
          <>
            <div className="totals">
              <div>
                مانده ابتدا: <strong>{rial(ledger.openingBalance)}</strong>
              </div>
              <div>گردش بدهکار: {rial(ledger.totalDebit)}</div>
              <div>گردش بستانکار: {rial(ledger.totalCredit)}</div>
              <div>
                مانده پایان: <strong>{rial(ledger.closingBalance)}</strong>
              </div>
            </div>
            {ledger.lines.length === 0 ? (
              <p className="muted">گردشی در این حساب ثبت نشده است.</p>
            ) : (
              <table>
                <thead>
                  <tr>
                    <th>تاریخ</th>
                    <th>سند</th>
                    <th>شرح</th>
                    <th>بدهکار</th>
                    <th>بستانکار</th>
                    <th>مانده</th>
                  </tr>
                </thead>
                <tbody>
                  {ledger.lines.map((l, i) => (
                    <tr key={i}>
                      <td title={l.date}>{gregorianToJalali(l.date)}</td>
                      <td>{l.documentNo}</td>
                      <td className="muted">{l.description}</td>
                      <td>{l.debit > 0 ? rial(l.debit) : '—'}</td>
                      <td>{l.credit > 0 ? rial(l.credit) : '—'}</td>
                      <td>{rial(l.balance)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </>
        )}
      </section>


      </>)}

      {reportTab === 'journal' && (<>
      <section className="panel">
        <div className="section-heading">
          <h2>سند اصلاحی دستی</h2>
          <div className="section-heading-actions">
            <button
              type="button"
              className="ghost"
              form="manual-journal-form"
              onClick={() => setJvLines((ls) => [...ls, { accountCode: '', debit: 0, credit: 0 }])}
            >
              افزودن خط
            </button>
            <button className="primary" type="submit" form="manual-journal-form" disabled={jvBusy}>{jvBusy ? 'در حال ثبت…' : 'ثبت سند اصلاحی'}</button>
          </div>
        </div>
        <p className="muted">
          برای اصلاحات و ثبت‌های دستی؛ سند باید متوازن باشد و در دورهٔ باز ثبت می‌شود.
          پس از ثبت، سند تغییرناپذیر است.
        </p>
        <form id="manual-journal-form" onSubmit={submitJournal} className="stack manual-journal-form">
          <div className="row">
            <JalaliDateInput value={jvDate} onChange={setJvDate} label="تاریخ سند" />
            <input
              className="grow"
              aria-label="شرح سند اصلاحی"
              placeholder="شرح سند (مثلاً اصلاح هزینه اجاره)"
              value={jvDesc}
              onChange={(e) => setJvDesc(e.target.value)}
            />
          </div>
          <table className="inner manual-journal-table">
            <thead>
              <tr>
                <th>حساب</th>
                <th>بدهکار</th>
                <th>بستانکار</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {jvLines.map((line, i) => (
                <tr key={i}>
                  <td>
                    <select
                      aria-label={`حساب خط ${i + 1}`}
                      value={line.accountCode}
                      onChange={(e) =>
                        setJvLines((ls) =>
                          ls.map((l, idx) => (idx === i ? { ...l, accountCode: e.target.value } : l)),
                        )
                      }
                    >
                      <option value="">— انتخاب حساب —</option>
                      {journalAccounts.map((a) => (
                        <option key={a.code} value={a.code}>
                          {a.code} — {a.name}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td>
                    <AmountInput
                      value={line.debit}
                      onChange={(v) =>
                        setJvLines((ls) => ls.map((l, idx) => (idx === i ? { ...l, debit: v } : l)))
                      }
                      max={999999999999}
                      placeholder="۰"
                      ariaLabel={`بدهکار خط ${i + 1}`}
                    />
                  </td>
                  <td>
                    <AmountInput
                      value={line.credit}
                      onChange={(v) =>
                        setJvLines((ls) => ls.map((l, idx) => (idx === i ? { ...l, credit: v } : l)))
                      }
                      max={999999999999}
                      placeholder="۰"
                      ariaLabel={`بستانکار خط ${i + 1}`}
                    />
                  </td>
                  <td>
                    {jvLines.length > 2 && (
                      <button
                        type="button"
                        className="ghost"
                        onClick={() => setJvLines((ls) => ls.filter((_, idx) => idx !== i))}
                      >
                        حذف
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="row manual-journal-totals">
            <span className="muted">
              جمع بدهکار: {rial(jvDebitTotal)} — جمع بستانکار: {rial(jvCreditTotal)}
              {jvDebitTotal !== jvCreditTotal ? ' (نامتوازن)' : ''}
            </span>
          </div>
          {jvError && <div className="alert error">{jvError}</div>}
          {jvMessage && <div className="alert ok">{jvMessage}</div>}
        </form>
      </section>
      </>)}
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
