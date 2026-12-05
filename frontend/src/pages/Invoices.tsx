import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type PurchaseDetail,
  type PurchaseListItem,
  type SaleListItem,
} from '../api'
import { gregorianToJalali } from '../jalali'

const STATUS_LABEL: Record<string, string> = {
  posted: 'قطعی',
  draft: 'پیش‌نویس',
  reversed: 'برگشت‌خورده',
}

type Kind = 'sales' | 'purchases'

interface Row {
  id: string
  documentNo: string
  financialDate: string
  party: string
  total: number
  paid: number
  due: number
  status: string
}

interface DetailRow {
  key: string
  productName: string
  sku: string
  unitName: string
  quantity: number
  unitPrice: number
  lineDiscount: number
  lineTotal: number
  returnedQuantity: number
}

interface DetailView {
  title: string
  documentNo: string
  financialDate: string
  party: string
  status: string
  total: number
  paid: number
  due: number
  items: DetailRow[]
}

export default function Invoices() {
  const [kind, setKind] = useState<Kind>('sales')
  const [rows, setRows] = useState<Row[]>([])
  const [query, setQuery] = useState('')
  const [showDrafts, setShowDrafts] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [detail, setDetail] = useState<DetailView | null>(null)
  const [shop, setShop] = useState({ name: 'فروشگاه من', phone: '', address: '' })

  function load(nextKind: Kind, q: string, drafts: boolean) {
    setLoading(true)
    const params = { q: q || undefined, drafts }
    if (nextKind === 'sales') {
      api
        .salesList(params)
        .then((list: SaleListItem[]) => {
          setRows(
            list.map((s) => ({
              id: s.saleId,
              documentNo: s.documentNo,
              financialDate: s.financialDate,
              party: s.customerName ?? '',
              total: s.total,
              paid: s.paid,
              due: s.due,
              status: s.status,
            })),
          )
          setError(null)
        })
        .catch((e: Error) => setError(e.message))
        .finally(() => setLoading(false))
      return
    }
    api
      .purchasesList(params)
      .then((list: PurchaseListItem[]) => {
        setRows(
          list.map((p) => ({
            id: p.purchaseId,
            documentNo: p.documentNo,
            financialDate: p.financialDate,
            party: p.supplierName ?? '',
            total: p.total,
            paid: p.paid,
            due: p.due,
            status: p.status,
          })),
        )
        setError(null)
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setLoading(false))
  }

  useEffect(() => {
    api
      .settings()
      .then((list) => {
        const map: Record<string, string> = {}
        for (const s of Array.isArray(list) ? list : []) map[`${s.category}.${s.key}`] = s.value
        setShop({
          name: map['general.shop_name'] || 'فروشگاه من',
          phone: map['general.shop_phone'] || '',
          address: map['general.shop_address'] || '',
        })
      })
      .catch(() => undefined)
  }, [])

  useEffect(() => {
    load(kind, '', false)
    // بارگذاری مجدد فقط با تغییر نوع سند
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind])

  async function openDetail(row: Row) {
    try {
      if (kind === 'sales') {
        const d = await api.saleDetail(row.id)
        setDetail({
          title: 'فاکتور فروش',
          documentNo: d.sale.documentNo,
          financialDate: d.sale.financialDate,
          party: d.sale.customerName || 'متفرقه',
          status: d.sale.status,
          total: d.sale.total,
          paid: d.sale.paid,
          due: d.sale.due,
          items: d.items.map((it) => ({
            key: it.saleItemId,
            productName: it.productName,
            sku: it.sku,
            unitName: it.unitName,
            quantity: it.quantity,
            unitPrice: it.unitPrice,
            lineDiscount: it.lineDiscount,
            lineTotal: it.lineTotal,
            returnedQuantity: it.returnedQuantity,
          })),
        })
      } else {
        const d: PurchaseDetail = await api.purchaseDetail(row.id)
        setDetail({
          title: 'فاکتور خرید',
          documentNo: d.purchase.documentNo,
          financialDate: d.purchase.financialDate,
          party: d.purchase.supplierName || '—',
          status: d.purchase.status,
          total: d.purchase.total,
          paid: d.purchase.paid,
          due: d.purchase.due,
          items: d.items.map((it) => ({
            key: it.purchaseItemId,
            productName: it.productName,
            sku: it.sku,
            unitName: it.unitName,
            quantity: it.quantity,
            unitPrice: it.unitPrice,
            lineDiscount: it.lineDiscount,
            lineTotal: it.lineTotal,
            returnedQuantity: it.returnedQuantity,
          })),
        })
      }
      setError(null)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  const total = rows.reduce((sum, r) => sum + r.total, 0)
  const due = rows.reduce((sum, r) => sum + r.due, 0)
  const partyLabel = kind === 'sales' ? 'مشتری' : 'تأمین‌کننده'

  return (
    <div className="stack">
      <section className="panel">
        <div className="row" style={{ marginBottom: 10 }}>
          <button
            className={kind === 'sales' ? 'primary' : 'ghost'}
            onClick={() => setKind('sales')}
          >
            فاکتورهای فروش
          </button>
          <button
            className={kind === 'purchases' ? 'primary' : 'ghost'}
            onClick={() => setKind('purchases')}
          >
            فاکتورهای خرید
          </button>
        </div>
        <form
          className="row"
          onSubmit={(e) => {
            e.preventDefault()
            load(kind, query, showDrafts)
          }}
        >
          <input
            className="grow"
            placeholder={`جست‌وجو بر اساس شماره سند یا نام ${partyLabel}`}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          <label>
            <input
              type="checkbox"
              checked={showDrafts}
              onChange={(e) => {
                setShowDrafts(e.target.checked)
                load(kind, query, e.target.checked)
              }}
            />{' '}
            نمایش پیش‌نویس‌ها
          </label>
          <button type="submit" disabled={loading}>
            {loading ? 'در حال جست‌وجو…' : 'جست‌وجو'}
          </button>
        </form>
        {error && <div className="alert error">{error}</div>}
      </section>

      <section className="panel">
        <div className="totals">
          <div>
            تعداد: <strong>{rows.length}</strong>
          </div>
          <div>
            جمع مبلغ: <strong>{rial(total)}</strong>
          </div>
          <div>
            مانده: <strong>{rial(due)}</strong>
          </div>
        </div>
        {rows.length === 0 ? (
          <p className="muted">سندی یافت نشد.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>شماره سند</th>
                <th>تاریخ</th>
                <th>{partyLabel}</th>
                <th>مبلغ</th>
                <th>پرداختی</th>
                <th>مانده</th>
                <th>وضعیت</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => [
                <tr
                  key={r.id}
                  className="clickable"
                  onClick={() => openDetail(r)}
                  title="نمایش جزئیات سند"
                >
                  <td>{r.documentNo}</td>
                  <td title={r.financialDate}>{gregorianToJalali(r.financialDate)}</td>
                  <td>{r.party || <span className="muted">—</span>}</td>
                  <td>{rial(r.total)}</td>
                  <td>{rial(r.paid)}</td>
                  <td className={r.due > 0 ? 'warn' : undefined}>{rial(r.due)}</td>
                  <td>
                    <span className={r.status === 'posted' ? 'badge ok' : 'badge warn'}>
                      {STATUS_LABEL[r.status] ?? r.status}
                    </span>
                  </td>
                </tr>,
                // زیرردیف: نام فروشگاه صادرکنندهٔ سند
                <tr key={`${r.id}-shop`} className="sub-row">
                  <td colSpan={7}>
                    <span className="shop-tag">🏪 {shop.name}</span>
                    {shop.phone && <span className="muted"> · {shop.phone}</span>}
                    {shop.address && <span className="muted"> · {shop.address}</span>}
                  </td>
                </tr>,
              ])}
            </tbody>
          </table>
        )}
      </section>

      {detail && (
        <section className="panel print-area">
          <div className="invoice-head">
            <div>
              <h2 className="shop-name">{shop.name}</h2>
              {shop.phone && <p className="muted">{shop.phone}</p>}
              {shop.address && <p className="muted">{shop.address}</p>}
            </div>
            <div className="invoice-meta">
              <div>
                <strong>
                  {detail.title} {detail.documentNo}
                </strong>
              </div>
              <div>تاریخ: {gregorianToJalali(detail.financialDate)}</div>
              <div>
                {partyLabel}: {detail.party}
              </div>
              {detail.status === 'draft' && <div className="draft-mark">پیش‌نویس</div>}
            </div>
          </div>
          <div className="row no-print" style={{ justifyContent: 'space-between' }}>
            <h2>
              {detail.title} {detail.documentNo}
            </h2>
            <div className="row">
              <button className="ghost no-print" onClick={() => setDetail(null)}>
                بستن
              </button>
              <button className="primary no-print" onClick={() => window.print()}>
                چاپ
              </button>
            </div>
          </div>
          <p className="muted">
            تاریخ: {gregorianToJalali(detail.financialDate)} — {partyLabel}: {detail.party} —
            وضعیت: {STATUS_LABEL[detail.status] ?? detail.status}
          </p>
          <table>
            <thead>
              <tr>
                <th>#</th>
                <th>کالا</th>
                <th>کد</th>
                <th>مقدار</th>
                <th>بهای واحد</th>
                <th>تخفیف</th>
                <th>جمع</th>
                <th>برگشتی</th>
              </tr>
            </thead>
            <tbody>
              {detail.items.map((it, index) => (
                <tr key={it.key}>
                  <td>{index + 1}</td>
                  <td>{it.productName}</td>
                  <td>{it.sku}</td>
                  <td>
                    {it.quantity} {it.unitName}
                  </td>
                  <td>{rial(it.unitPrice)}</td>
                  <td>{it.lineDiscount > 0 ? rial(it.lineDiscount) : '—'}</td>
                  <td>{rial(it.lineTotal)}</td>
                  <td>{it.returnedQuantity > 0 ? it.returnedQuantity : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="totals">
            <div>
              جمع کل: <strong>{rial(detail.total)}</strong>
            </div>
            <div>پرداختی: {rial(detail.paid)}</div>
            <div>مانده: {rial(detail.due)}</div>
          </div>
          <div className="invoice-sign">
            <div>مهر و امضای فروشنده</div>
            <div>امضای خریدار</div>
          </div>
        </section>
      )}
    </div>
  )
}
