import PageHelp from '../components/PageHelp'
import { useEffect, useState } from 'react'
import { api, rial, type Cheque, type Contact, type CashAccount } from '../api'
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
  const [bankAccounts, setBankAccounts] = useState<CashAccount[]>([])
  const [bankAccountId, setBankAccountId] = useState('')
  const [direction, setDirection] = useState<'received' | 'paid'>('received')
  const [contactId, setContactId] = useState('')
  const [amount, setAmount] = useState(0)
  const [dueDate, setDueDate] = useState(todayISO())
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

  useEffect(() => {
    api
      .cashAccounts()
      .then((rows) => {
        const activeBanks = (Array.isArray(rows) ? rows : []).filter(
          (account) => account.isActive && account.type === 'bank',
        )
        setBankAccounts(activeBanks)
        setBankAccountId((current) =>
          activeBanks.some((account) => account.id === current) ? current : activeBanks[0]?.id ?? '',
        )
      })
      .catch(() => setBankAccounts([]))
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
        financialDate: todayISO(),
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
    if ((kind === 'collect' || kind === 'settle') && !bankAccountId) {
      setError('برای وصول یا تسویه چک، ابتدا یک حساب بانکی فعال تعریف و انتخاب کنید')
      return
    }
    setBusy(true)
    setError(null)
    try {
      if (kind === 'collect') await api.collectCheque(id, bankAccountId)
      else if (kind === 'bounce') await api.bounceCheque(id)
      else await api.settleCheque(id, bankAccountId)
      setMessage('وضعیت چک به‌روز شد')
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack cheques-page">
      <PageHelp
        title="چک‌ها"
        can={[
          "چک دریافتی (از مشتری) یا پرداختی (به تأمین‌کننده) را با مبلغ، شماره، بانک و سررسید ثبت کنید.",
          "برای چک دریافتی «وصول» یا «برگشت» و برای چک پرداختی «تسویه» را بزنید.",
          "چک‌های سررسیدگذشته با رنگ قرمز و برچسب «معوق» نمایش داده می‌شوند.",
        ]}
        inputs={[
          "طرف حساب از طرف حساب‌ها و حساب بانکی وصول/تسویه از صندوق و بانک انتخاب می‌شود.",
          "ماندهٔ طلب/بدهی قابل تخصیص از فروش و خرید نسیه و دریافت/پرداخت‌های قبلی می‌آید.",
        ]}
        outputs={[
          "ثبت چک مبلغ را در حساب چک‌های در جریان (۱۲۰۲/۲۱۰۲) می‌نشاند و به قدیمی‌ترین طلب/بدهی تخصیص می‌دهد؛ مازاد به‌صورت پیش‌دریافت/پیش‌پرداخت می‌ماند.",
          "وصول یا تسویه وجه را به حساب بانکی می‌آورد و ماندهٔ صندوق و بانک و جریان نقدی را تغییر می‌دهد.",
          "برگشت چک تخصیص‌ها را برمی‌گرداند و طلب/بدهی را دوباره باز می‌کند.",
        ]}
        note="چک تا وصول نقد محسوب نمی‌شود؛ فقط سند تعهد می‌خورد."
      />
      <section className="panel">
        <div className="section-heading"><h2>ثبت چک</h2><button className="primary" type="submit" form="cheque-create-form" disabled={busy}>{busy ? 'در حال ثبت…' : 'ثبت چک'}</button></div>
        <label>
          حساب بانکی برای وصول/تسویه:{' '}
          <select
            value={bankAccountId}
            onChange={(e) => setBankAccountId(e.target.value)}
            disabled={busy || bankAccounts.length === 0}
          >
            {bankAccounts.length === 0 && <option value="">— حساب بانکی فعال موجود نیست —</option>}
            {bankAccounts.map((account) => (
              <option key={account.id} value={account.id}>{account.name}</option>
            ))}
          </select>
        </label>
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
          <select value={filter} onChange={(e) => setFilter(e.target.value as 'all' | 'in_hand')}>
            <option value="all">همه</option>
            <option value="in_hand">فقط در جریان</option>
          </select>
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
                <th>تخصیص به بدهی</th>
                <th>مازاد / پیش‌پرداخت</th>
                <th>وضعیت تخصیص</th>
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
                    <td>{rial(c.allocatedAmount)}</td>
                    <td>{rial(c.unallocatedAmount)}</td>
                    <td>{c.allocationState === 'legacy_unreconciled' ? 'نیازمند تطبیق' : c.allocationState === 'reversed' ? 'برگشت‌شده' : 'تخصیص‌یافته'}</td>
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
