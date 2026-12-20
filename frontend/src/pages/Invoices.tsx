import PageHelp from '../components/PageHelp'
import JalaliDateInput from '../components/JalaliDateInput'
import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type PurchaseDetail,
  type PurchaseListItem,
  type SaleListItem,
} from '../api'
import { gregorianToJalali, todayISO } from '../jalali'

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
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const [shop, setShop] = useState({ name: 'فروشگاه من', phone: '', address: '' })
  const [returnOpen, setReturnOpen] = useState(false)
  const [returnDate, setReturnDate] = useState(todayISO())
  const [returnQty, setReturnQty] = useState<Record<string, number>>({})
  const [returnQuality, setReturnQuality] = useState<Record<string, string>>({})
  const [returnNotes, setReturnNotes] = useState('')
  const [returnBusy, setReturnBusy] = useState(false)
  const [returnError, setReturnError] = useState<string | null>(null)
  const [returnMessage, setReturnMessage] = useState<string | null>(null)

  function resetReturnState() {
    setReturnOpen(false)
    setReturnDate(todayISO())
    setReturnQty({})
    setReturnQuality({})
    setReturnNotes('')
    setReturnError(null)
    setReturnMessage(null)
  }

  async function submitReturn() {
    if (!detail || !expandedId) return
    const lines = detail.items.filter((it) => (returnQty[it.key] ?? 0) > 0)
    if (lines.length === 0) {
      setReturnError('حداقل مقدار یک قلم را وارد کنید')
      return
    }
    for (const it of lines) {
      const remaining = it.quantity - it.returnedQuantity
      if ((returnQty[it.key] ?? 0) > remaining) {
        setReturnError(`مقدار برگشت «${it.productName}» از باقی‌مانده (${remaining}) بیشتر است`)
        return
      }
    }
    setReturnBusy(true)
    setReturnError(null)
    setReturnMessage(null)
    try {
      if (kind === 'sales') {
        const res = await api.saleReturn(expandedId, {
          financialDate: returnDate,
          notes: returnNotes || undefined,
          items: lines.map((it) => ({
            saleItemId: it.key,
            quantity: returnQty[it.key] ?? 0,
            qualityStatus: returnQuality[it.key] ?? 'sellable',
          })),
        })
        setReturnMessage(`برگشت از فروش ثبت شد — سند ${res.documentNo} — مبلغ ${rial(res.returnTotal)}`)
      } else {
        const res = await api.purchaseReturn(expandedId, {
          financialDate: returnDate,
          notes: returnNotes || undefined,
          items: lines.map((it) => ({
            purchaseItemId: it.key,
            quantity: returnQty[it.key] ?? 0,
          })),
        })
        setReturnMessage(`برگشت به تأمین‌کننده ثبت شد — سند ${res.documentNo} — مبلغ ${rial(res.returnTotal)}`)
      }
      setReturnOpen(false)
      setReturnQty({})
      setReturnNotes('')
      const row: Row = {
        id: expandedId,
        documentNo: detail.documentNo,
        financialDate: detail.financialDate,
        party: detail.party,
        total: detail.total,
        paid: detail.paid,
        due: detail.due,
        status: detail.status,
      }
      await openDetail(row)
      load(kind, query, showDrafts)
    } catch (err) {
      setReturnError((err as Error).message)
    } finally {
      setReturnBusy(false)
    }
  }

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
      <PageHelp
        title="فاکتورها"
        steps={[
      "با دکمه‌های بالا بین فاکتورهای فروش و خرید جابه‌جا شوید.",
      "روی هر سند کلیک کنید تا اقلام، جمع‌ها و بلوک امضا همان‌جا زیر ردیف باز شود.",
      "دکمهٔ «چاپ» همان سند باز‌شده را با سربرگ فروشگاه چاپ می‌کند.",
      "جست‌وجو بر اساس شماره سند یا نام طرف حساب کار می‌کند.",
        ]}
      />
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
          <label className="check-chip">
            <input
              type="checkbox"
              checked={showDrafts}
              onChange={(e) => {
                setShowDrafts(e.target.checked)
                load(kind, query, e.target.checked)
              }}
            />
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
                  onClick={() => {
                    if (expandedId === r.id) {
                      setExpandedId(null)
                      setDetail(null)
                      resetReturnState()
                    } else {
                      resetReturnState()
                      setExpandedId(r.id)
                      void openDetail(r)
                    }
                  }}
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
                // زیرردیف جزئیات: فقط برای سند باز‌شده نمایش داده می‌شود
                expandedId === r.id ? (
                  <tr key={`${r.id}-detail`} className="sub-row">
                    <td colSpan={7}>
                      <div className="inline-detail print-area">
                        <div className="row" style={{ justifyContent: 'space-between' }}>
                          <h2 className="shop-name">{shop.name}</h2>
                          <span className="row">
                            <button
                              className="ghost no-print"
                              onClick={(e) => {
                                e.stopPropagation()
                                setExpandedId(null)
                                setDetail(null)
                              }}
                            >
                              بستن
                            </button>
                            <button
                              className="primary no-print"
                              onClick={(e) => {
                                e.stopPropagation()
                                window.print()
                              }}
                            >
                              چاپ
                            </button>
                          </span>
                        </div>
                        {shop.phone && <div className="muted">{shop.phone}</div>}
                        {shop.address && <div className="muted">{shop.address}</div>}

                        {detail && detail.documentNo === r.documentNo ? (
                          <>
                            <h2>
                              {detail.title} {detail.documentNo}
                            </h2>
                            <div className="muted" style={{ margin: '6px 0' }}>
                              تاریخ: {gregorianToJalali(detail.financialDate)} — {partyLabel}:{' '}
                              {detail.party} — وضعیت: {STATUS_LABEL[detail.status] ?? detail.status}
                            </div>
                            <table className="inner">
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
                            {returnMessage && (
                              <div className="alert ok no-print">{returnMessage}</div>
                            )}
                            {detail.status === 'posted' &&
                              detail.items.some((it) => it.quantity - it.returnedQuantity > 0) && (
                                <div className="no-print" style={{ marginTop: 10 }}>
                                  <button
                                    className="ghost"
                                    onClick={(e) => {
                                      e.stopPropagation()
                                      setReturnOpen((v) => !v)
                                    }}
                                  >
                                    {kind === 'sales' ? 'برگشت از فروش' : 'برگشت به تأمین‌کننده'}
                                  </button>
                                  {returnOpen && (
                                    <div className="panel" style={{ marginTop: 8 }}>
                                      <div className="row">
                                        <JalaliDateInput
                                          value={returnDate}
                                          onChange={setReturnDate}
                                          label="تاریخ مالی برگشت"
                                        />
                                        <input
                                          className="grow"
                                          placeholder="توضیحات (اختیاری)"
                                          value={returnNotes}
                                          onChange={(e) => setReturnNotes(e.target.value)}
                                        />
                                      </div>
                                      <table className="inner">
                                        <thead>
                                          <tr>
                                            <th>کالا</th>
                                            <th>باقی‌مانده</th>
                                            <th>مقدار برگشت</th>
                                            {kind === 'sales' && <th>وضعیت کالا</th>}
                                          </tr>
                                        </thead>
                                        <tbody>
                                          {detail.items
                                            .filter((it) => it.quantity - it.returnedQuantity > 0)
                                            .map((it) => {
                                              const remaining = it.quantity - it.returnedQuantity
                                              return (
                                                <tr key={it.key}>
                                                  <td>{it.productName}</td>
                                                  <td>
                                                    {remaining} {it.unitName}
                                                  </td>
                                                  <td>
                                                    <input
                                                      type="number"
                                                      min={0}
                                                      max={remaining}
                                                      step={1}
                                                      aria-label={`مقدار برگشت ${it.productName}`}
                                                      style={{ width: 90 }}
                                                      value={returnQty[it.key] ?? ''}
                                                      onChange={(e) =>
                                                        setReturnQty((q) => ({
                                                          ...q,
                                                          [it.key]: Number(e.target.value) || 0,
                                                        }))
                                                      }
                                                    />
                                                  </td>
                                                  {kind === 'sales' && (
                                                    <td>
                                                      <select
                                                        aria-label={`وضعیت کالا ${it.productName}`}
                                                        value={returnQuality[it.key] ?? 'sellable'}
                                                        onChange={(e) =>
                                                          setReturnQuality((q) => ({
                                                            ...q,
                                                            [it.key]: e.target.value,
                                                          }))
                                                        }
                                                      >
                                                        <option value="sellable">سالم (قابل فروش)</option>
                                                        <option value="defective">معیوب (قرنطینه)</option>
                                                        <option value="unsellable">ضایع (ضایعات)</option>
                                                      </select>
                                                    </td>
                                                  )}
                                                </tr>
                                              )
                                            })}
                                        </tbody>
                                      </table>
                                      {returnError && <div className="alert error">{returnError}</div>}
                                      <div className="row">
                                        <button
                                          className="primary"
                                          disabled={returnBusy}
                                          onClick={(e) => {
                                            e.stopPropagation()
                                            void submitReturn()
                                          }}
                                        >
                                          {returnBusy ? 'در حال ثبت…' : 'ثبت برگشت'}
                                        </button>
                                      </div>
                                    </div>
                                  )}
                                </div>
                              )}
                            <div className="invoice-sign">
                              <div>مهر و امضای فروشنده</div>
                              <div>امضای خریدار</div>
                            </div>
                          </>
                        ) : (
                          <div className="muted">در حال بارگذاری…</div>
                        )}
                      </div>
                    </td>
                  </tr>
                ) : null,
              ])}
            </tbody>
          </table>
        )}
      </section>

    </div>
  )
}
