import PageHelp from '../components/PageHelp'
import AmountInput from '../components/AmountInput'
import { useEffect, useState } from 'react'
import { api, rial, type CashAccount, type ExpenseAccount, type ExpenseItem } from '../api'
import { gregorianToJalali, todayISO } from '../jalali'
import JalaliDateInput from '../components/JalaliDateInput'

export default function Expenses() {
  const [rows, setRows] = useState<ExpenseItem[]>([])
  const [accounts, setAccounts] = useState<ExpenseAccount[]>([])
  const [cashAccounts, setCashAccounts] = useState<CashAccount[]>([])
  const [accountCode, setAccountCode] = useState('')
  const [cashAccountId, setCashAccountId] = useState('')
  const [amount, setAmount] = useState(0)
  const [description, setDescription] = useState('')
  const [date, setDate] = useState(todayISO())
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  function reload() {
    api
      .expenses()
      .then((list) => setRows(Array.isArray(list) ? list : []))
      .catch((e: Error) => setError(e.message))
  }

  useEffect(() => {
    reload()
    api
      .expenseAccounts()
      .then((list) => {
        const items = Array.isArray(list) ? list : []
        setAccounts(items)
        if (items.length > 0) setAccountCode((prev) => prev || items[0].code)
      })
      .catch(() => setAccounts([]))
    api
      .cashAccounts()
      .then((list) => {
        const items = Array.isArray(list) ? list : []
        setCashAccounts(items)
        if (items.length > 0) setCashAccountId((prev) => prev || items[0].id)
      })
      .catch(() => setCashAccounts([]))
  }, [])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (amount <= 0) {
      setError('مبلغ هزینه باید بزرگ‌تر از صفر باشد')
      return
    }
    if (!accountCode || !cashAccountId) {
      setError('حساب هزینه و صندوق پرداخت‌کننده را انتخاب کنید')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      const res = await api.createExpense({
        expenseAccountCode: accountCode,
        cashAccountId,
        amount,
        financialDate: date,
        description: description || undefined,
      })
      setMessage(`هزینه ${res.documentNo} به مبلغ ${rial(res.amount)} ثبت شد`)
      setAmount(0)
      setDescription('')
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const total = rows.reduce((sum, r) => sum + r.amount, 0)

  return (
    <div className="stack expenses-page">
      <PageHelp
        title="هزینه‌ها"
        can={[
          "هزینه را با نوع، مبلغ، تاریخ شمسی و شرح ثبت کنید؛ از صندوق یا بانک انتخاب‌شده پرداخت می‌شود.",
          "فهرست پایین صفحه سابقهٔ هزینه‌ها را با جمع و تعداد نشان می‌دهد.",
        ]}
        inputs={[
          "حساب پرداخت از صندوق و بانک می‌آید و نوع هزینه از حساب‌های هزینهٔ دفتر کل.",
        ]}
        outputs={[
          "هزینه در سود و زیان همان دوره کم می‌شود و سود خالص را کاهش می‌دهد.",
          "ماندهٔ صندوق/بانک و جریان نقدی کم می‌شود و در گزارش‌ها و داشبورد دیده می‌شود.",
        ]}
        note="هزینهٔ ثبت‌شده تغییرناپذیر است؛ اصلاح آن با سند اصلاحی دستی در گزارش‌ها ممکن است."
      />
      <section className="panel">
        <div className="section-heading"><h2>ثبت هزینه</h2><button className="primary" type="submit" form="expense-create-form" disabled={busy}>{busy ? 'در حال ثبت…' : 'ثبت هزینه'}</button></div>
        <form id="expense-create-form" onSubmit={submit} className="stack">
          <div className="row">
            <label>
              نوع هزینه:{' '}
              <select value={accountCode} onChange={(e) => setAccountCode(e.target.value)}>
                {accounts.map((a) => (
                  <option key={a.code} value={a.code}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              پرداخت از:{' '}
              <select value={cashAccountId} onChange={(e) => setCashAccountId(e.target.value)}>
                {cashAccounts.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
            <JalaliDateInput value={date} onChange={setDate} />
            <label>
              <AmountInput
                value={amount}
                onChange={setAmount}
                max={999999999}
                placeholder="مبلغ (ریال)"
                ariaLabel="مبلغ هزینه"
              />
            </label>
          </div>
          <div className="row">
            <input
              className="grow"
              placeholder="شرح (اختیاری)"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>
        </form>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
        <p className="muted">
          هزینه از صندوق یا بانک انتخابی پرداخت می‌شود و در گزارش سود و زیان به‌عنوان
          هزینه عملیاتی کسر می‌گردد.
        </p>
      </section>

      <section className="panel">
        <div className="totals">
          <div>
            تعداد هزینه: <strong>{rows.length}</strong>
          </div>
          <div>
            جمع: <strong>{rial(total)}</strong>
          </div>
        </div>
        {rows.length === 0 ? (
          <p className="muted">هزینه‌ای ثبت نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>شماره سند</th>
                <th>تاریخ</th>
                <th>نوع هزینه</th>
                <th>صندوق</th>
                <th>مبلغ</th>
                <th>شرح</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.expenseId}>
                  <td>{r.documentNo}</td>
                  <td title={r.financialDate}>{gregorianToJalali(r.financialDate)}</td>
                  <td>{r.accountName || r.accountCode}</td>
                  <td>{r.cashAccount}</td>
                  <td>{rial(r.amount)}</td>
                  <td className="muted">{r.description || '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  )
}
