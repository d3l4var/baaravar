import { useEffect, useState } from 'react'
import { api, rial, type StockRow } from '../api'

export default function Products() {
  const [rows, setRows] = useState<StockRow[]>([])
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    api
      .stock()
      .then(setRows)
      .catch((e: Error) => setError(e.message))
  }, [])

  if (error) return <div className="alert error">{error}</div>

  return (
    <section className="panel">
      <h2>موجودی کالاها</h2>
      {rows.length === 0 ? (
        <p className="muted">هنوز کالایی ثبت نشده است.</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th>کد</th>
              <th>نام</th>
              <th>موجودی</th>
              <th>ارزش</th>
              <th>وضعیت</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.productId}>
                <td>{r.sku}</td>
                <td>{r.name}</td>
                <td className={r.quantity < 0 ? 'bad' : undefined}>{r.quantity}</td>
                <td>{rial(r.value)}</td>
                <td>
                  {r.belowMin ? (
                    <span className="badge warn">زیر حداقل</span>
                  ) : (
                    <span className="badge ok">عادی</span>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
