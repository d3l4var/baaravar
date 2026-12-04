import { useEffect, useState } from 'react'
import { api, rial, type Contact, type ContactBalance } from '../api'

const ROLE_LABEL: Record<string, string> = {
  customer: 'مشتری',
  supplier: 'تأمین‌کننده',
  employee: 'کارمند',
  other: 'سایر',
}

export default function Contacts() {
  const [rows, setRows] = useState<Contact[]>([])
  const [balances, setBalances] = useState<Record<string, ContactBalance>>({})
  const [error, setError] = useState<string | null>(null)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // فرم شخص جدید
  const [name, setName] = useState('')
  const [type, setType] = useState('individual')
  const [roles, setRoles] = useState<string[]>(['customer'])
  const [phone, setPhone] = useState('')
  const [mobile, setMobile] = useState('')
  const [nationalId, setNationalId] = useState('')
  const [address, setAddress] = useState('')

  function reload() {
    api
      .contacts()
      .then((list) => setRows(Array.isArray(list) ? list : []))
      .catch((e: Error) => setError(e.message))
  }

  useEffect(() => {
    reload()
  }, [])

  function toggleRole(role: string) {
    setRoles((prev) =>
      prev.includes(role) ? prev.filter((r) => r !== role) : [...prev, role],
    )
  }

  async function createContact(e: React.FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      setError('نام طرف حساب الزامی است')
      return
    }
    if (roles.length === 0) {
      setError('حداقل یک نقش انتخاب کنید')
      return
    }
    setBusy(true)
    setError(null)
    setMessage(null)
    try {
      await api.createContact({
        name: name.trim(),
        type,
        roles,
        phone: phone.trim() || undefined,
        mobile: mobile.trim() || undefined,
        nationalId: nationalId.trim() || undefined,
        address: address.trim() || undefined,
      })
      setMessage(`«${name.trim()}» ثبت شد`)
      setName('')
      setPhone('')
      setMobile('')
      setNationalId('')
      setAddress('')
      setRoles(['customer'])
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function loadBalance(id: string) {
    try {
      const bal = await api.contactBalance(id)
      setBalances((prev) => ({ ...prev, [id]: bal }))
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <div className="stack">
      <section className="panel">
        <h2>طرف حساب جدید</h2>
        <form onSubmit={createContact} className="stack">
          <div className="row">
            <input
              className="grow"
              placeholder="نام شخص یا فروشگاه"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <select value={type} onChange={(e) => setType(e.target.value)}>
              <option value="individual">شخص حقیقی</option>
              <option value="organization">شخص حقوقی</option>
            </select>
            <input
              placeholder="تلفن (اختیاری)"
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
            />
            <input
              placeholder="همراه (برای اعلان کمبود موجودی)"
              value={mobile}
              onChange={(e) => setMobile(e.target.value)}
            />
            <input
              placeholder="کد ملی (اختیاری)"
              value={nationalId}
              onChange={(e) => setNationalId(e.target.value)}
            />
          </div>
          <div className="row">
            <input
              className="grow"
              placeholder="نشانی (اختیاری)"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
            />
          </div>
          <div className="row">
            {Object.entries(ROLE_LABEL).map(([role, label]) => (
              <label key={role}>
                <input
                  type="checkbox"
                  checked={roles.includes(role)}
                  onChange={() => toggleRole(role)}
                />{' '}
                {label}
              </label>
            ))}
            <button className="primary" type="submit" disabled={busy}>
              {busy ? 'در حال ثبت…' : 'ثبت'}
            </button>
          </div>
        </form>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel">
      <h2>طرف حساب‌ها</h2>
      {rows.length === 0 ? (
        <p className="muted">هنوز شخصی ثبت نشده است.</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th>نام</th>
              <th>نقش</th>
              <th>مانده</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {rows.map((c) => {
              const bal = balances[c.id]
              return (
                <tr key={c.id}>
                  <td>{c.name}</td>
                  <td>
                    {c.roles.map((r) => (
                      <span key={r} className="badge ok" style={{ marginInlineEnd: 4 }}>
                        {ROLE_LABEL[r] ?? r}
                      </span>
                    ))}
                  </td>
                  <td>
                    {bal ? (
                      bal.net === 0 ? (
                        <span className="muted">تسویه</span>
                      ) : bal.net > 0 ? (
                        <span className="warn">طلب {rial(bal.net)}</span>
                      ) : (
                        <span className="bad">بدهی {rial(-bal.net)}</span>
                      )
                    ) : (
                      <span className="muted">—</span>
                    )}
                  </td>
                  <td>
                    <button className="ghost" onClick={() => loadBalance(c.id)}>
                      نمایش مانده
                    </button>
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
