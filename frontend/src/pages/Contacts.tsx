import PageHelp from '../components/PageHelp'
import ConfirmDialog from '../components/ConfirmDialog'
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
  const [groupFilter, setGroupFilter] = useState<string>('all')
  const [selected, setSelected] = useState<Contact | null>(null)
  const [editBusy, setEditBusy] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [eName, setEName] = useState('')
  const [eType, setEType] = useState('individual')
  const [eRoles, setERoles] = useState<string[]>([])
  const [ePhone, setEPhone] = useState('')
  const [eMobile, setEMobile] = useState('')
  const [eNationalId, setENationalId] = useState('')
  const [eAddress, setEAddress] = useState('')
  const [eNotes, setENotes] = useState('')

  // فرم شخص جدید
  const [name, setName] = useState('')
  const [type, setType] = useState('individual')
  const [roles, setRoles] = useState<string[]>(['customer'])
  const [phone, setPhone] = useState('')
  const [mobile, setMobile] = useState('')
  const [nationalId, setNationalId] = useState('')
  const [address, setAddress] = useState('')
  const [notes, setNotes] = useState('')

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
        notes: notes.trim() || undefined,
      })
      setMessage(`«${name.trim()}» ثبت شد`)
      setName('')
      setPhone('')
      setMobile('')
      setNationalId('')
      setAddress('')
      setNotes('')
      setRoles(['customer'])
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  function openContact(c: Contact) {
    setSelected(c)
    setEName(c.name)
    setEType(c.type || 'individual')
    setERoles(c.roles ?? [])
    setEPhone(c.phone ?? '')
    setEMobile(c.mobile ?? '')
    setENationalId(c.nationalId ?? '')
    setEAddress(c.address ?? '')
    setENotes(c.notes ?? '')
    void loadBalance(c.id)
  }

  function toggleEditRole(role: string) {
    setERoles((prev) => (prev.includes(role) ? prev.filter((r) => r !== role) : [...prev, role]))
  }

  async function saveContact() {
    if (!selected) return
    if (!eName.trim()) {
      setError('نام طرف حساب الزامی است')
      return
    }
    if (eRoles.length === 0) {
      setError('حداقل یک نقش انتخاب کنید')
      return
    }
    setEditBusy(true)
    setError(null)
    try {
      const c = await api.updateContact(selected.id, {
        name: eName.trim(),
        type: eType,
        roles: eRoles,
        phone: ePhone.trim(),
        mobile: eMobile.trim(),
        nationalId: eNationalId.trim(),
        address: eAddress.trim(),
        notes: eNotes.trim(),
      })
      setSelected(c)
      setMessage(`«${c.name}» به‌روز شد`)
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setEditBusy(false)
    }
  }

  async function removeContact() {
    if (!selected) return
    setEditBusy(true)
    try {
      await api.deleteContact(selected.id)
      setMessage(`«${selected.name}» حذف شد`)
      setSelected(null)
      reload()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setEditBusy(false)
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
    <div className="stack contacts-page">
      <PageHelp
        title="طرف حساب‌ها"
        can={[
          "طرف حساب را با نام، نوع حقیقی/حقوقی و نقش (مشتری، تأمین‌کننده، ...) ثبت کنید.",
          "با چیپ‌های نقش فهرست را گروه‌بندی و فیلتر کنید.",
          "با کلیک روی هر ردیف اطلاعات، نقش‌ها و مانده را ویرایش کنید یا طرف حساب را غیرفعال/حذف کنید.",
        ]}
        affectedBy={[
          "فروش و خرید: فاکتورها و پرداخت/دریافت، مانده و بدهی طرف حساب را می‌سازند.",
          "صندوق و بانک و چک‌ها: دریافت/پرداخت و چک‌ها مانده طرف حساب را تغییر می‌دهند.",
        ]}
        affects={[
          "طرف حساب فعال برای فروش نسیه، خرید نسیه، چک و تخصیص دریافت/پرداخت لازم است.",
          "غیرفعال‌سازی مانع استفادهٔ جدید می‌شود ولی اسناد گذشته دست‌نخورده می‌ماند.",
        ]}
      />
      <section className="panel">
        <div className="row" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
          <h2 style={{ margin: 0 }}>طرف حساب جدید</h2>
          <button
            className="primary"
            type="submit"
            form="contact-create-form"
            disabled={busy}
            title="ثبت طرف حساب جدید"
          >
            {busy ? 'در حال ثبت…' : 'ثبت'}
          </button>
        </div>
        <form id="contact-create-form" onSubmit={createContact} className="stack form-grid">
          <div className="form-row">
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
          </div>
          <div className="form-row">
            <input
              placeholder="کد ملی (اختیاری)"
              dir="ltr"
              value={nationalId}
              onChange={(e) => setNationalId(e.target.value)}
            />
            <input
              className="grow"
              placeholder="نشانی (اختیاری)"
              value={address}
              onChange={(e) => setAddress(e.target.value)}
            />
            <input
              className="grow"
              placeholder="توضیحات (اختیاری)"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
            />
          </div>
          <div className="form-row">
            {Object.entries(ROLE_LABEL).map(([role, label]) => {
              const active = roles.includes(role)
              return (
                <label key={role} className={active ? 'role-chip active' : 'role-chip'}>
                  <input
                    type="checkbox"
                    checked={active}
                    onChange={() => toggleRole(role)}
                  />
                  <span className="role-check" aria-hidden="true">{active ? '✓' : ''}</span>
                  <span>{label}</span>
                </label>
              )
            })}
          </div>
        </form>
        {error && <div className="alert error">{error}</div>}
        {message && <div className="alert ok">{message}</div>}
      </section>

      <section className="panel">
        <h2>طرف حساب‌ها ({rows.length})</h2>
        <div className="chips">
          <button
            className={groupFilter === 'all' ? 'chip active' : 'chip'}
            onClick={() => setGroupFilter('all')}
          >
            همه ({rows.length})
          </button>
          {Object.entries(ROLE_LABEL).map(([role, label]) => {
            const count = rows.filter((c) => (c.roles ?? []).includes(role)).length
            return (
              <button
                key={role}
                className={groupFilter === role ? 'chip active' : 'chip'}
                onClick={() => setGroupFilter(role)}
              >
                {label} ({count})
              </button>
            )
          })}
        </div>

        {rows.length === 0 ? (
          <p className="muted">هنوز شخصی ثبت نشده است.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>نام</th>
                <th>نقش</th>
                <th>همراه</th>
                <th>مانده</th>
              </tr>
            </thead>
            <tbody>
              {rows
                .filter((c) => groupFilter === 'all' || (c.roles ?? []).includes(groupFilter))
                .map((c) => {
                  const bal = balances[c.id]
                  return (
                    <tr
                      key={c.id}
                      className={selected?.id === c.id ? 'clickable selected' : 'clickable'}
                      onClick={() => openContact(c)}
                      title="کلیک برای ویرایش یا حذف"
                    >
                      <td>{c.name}</td>
                      <td>
                        {(c.roles ?? []).map((r) => (
                          <span key={r} className="badge ok" style={{ marginInlineEnd: 4 }}>
                            {ROLE_LABEL[r] ?? r}
                          </span>
                        ))}
                      </td>
                      <td dir="ltr">{c.mobile || <span className="muted">—</span>}</td>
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
                    </tr>
                  )
                })}
            </tbody>
          </table>
        )}
      </section>

      {selected && (
        <section className="panel" title="ویرایش یا حذف طرف حساب">
          <div className="row" style={{ justifyContent: 'space-between' }}>
            <h2>ویرایش طرف حساب — {selected.name}</h2>
            <div className="row">
              <button type="button" className="ghost" onClick={() => setSelected(null)}>
                بستن
              </button>
              <button
                type="button"
                className="ghost"
                disabled={editBusy}
                title="طرف حساب غیرفعال می‌شود؛ اسناد گذشته دست‌نخورده می‌مانند"
                onClick={() => setConfirmDelete(true)}
              >
                حذف طرف حساب
              </button>
              <button className="primary" type="submit" form="contact-edit-form" disabled={editBusy}>
                {editBusy ? 'در حال ذخیره…' : 'ذخیره تغییرات'}
              </button>
            </div>
          </div>
          <form
            id="contact-edit-form"
            className="stack"
            onSubmit={(e) => {
              e.preventDefault()
              void saveContact()
            }}
          >
            <div className="row">
              <input
                className="grow"
                placeholder="نام"
                value={eName}
                onChange={(e) => setEName(e.target.value)}
              />
              <select value={eType} onChange={(e) => setEType(e.target.value)}>
                <option value="individual">شخص حقیقی</option>
                <option value="organization">شخص حقوقی</option>
              </select>
              <input placeholder="تلفن" value={ePhone} onChange={(e) => setEPhone(e.target.value)} />
              <input
                placeholder="همراه"
                inputMode="tel"
                value={eMobile}
                onChange={(e) => setEMobile(e.target.value)}
              />
              <input
                placeholder="کد ملی"
                value={eNationalId}
                onChange={(e) => setENationalId(e.target.value)}
              />
            </div>
            <div className="row">
              <input
                className="grow"
                placeholder="نشانی"
                value={eAddress}
                onChange={(e) => setEAddress(e.target.value)}
              />
              <input
                className="grow"
                placeholder="توضیحات"
                value={eNotes}
                onChange={(e) => setENotes(e.target.value)}
              />
            </div>
            <div className="row">
              {Object.entries(ROLE_LABEL).map(([role, label]) => {
                const active = eRoles.includes(role)
                return (
                  <label key={role} className={active ? 'role-chip active' : 'role-chip'}>
                    <input
                      type="checkbox"
                      checked={active}
                      onChange={() => toggleEditRole(role)}
                    />
                    <span className="role-check" aria-hidden="true">{active ? '✓' : ''}</span>
                    <span>{label}</span>
                  </label>
                )
              })}
            </div>
          </form>
        </section>
      )}
      {confirmDelete && selected && (
        <ConfirmDialog
          title="حذف طرف حساب"
          message={`طرف حساب «${selected.name}» حذف شود؟ اسناد مالی گذشته دست‌نخورده می‌مانند.`}
          confirmLabel="حذف"
          danger
          onConfirm={() => { setConfirmDelete(false); void removeContact() }}
          onCancel={() => setConfirmDelete(false)}
        />
      )}
    </div>
  )
}
