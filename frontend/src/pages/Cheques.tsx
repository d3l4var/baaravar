import PageHelp from '../components/PageHelp'
import { useEffect, useState } from 'react'
import { api, rial, type Cheque, type Contact } from '../api'
import { gregorianToJalali, todayISO } from '../jalali'
import JalaliDateInput from '../components/JalaliDateInput'

const STATUS_LABEL: Record<string, string> = {
  in_hand: 'در جریان',
  collected: 'وصول‌شده',
  bounced: 'برگشتی',
  settled: 'تسویه‌شده',
}

export default function Cheques() {
  const [rows, setRows] = useState<Cheque[]>([])
  const [contacts, setContacts] = useState<Contact[]>([])
  const [direction, setDirection] = useState<'received' | 'paid'>('received')
  const [contactId, setContactId] = useState('')
  const [amount, setAmount] = useState(0)
  const [dueDate, setDueDate] = useState(todayISO())
  const [financialDate, setFinancialDate] = useState(todayISO())
  const [actionDate, setActionDate] = useState(todayISO())
  const [chequeNo, setChequeNo] = useState('')
  const [bankName, setBankName] = useState('')
  const [filter, setFilter] = useState<'all' | 'in_hand'>('all')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)

  function reload() {
    api
      .cheques(filter === 'in_hand' ? { status: 'in_hand' } : {})
      .then((list) => setRows(Array.isArray(list) ? list : []))
      .catch((e: Error) => setError(e.message))
  }

  useEffect(() => {
    api
      .contacts()
      .then((list) => setContacts(Array.isArray(list) ? list : []))
      .catch(() => setContacts([]))
  }, [])

  useEffect(reload, [filter])

  async function create(e: React.FormEvent) {
    e.preventDefault()
    if (!contactId) {
      setError('طرف حساب را انتخاب کنید')
      return
    }
    if (amount <= 0) {
      setError('مبلغ چک باید بزرگ‌تر از صفر باشد')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      await api.createCheque({
        direction,
        contactId,
        amount,
        dueDate,
        chequeNo: chequeNo.trim() || undefined,
        bankName: bankName.trim() || undefined,
        financialDate,
      })
      setMessage('چک ثبت شد')
      setAmount(0)
      setChequeNo('')
      setBankName('')
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function act(id: string, kind: 'collect' | 'bounce' | 'settle') {
    setBusy(true)
    setError(null)
    try {
      if (kind === 'collect') await api.collectCheque(id, actionDate)
      else if (kind === 'bounce') await api.bounceCheque(id, actionDate)
      else await api.settleCheque(id, actionDate)
      setMessage('وضعیت چک به‌روز شد')
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <PageHelp
        title="چک‌ها"
        steps={[
      "چک دریافتی (از مشتری) یا پرداختی (به تأمین‌کننده) را با مبلغ و سررسید ثبت کنید.",
      "چک تا وصول، نقد محسوب نمی‌شود؛ فقط سند تعهد می‌خورد.",
      "برای چک دریافتی «وصول» یا «برگشت» و برای چک پرداختی «تسویه» را بزنید.",
      "چک‌های سررسیدگذشته با رنگ قرمز و برچسب «معوق» نمایش داده می‌شوند.",
        ]}
      />
      <section className="panel">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>ثبت چک</h2>
          <button className="primary" type="submit" form="cheque-create-form" disabled={busy}>
            {busy ? 'در حال ثبت…' : 'ثبت چک'}
          </button>
        </div>
        <form id="cheque-create-form" onSubmit={create} className="stack">
          <div className="row">
            <select
              value={direction}
              onChange={(e) => setDirection(e.target.value as 'received' | 'paid')}
              title="چک دریافتی از مشتری یا چک پرداختی به تأمین‌کننده"
            >
              <option value="received">دریافتی (از مشتری)</option>
              <option value="paid">پرداختی (به تأمین‌کننده)</option>
            </select>
            <select
              className="grow"
              value={contactId}
              onChange={(e) => setContactId(e.target.value)}
            >
              <option value="">— انتخاب طرف حساب —</option>
              {contacts.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
            <input
              type="number"
              min={1}
              step={1}
              className="qty"
              placeholder="مبلغ (ریال)"
              value={amount}
              onChange={(e) => setAmount(Number(e.target.value))}
            />
          </div>
          <div className="row">
            <span className="muted">سررسید:</span>
            <JalaliDateInput value={dueDate} onChange={setDueDate} />
            <span className="muted">تاریخ مالی ثبت:</span>
            <JalaliDateInput value={financialDate} onChange={setFinancialDate} />
            <input
              placeholder="شماره چک"
              value={chequeNo}
              onChange={(e) => setChequeNo(e.target.value)}
            />
            <input
              placeholder="بانک"
              value={bankName}
              onChange={(e) => setBankName(e.target.value)}
            />
          </div>
        </form>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel">
        <div className="row" style={{ justifyContent: 'space-between' }}>
          <h2>چک‌ها</h2>
          <div className="row" style={{ alignItems: 'center' }}>
            <span className="muted">تاریخ مالی عملیات:</span>
            <JalaliDateInput value={actionDate} onChange={setActionDate} />
            <select value={filter} onChange={(e) => setFilter(e.target.value as 'all' | 'in_hand')}>
              <option value="all">همه</option>
              <option value="in_hand">فقط در جریان</option>
            </select>
          </div>
        </div>
        {rows.length === 0 ? (
          <p className="muted">چکی ثبت نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>نوع</th>
                <th>طرف حساب</th>
                <th>مبلغ</th>
                <th>سررسید</th>
                <th>شماره</th>
                <th>بانک</th>
                <th>وضعیت</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {rows.map((c) => {
                const overdue =
                  c.status === 'in_hand' && c.dueDate < todayISO()
                return (
                  <tr key={c.id}>
                    <td>{c.direction === 'received' ? 'دریافتی' : 'پرداختی'}</td>
                    <td>{c.contactName}</td>
                    <td>{rial(c.amount)}</td>
                    <td style={{ color: overdue ? 'var(--bad, #b91c1c)' : undefined }}>
                      {gregorianToJalali(c.dueDate)}
                      {overdue ? ' (معوق)' : ''}
                    </td>
                    <td>{c.chequeNo || '—'}</td>
                    <td>{c.bankName || '—'}</td>
                    <td>{STATUS_LABEL[c.status] ?? c.status}</td>
                    <td>
                      {c.status === 'in_hand' && c.direction === 'received' && (
                        <>
                          <button className="ghost" disabled={busy} onClick={() => act(c.id, 'collect')}>
                            وصول
                          </button>
                          <button className="ghost" disabled={busy} onClick={() => act(c.id, 'bounce')}>
                            برگشت
                          </button>
                        </>
                      )}
                      {c.status === 'in_hand' && c.direction === 'paid' && (
                        <button className="ghost" disabled={busy} onClick={() => act(c.id, 'settle')}>
                          تسویه
                        </button>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}
      </section>
    </div>
  )
}
