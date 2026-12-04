import { useEffect, useState } from 'react'
import { api, rial, type CashAccount, type Contact } from '../api'

type Mode = 'receipt' | 'payment'

function today(): string {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

const TYPE_LABEL: Record<string, string> = {
  cash: 'صندوق نقدی',
  pos: 'کارتخوان',
  bank: 'حساب بانکی',
}

export default function Cash() {
  const [accounts, setAccounts] = useState<CashAccount[]>([])
  const [contacts, setContacts] = useState<Contact[]>([])
  const [mode, setMode] = useState<Mode>('receipt')
  const [accountId, setAccountId] = useState('')
  const [contactId, setContactId] = useState('')
  const [amount, setAmount] = useState(0)
  const [description, setDescription] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)

  function reload() {
    api
      .cashAccounts()
      .then((list) => {
        setAccounts(Array.isArray(list) ? list : [])
        if (list.length > 0) setAccountId((prev) => prev || list[0].id)
      })
      .catch((e: Error) => setError(e.message))
  }

  useEffect(() => {
    reload()
    api
      .contacts()
      .then((list) => setContacts(Array.isArray(list) ? list : []))
      .catch(() => setContacts([]))
  }, [])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (amount <= 0) {
      setError('مبلغ باید بزرگ‌تر از صفر باشد')
      return
    }
    if (!contactId) {
      setError('طرف حساب الزامی است؛ دریافت/پرداخت بدون طرف حساب به پیش‌دریافت/پیش‌پرداخت نیاز دارد')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      const payload = {
        cashAccountId: accountId,
        contactId,
        amount,
        financialDate: today(),
        description: description || undefined,
      }
      const result =
        mode === 'receipt' ? await api.receipt(payload) : await api.payment(payload)
      const label = mode === 'receipt' ? 'دریافت' : 'پرداخت'
      const parts = [`${label} ${rial(amount)} ثبت شد`]
      if (result.allocated > 0) parts.push(`${rial(result.allocated)} به بدهی/طلب تخصیص یافت`)
      if (result.unallocated > 0) {
        parts.push(
          mode === 'receipt'
            ? `${rial(result.unallocated)} پیش‌دریافت`
            : `${rial(result.unallocated)} پیش‌پرداخت`,
        )
      }
      setMessage(parts.join(' — '))
      setAmount(0)
      setDescription('')
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <section className="panel">
        <h2>صندوق و بانک</h2>
        {accounts.length === 0 ? (
          <p className="muted">حسابی ثبت نشده است.</p>
        ) : (
          <div className="cards">
            {accounts.map((a) => (
              <div className="card" key={a.id}>
                <div className="muted">{TYPE_LABEL[a.type] ?? a.type}</div>
                <div className="card-value">{rial(a.balance)}</div>
                <div>{a.name}</div>
                <div className="muted">حساب {a.accountCode}</div>
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="panel">
        <h2>{mode === 'receipt' ? 'ثبت دریافت' : 'ثبت پرداخت'}</h2>
        <div className="row" style={{ marginBottom: 10 }}>
          <button
            className={mode === 'receipt' ? 'primary' : 'ghost'}
            onClick={() => setMode('receipt')}
          >
            دریافت از مشتری
          </button>
          <button
            className={mode === 'payment' ? 'primary' : 'ghost'}
            onClick={() => setMode('payment')}
          >
            پرداخت به تأمین‌کننده
          </button>
        </div>
        <form onSubmit={submit} className="stack">
          <div className="row">
            <label>
              صندوق/حساب:{' '}
              <select value={accountId} onChange={(e) => setAccountId(e.target.value)}>
                {accounts.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              طرف حساب:{' '}
              <select value={contactId} onChange={(e) => setContactId(e.target.value)}>
                <option value="">— انتخاب کنید —</option>
                {contacts.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              مبلغ (ریال):{' '}
              <input
                type="number"
                min={1}
                step={1000}
                className="qty"
                value={amount}
                onChange={(e) => setAmount(Number(e.target.value))}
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
            <button className="primary" type="submit" disabled={busy}>
              {busy ? 'در حال ثبت…' : 'ثبت'}
            </button>
          </div>
        </form>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
        <p className="muted">
          مبلغی که به سند بدهی/طلب مشخصی تخصیص نیابد، به‌صورت پیش‌دریافت یا پیش‌پرداخت ثبت می‌شود.
        </p>
      </section>
    </div>
  )
}
