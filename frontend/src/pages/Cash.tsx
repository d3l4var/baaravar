import PageHelp from '../components/PageHelp'
import ConfirmDialog from '../components/ConfirmDialog'
import AmountInput from '../components/AmountInput'
import { useEffect, useState } from 'react'
import { api, rial, type CashAccount, type Contact, type ReconcileResult } from '../api'
import { gregorianToJalali, todayISO } from '../jalali'
import JalaliDateInput from '../components/JalaliDateInput'

type Mode = 'receipt' | 'payment'

const TYPE_LABEL: Record<string, string> = {
  cash: 'صندوق نقدی',
  pos: 'کارتخوان',
  bank: 'حساب بانکی',
}

export default function Cash() {
  const [accounts, setAccounts] = useState<CashAccount[]>([])
  const [accFormOpen, setAccFormOpen] = useState(false)
  const [accEditing, setAccEditing] = useState<CashAccount | null>(null)
  const [accName, setAccName] = useState('')
  const [accType, setAccType] = useState('bank')
  const [accBusy, setAccBusy] = useState(false)
  const [accNo, setAccNo] = useState('')
  const [accBank, setAccBank] = useState('')
  const [accBranch, setAccBranch] = useState('')
  const [accIban, setAccIban] = useState('')
  const [accCard, setAccCard] = useState('')
  const [accNotes, setAccNotes] = useState('')
  const [adjAccount, setAdjAccount] = useState<CashAccount | null>(null)
  const [adjActual, setAdjActual] = useState(0)
  const [adjReason, setAdjReason] = useState('')
  const [adjDate, setAdjDate] = useState(todayISO())
  const [accError, setAccError] = useState<string | null>(null)
  const [pendingAccountDelete, setPendingAccountDelete] = useState<CashAccount | null>(null)
  const [accMessage, setAccMessage] = useState<string | null>(null)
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

  // مغایرت‌گیری صورت‌حساب بانکی
  const [recAccountId, setRecAccountId] = useState('')
  const [recDate, setRecDate] = useState('')
  const [recLines, setRecLines] = useState('')
  const [recUseClosing, setRecUseClosing] = useState(false)
  const [recClosing, setRecClosing] = useState(0)
  const [recBusy, setRecBusy] = useState(false)
  const [recError, setRecError] = useState<string | null>(null)
  const [recResult, setRecResult] = useState<ReconcileResult | null>(null)

  function normalizeDigits(text: string): string {
    return text.replace(/[۰-۹]/g, (d) => String('۰۱۲۳۴۵۶۷۸۹'.indexOf(d)))
  }

  async function submitReconcile(e: React.FormEvent) {
    e.preventDefault()
    if (!recAccountId) {
      setRecError('حساب بانکی را انتخاب کنید')
      return
    }
    if (!recDate) {
      setRecError('تاریخ صورت‌حساب را انتخاب کنید')
      return
    }
    const lines: { date: string; amount: number; description?: string }[] = []
    const rawLines = recLines.split('\n').map((l) => l.trim()).filter(Boolean)
    for (let i = 0; i < rawLines.length; i++) {
      const parts = normalizeDigits(rawLines[i]).split(/[,\t]/).map((p) => p.trim())
      if (parts.length < 2) {
        setRecError(`ردیف ${i + 1} صورت‌حساب باید حداقل «تاریخ,مبلغ» داشته باشد`)
        return
      }
      if (!/^\d{4}-\d{2}-\d{2}$/.test(parts[0])) {
        setRecError(`تاریخ ردیف ${i + 1} باید به شکل YYYY-MM-DD باشد`)
        return
      }
      const amount = Number(parts[1])
      if (!Number.isInteger(amount) || amount === 0) {
        setRecError(`مبلغ ردیف ${i + 1} باید عدد صحیح و غیرصفر باشد (واریز مثبت، برداشت منفی)`)
        return
      }
      lines.push({ date: parts[0], amount, description: parts[2] ?? '' })
    }
    if (lines.length === 0) {
      setRecError('حداقل یک ردیف صورت‌حساب وارد کنید')
      return
    }
    setRecBusy(true)
    setRecError(null)
    setRecResult(null)
    try {
      const res = await api.reconcileAccount(recAccountId, {
        statementDate: recDate,
        closingBalance: recUseClosing ? recClosing : undefined,
        lines,
      })
      setRecResult(res)
    } catch (err) {
      setRecError((err as Error).message)
    } finally {
      setRecBusy(false)
    }
  }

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

  async function saveAccount() {
    if (!accName.trim()) {
      setAccError('نام حساب الزامی است')
      return
    }
    setAccBusy(true)
    setAccError(null)
    setAccMessage(null)
    try {
      const details = {
        accountNo: accNo.trim(),
        bankName: accBank.trim(),
        branch: accBranch.trim(),
        iban: accIban.trim(),
        cardNo: accCard.trim(),
        notes: accNotes.trim(),
      }
      if (accEditing) {
        await api.updateCashAccount(accEditing.id, {
          name: accName.trim(),
          accountType: accType,
          ...details,
        })
        setAccMessage('حساب به‌روز شد')
      } else {
        await api.createCashAccount({ name: accName.trim(), accountType: accType, ...details })
        setAccMessage('حساب ثبت شد')
      }
      setAccFormOpen(false)
      setAccEditing(null)
      setAccName('')
      setAccNo('')
      setAccBank('')
      setAccBranch('')
      setAccIban('')
      setAccCard('')
      setAccNotes('')
      reload()
    } catch (err) {
      setAccError((err as Error).message)
    } finally {
      setAccBusy(false)
    }
  }

  async function activateAccount(a: CashAccount) {
    setAccError(null)
    setAccMessage(null)
    try {
      await api.updateCashAccount(a.id, { isActive: true })
      setAccMessage(`حساب «${a.name}» فعال شد`)
      reload()
    } catch (err) {
      setAccError((err as Error).message)
    }
  }

  async function saveAdjustment() {
    if (!adjAccount) return
    setAccBusy(true)
    setAccError(null)
    setAccMessage(null)
    try {
      const a = await api.adjustCashBalance(adjAccount.id, {
        actualBalance: adjActual,
        reason: adjReason.trim(),
        financialDate: adjDate,
      })
      setAccMessage(`مانده «${a.name}» به ${rial(a.balance)} تعدیل شد`)
      setAdjAccount(null)
      setAdjReason('')
      reload()
    } catch (err) {
      setAccError((err as Error).message)
    } finally {
      setAccBusy(false)
    }
  }

  async function deactivateAccount(a: CashAccount) {
    setAccError(null)
    setAccMessage(null)
    try {
      await api.updateCashAccount(a.id, { isActive: false })
      setAccMessage(`حساب «${a.name}» غیرفعال شد`)
      reload()
    } catch (err) {
      setAccError((err as Error).message)
    }
  }

  async function removeAccount(a: CashAccount) {
    setAccError(null)
    setAccMessage(null)
    try {
      await api.deleteCashAccount(a.id)
      setAccMessage(`حساب «${a.name}» حذف شد`)
      reload()
    } catch (err) {
      setAccError((err as Error).message)
    }
  }

  return (
    <div className="stack cash-page">
      <PageHelp
        title="صندوق و بانک"
        can={[
          "ماندهٔ هر صندوق/بانک و کل موجودی نقدی را در بالای صفحه می‌بینید و حساب جدید اضافه، ویرایش، غیرفعال یا حذف می‌کنید.",
          "«ثبت دریافت» و «ثبت پرداخت» وجه را با تخصیص به طلب/بدهی طرف حساب یا به‌صورت پیش‌دریافت/پیش‌پرداخت ثبت می‌کنند.",
          "«انتقال و تسویه کارت‌خوان» پول را بین حساب‌ها جابه‌جا می‌کند و کارمزد کارت‌خوان را به هزینه بانکی می‌برد.",
          "«تعدیل مانده» مانده واقعی شمارش‌شده را با سند تعدیل جایگزین می‌کند و «مغایرت‌گیری بانکی» ردیف‌های صورت‌حساب را با دفتر تطبیق می‌دهد.",
        ]}
        inputs={[
          "مانده‌ها از فروش نقدی، دریافت/پرداخت‌ها، هزینه‌ها، چک‌های وصول‌شده، انتقال‌ها و تعدیل‌ها می‌آید.",
          "طرف حساب‌ها از بخش طرف حساب‌ها و ماندهٔ طلب/بدهی آن‌ها از فروش و خرید نسیه می‌آید.",
        ]}
        outputs={[
          "دریافت/پرداخت طلب یا بدهی طرف حساب را تسویه می‌کند و مازاد آن پیش‌دریافت/پیش‌پرداخت می‌سازد.",
          "هزینه‌ها از همین حساب‌ها پرداخت می‌شوند و چک‌های وصول/تسویه‌شده به حساب بانکی می‌آیند.",
          "انتقال و تسویه کارت‌خوان فقط بین حساب‌ها جابه‌جا می‌کند؛ کارمزد به هزینهٔ بانکی می‌رود.",
          "مغایرت‌گیری بانکی فقط‌خواندنی است و سندی نمی‌سازد؛ همهٔ گردش‌ها در گزارش جریان نقدی و ترازنامه دیده می‌شود.",
        ]}
        note="حساب دارای مانده یا سابقه تراکنش حذف نمی‌شود؛ فقط غیرفعال می‌شود."
      />
      <section className="panel cash-account-ledger">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>صندوق و بانک</h2>
          <button
            className="primary"
            title="افزودن حساب صندوق یا بانک جدید"
            onClick={() => {
              setAccEditing(null)
              setAccName('')
              setAccType('bank')
              setAccNo('')
              setAccBank('')
              setAccBranch('')
              setAccIban('')
              setAccCard('')
              setAccNotes('')
              setAccFormOpen((v) => !v)
            }}
          >
            {accFormOpen ? 'بستن' : 'حساب جدید'}
          </button>
        </div>

        {adjAccount && (
          <form
            className="stack form-grid"
            style={{ marginTop: 10 }}
            onSubmit={(e) => {
              e.preventDefault()
              void saveAdjustment()
            }}
          >
            <div className="form-row">
              <strong style={{ minWidth: 160 }}>تعدیل مانده: {adjAccount.name}</strong>
              <label className="inline-label">
                مانده واقعی (ریال)
                <AmountInput
                  value={adjActual}
                  onChange={setAdjActual}
                  max={999999999999}
                  placeholder="مانده شمارش‌شده"
                  ariaLabel="مانده واقعی"
                />
              </label>
              <label className="inline-label">
                تاریخ
                <JalaliDateInput value={adjDate} onChange={setAdjDate} label="" />
              </label>
              <input
                className="grow"
                placeholder="علت تعدیل (مثلاً شمارش صندوق)"
                value={adjReason}
                onChange={(e) => setAdjReason(e.target.value)}
              />
              <button className="primary" type="submit" disabled={accBusy}>
                {accBusy ? 'در حال ثبت…' : 'ثبت تعدیل'}
              </button>
              <button type="button" className="ghost" onClick={() => setAdjAccount(null)}>
                انصراف
              </button>
            </div>
          </form>
        )}

        {accFormOpen && (
          <form
            className="stack form-grid"
            style={{ marginTop: 10 }}
            onSubmit={(e) => {
              e.preventDefault()
              void saveAccount()
            }}
          >
            <div className="form-row">
              <input
                className="grow"
                placeholder="نام حساب (مثلاً بانک ملت شعبه مرکزی)"
                value={accName}
                onChange={(e) => setAccName(e.target.value)}
              />
              <select value={accType} onChange={(e) => setAccType(e.target.value)}>
                <option value="cash">صندوق نقدی</option>
                <option value="pos">کارت‌خوان</option>
                <option value="bank">حساب بانکی</option>
              </select>
              <input
                placeholder="شماره حساب"
                dir="ltr"
                value={accNo}
                onChange={(e) => setAccNo(e.target.value)}
              />
              <input
                placeholder="نام بانک"
                value={accBank}
                onChange={(e) => setAccBank(e.target.value)}
              />
            </div>
            <div className="form-row">
              <input
                placeholder="شعبه"
                value={accBranch}
                onChange={(e) => setAccBranch(e.target.value)}
              />
              <input
                className="grow"
                placeholder="شبا (IR...)"
                dir="ltr"
                value={accIban}
                onChange={(e) => setAccIban(e.target.value)}
              />
              <input
                placeholder="شماره کارت"
                dir="ltr"
                value={accCard}
                onChange={(e) => setAccCard(e.target.value)}
              />
            </div>
            <div className="form-row">
              <input
                className="grow"
                placeholder="توضیحات (اختیاری)"
                value={accNotes}
                onChange={(e) => setAccNotes(e.target.value)}
              />
              <button className="primary" type="submit" disabled={accBusy}>
                {accBusy ? 'در حال ذخیره…' : accEditing ? 'ذخیره تغییرات' : 'ثبت حساب'}
              </button>
              <button type="button" className="ghost" onClick={() => setAccFormOpen(false)}>
                انصراف
              </button>
            </div>
          </form>
        )}

        {accounts.length === 0 ? (
          <p className="muted">حسابی ثبت نشده است.</p>
        ) : (
          <table style={{ marginTop: 10 }}>
            <thead>
              <tr>
                <th>نام</th>
                <th>نوع</th>
                <th>حساب دفتر کل</th>
                <th>جزئیات</th>
                <th>مانده</th>
                <th>وضعیت</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {accounts.map((a) => (
                <tr key={a.id}>
                  <td>{a.name}</td>
                  <td>{TYPE_LABEL[a.type] ?? a.type}</td>
                  <td dir="ltr">{a.accountCode}</td>
                  <td className="muted" style={{ fontSize: '0.8rem' }}>
                    {[a.bankName, a.accountNo && `حساب ${a.accountNo}`, a.branch && `شعبه ${a.branch}`]
                      .filter(Boolean)
                      .join(' · ') || '—'}
                  </td>
                  <td>{rial(a.balance)}</td>
                  <td>
                    <span className={a.isActive ? 'badge ok' : 'badge warn'}>
                      {a.isActive ? 'فعال' : 'غیرفعال'}
                    </span>
                  </td>
                  <td>
                    <button
                      className="ghost"
                      title="ویرایش نام و نوع حساب"
                      onClick={() => {
                        setAccEditing(a)
                        setAccName(a.name)
                        setAccType(a.type)
                        setAccNo(a.accountNo ?? '')
                        setAccBank(a.bankName ?? '')
                        setAccBranch(a.branch ?? '')
                        setAccIban(a.iban ?? '')
                        setAccCard(a.cardNo ?? '')
                        setAccNotes(a.notes ?? '')
                        setAccFormOpen(true)
                      }}
                    >
                      ویرایش
                    </button>
                    {a.isActive ? (
                      <button
                        className="ghost"
                        title="غیرفعال‌سازی حساب (اسناد گذشته دست‌نخورده می‌مانند)"
                        onClick={() => void deactivateAccount(a)}
                      >
                        غیرفعال
                      </button>
                    ) : (
                      <button
                        className="ghost"
                        title="فعال‌کردن دوبارهٔ حساب"
                        onClick={() => void activateAccount(a)}
                      >
                        فعال‌سازی
                      </button>
                    )}
                    <button
                      className="ghost"
                      title="ثبت مانده واقعی و صدور سند تعدیل"
                      onClick={() => {
                        setAccFormOpen(false)
                        setAdjAccount(a)
                        setAdjActual(a.balance)
                        setAdjReason('')
                        setAdjDate(todayISO())
                      }}
                    >
                      تعدیل مانده
                    </button>
                    <button
                      className="ghost"
                      title="حذف کامل حساب (فقط بدون مانده و بدون تراکنش)"
                      onClick={() => setPendingAccountDelete(a)}
                    >
                      حذف
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {accError && <div className="alert error">{accError}</div>}
        {accMessage && <div className="alert ok">{accMessage}</div>}
      </section>

      <section className="panel cash-entry-panel">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>{mode === 'receipt' ? 'ثبت دریافت' : 'ثبت پرداخت'}</h2>
          <button className="primary" type="submit" form="cash-move-form" disabled={busy}>
            {busy ? 'در حال ثبت…' : 'ثبت'}
          </button>
        </div>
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
        <form id="cash-move-form" onSubmit={submit} className="stack form-grid">
          <div className="form-row">
            <label className="inline-label">
              صندوق/حساب
              <select value={accountId} onChange={(e) => setAccountId(e.target.value)}>
                {accounts
                  .filter((a) => a.isActive)
                  .map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
              </select>
            </label>
            <label className="inline-label">
              طرف حساب
              <select value={contactId} onChange={(e) => setContactId(e.target.value)}>
                <option value="">— انتخاب کنید —</option>
                {contacts.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="inline-label">
              تاریخ
              <JalaliDateInput value={date} onChange={setDate} label="" />
            </label>
            <label className="inline-label">
              مبلغ (ریال)
              <AmountInput
                value={amount}
                onChange={setAmount}
                max={999999999999}
                placeholder="۰ تا ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹"
                ariaLabel="مبلغ"
              />
            </label>
          </div>
          <div className="form-row">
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
          مبلغی که به سند بدهی/طلب مشخصی تخصیص نیابد، به‌صورت پیش‌دریافت یا پیش‌پرداخت ثبت می‌شود.
        </p>
      </section>

      <section className="panel cash-transfer-panel">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>انتقال و تسویه کارت‌خوان</h2>
          <button className="primary" type="submit" form="cash-transfer-form" disabled={busy}>
            {busy ? 'در حال ثبت…' : 'ثبت'}
          </button>
        </div>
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
        <form id="cash-transfer-form" onSubmit={submitMove} className="stack form-grid">
          <div className="form-row">
            <label className="inline-label">
              از
              <select value={fromId} onChange={(e) => setFromId(e.target.value)}>
                {accounts
                  .filter((a) => a.isActive)
                  .map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
              </select>
            </label>
            <label className="inline-label">
              به
              <select value={toId} onChange={(e) => setToId(e.target.value)}>
                {accounts
                  .filter((a) => a.isActive)
                  .map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))}
              </select>
            </label>
            <label className="inline-label">
              تاریخ
              <JalaliDateInput value={date} onChange={setDate} label="" />
            </label>
            <label className="inline-label">
              مبلغ (ریال)
              <AmountInput
                value={moveAmount}
                onChange={setMoveAmount}
                max={999999999999}
                placeholder="۰ تا ۹۹۹٬۹۹۹٬۹۹۹٬۹۹۹"
                ariaLabel="مبلغ انتقال"
              />
            </label>
            {moveMode === 'pos' && (
              <label className="inline-label">
                کارمزد
                <AmountInput
                  value={fee}
                  onChange={setFee}
                  max={999999999999}
                  placeholder="۰"
                  ariaLabel="کارمزد"
                />
              </label>
            )}
          </div>
        </form>
        {moveError && <div className="alert error">{moveError}</div>}
        {moveMessage && <div className="alert ok">{moveMessage}</div>}
        <p className="muted">
          انتقال بین صندوق و بانک اثر درآمد/هزینه ندارد؛ کارمزد تسویه کارت‌خوان به حساب هزینه بانکی می‌رود.
        </p>
      </section>

      <section className="panel cash-reconciliation-panel">
        <div className="section-heading"><h2>مغایرت‌گیری بانکی</h2><button className="primary" type="submit" form="bank-reconciliation-form" disabled={recBusy}>{recBusy ? 'در حال تطبیق…' : 'تطبیق صورت‌حساب'}</button></div>
        <p className="muted">
          ردیف‌های صورت‌حساب بانک را به شکل «تاریخ,مبلغ,شرح» (هر ردیف یک خط؛ واریز مثبت، برداشت منفی)
          وارد کنید. تطبیق فقط‌خواندنی است و سندی نمی‌سازد.
        </p>
        <form id="bank-reconciliation-form" onSubmit={submitReconcile} className="stack">
          <div className="row recon-row">
            <select
              className="recon-account"
              aria-label="حساب مغایرت‌گیری"
              value={recAccountId}
              onChange={(e) => setRecAccountId(e.target.value)}
            >
              <option value="">حساب</option>
              {accounts
                .filter((a) => a.isActive)
                .map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
            </select>
            <JalaliDateInput
              value={recDate}
              onChange={setRecDate}
              label=""
              placeholder="تاریخ صورت‌حساب"
              className="recon-date"
            />
            <label className="check-chip">
              <input
                type="checkbox"
                checked={recUseClosing}
                onChange={(e) => setRecUseClosing(e.target.checked)}
              />
              مانده پایان صورت‌حساب
            </label>
            {recUseClosing && (
              <AmountInput
                value={recClosing}
                onChange={setRecClosing}
                max={999999999999}
                placeholder="مانده پایان صورت‌حساب"
                ariaLabel="مانده پایان صورت‌حساب"
              />
            )}
          </div>
          <textarea
            aria-label="ردیف‌های صورت‌حساب"
            rows={4}
            placeholder={'2026-06-15,100000,واریز مشتری\n2026-06-16,-40000,برداشت'}
            value={recLines}
            onChange={(e) => setRecLines(e.target.value)}
            dir="ltr"
          />
          {recError && <div className="alert error">{recError}</div>}
        </form>
        {recResult && (
          <div className="stack" style={{ marginTop: 12 }}>
            <div className="totals">
              <div>
                مانده دفتری: <strong>{rial(recResult.bookBalance)}</strong>
              </div>
              <div>
                جمع صورت‌حساب: <strong>{rial(recResult.statementTotal)}</strong>
              </div>
              {recResult.hasClosingBalance && (
                <div>
                  اختلاف با مانده پایان صورت‌حساب:{' '}
                  <strong className={recResult.difference === 0 ? undefined : 'warn'}>
                    {rial(recResult.difference)}
                  </strong>
                </div>
              )}
              <div>
                تطبیق‌خورده: <strong>{recResult.matched.length}</strong> — فقط صورت‌حساب:{' '}
                <strong>{recResult.statementOnly.length}</strong> — فقط دفتر:{' '}
                <strong>{recResult.bookOnly.length}</strong>
              </div>
            </div>
            {recResult.matched.length > 0 && (
              <>
                <h3>اقلام تطبیق‌خورده</h3>
                <table className="inner">
                  <thead>
                    <tr>
                      <th>تاریخ صورت‌حساب</th>
                      <th>مبلغ</th>
                      <th>شرح صورت‌حساب</th>
                      <th>تاریخ دفتر</th>
                      <th>شرح دفتر</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recResult.matched.map((m, i) => (
                      <tr key={`${m.transactionId}-${i}`}>
                        <td>{gregorianToJalali(m.date)}</td>
                        <td>{rial(m.amount)}</td>
                        <td>{m.description || '—'}</td>
                        <td>{gregorianToJalali(m.bookDate)}</td>
                        <td>{m.bookDescription || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </>
            )}
            {recResult.statementOnly.length > 0 && (
              <>
                <h3>فقط در صورت‌حساب (در دفتر ثبت نشده)</h3>
                <table className="inner">
                  <thead>
                    <tr>
                      <th>تاریخ</th>
                      <th>مبلغ</th>
                      <th>شرح</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recResult.statementOnly.map((l, i) => (
                      <tr key={i}>
                        <td>{gregorianToJalali(l.date)}</td>
                        <td>{rial(l.amount)}</td>
                        <td>{l.description || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </>
            )}
            {recResult.bookOnly.length > 0 && (
              <>
                <h3>فقط در دفتر (در صورت‌حساب نیست)</h3>
                <table className="inner">
                  <thead>
                    <tr>
                      <th>تاریخ</th>
                      <th>مبلغ</th>
                      <th>نوع</th>
                      <th>شرح</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recResult.bookOnly.map((l) => (
                      <tr key={l.transactionId}>
                        <td>{gregorianToJalali(l.date)}</td>
                        <td>{rial(l.amount)}</td>
                        <td>{l.type}</td>
                        <td>{l.description || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </>
            )}
          </div>
        )}
      </section>
      {pendingAccountDelete && (
        <ConfirmDialog
          title="حذف حساب"
          message={`حساب «${pendingAccountDelete.name}» برای همیشه حذف شود؟`}
          confirmLabel="حذف"
          danger
          onConfirm={() => { const a = pendingAccountDelete; setPendingAccountDelete(null); void removeAccount(a) }}
          onCancel={() => setPendingAccountDelete(null)}
        />
      )}
    </div>
  )
}
