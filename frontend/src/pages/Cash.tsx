import { useEffect, useState } from 'react'
import { api, rial, type CashAccount, type Contact } from '../api'
import { todayISO } from '../jalali'
import JalaliDateInput from '../components/JalaliDateInput'

type Mode = 'receipt' | 'payment'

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
  const [date, setDate] = useState(todayISO())
  const [description, setDescription] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)

  // انتقال بین حساب‌ها و تسویه کارت‌خوان
  const [moveMode, setMoveMode] = useState<'transfer' | 'pos'>('transfer')
  const [fromId, setFromId] = useState('')
  const [toId, setToId] = useState('')
  const [moveAmount, setMoveAmount] = useState(0)
  const [fee, setFee] = useState(0)
  const [moveError, setMoveError] = useState<string | null>(null)
  const [moveMessage, setMoveMessage] = useState<string | null>(null)

  function reload() {
    api
      .cashAccounts()
      .then((list) => {
        setAccounts(Array.isArray(list) ? list : [])
        if (list.length > 0) setAccountId((prev) => prev || list[0].id)
        if (list.length > 1) {
          setFromId((prev) => prev || list[0].id)
          setToId((prev) => prev || list[1].id)
        }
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
        financialDate: date,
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

  async function submitMove(e: React.FormEvent) {
    e.preventDefault()
    if (moveAmount <= 0) {
      setMoveError('مبلغ باید بزرگ‌تر از صفر باشد')
      return
    }
    if (fromId === toId) {
      setMoveError('حساب مبدأ و مقصد نباید یکی باشند')
      return
    }
    setBusy(true)
    setMoveError(null)
    setMoveMessage(null)
    try {
      const payload = {
        amount: moveAmount,
        financialDate: date,
        description: moveMode === 'pos' ? 'تسویه کارت‌خوان' : 'انتقال بین حساب‌ها',
      }
      if (moveMode === 'transfer') {
        await api.transfer({ ...payload, fromAccountId: fromId, toAccountId: toId })
        setMoveMessage(`انتقال ${rial(moveAmount)} ثبت شد`)
      } else {
        await api.settlePOS({
          ...payload,
          posAccountId: fromId,
          bankAccountId: toId,
          fee,
        })
        setMoveMessage(`تسویه ${rial(moveAmount)} با کارمزد ${rial(fee)} ثبت شد`)
      }
      setMoveAmount(0)
      setFee(0)
      reload()
    } catch (err) {
      setMoveError((err as Error).message)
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
            <JalaliDateInput value={date} onChange={setDate} />
            <label>
              مبلغ (ریال):{' '}
              <input
                type="number"
                min={1}
                step={1}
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

      <section className="panel">
        <h2>انتقال و تسویه کارت‌خوان</h2>
        <div className="row" style={{ marginBottom: 10 }}>
          <button
            className={moveMode === 'transfer' ? 'primary' : 'ghost'}
            onClick={() => setMoveMode('transfer')}
          >
            انتقال بین حساب‌ها
          </button>
          <button
            className={moveMode === 'pos' ? 'primary' : 'ghost'}
            onClick={() => setMoveMode('pos')}
          >
            تسویه کارت‌خوان به بانک
          </button>
        </div>
        <form onSubmit={submitMove} className="stack">
          <div className="row">
            <label>
              از:{' '}
              <select value={fromId} onChange={(e) => setFromId(e.target.value)}>
                {accounts.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              به:{' '}
              <select value={toId} onChange={(e) => setToId(e.target.value)}>
                {accounts.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
            <JalaliDateInput value={date} onChange={setDate} />
            <label>
              مبلغ (ریال):{' '}
              <input
                type="number"
                min={1}
                step={1}
                className="qty"
                value={moveAmount}
                onChange={(e) => setMoveAmount(Number(e.target.value))}
              />
            </label>
            {moveMode === 'pos' && (
              <label>
                کارمزد:{' '}
                <input
                  type="number"
                  min={0}
                  step={1}
                  className="qty"
                  value={fee}
                  onChange={(e) => setFee(Number(e.target.value))}
                />
              </label>
            )}
            <button className="primary" type="submit" disabled={busy}>
              {busy ? 'در حال ثبت…' : 'ثبت'}
            </button>
          </div>
        </form>
        {moveError && <div className="alert error">{moveError}</div>}
        {moveMessage && <div className="alert ok">{moveMessage}</div>}
        <p className="muted">
          انتقال بین صندوق و بانک اثر درآمد/هزینه ندارد؛ کارمزد تسویه کارت‌خوان به حساب هزینه بانکی می‌رود.
        </p>
      </section>
    </div>
  )
}
