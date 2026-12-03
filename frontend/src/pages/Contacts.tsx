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

  useEffect(() => {
    api
      .contacts()
      .then(setRows)
      .catch((e: Error) => setError(e.message))
  }, [])

  async function loadBalance(id: string) {
    try {
      const bal = await api.contactBalance(id)
      setBalances((prev) => ({ ...prev, [id]: bal }))
    } catch (err) {
      setError((err as Error).message)
    }
  }

  if (error) return <div className="alert error">{error}</div>

  return (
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
  )
}
