import PageHelp from '../components/PageHelp'
import { useEffect, useState } from 'react'
import {
  api,
  rial,
  type CashAccount,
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
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const [shop, setShop] = useState({ name: 'فروشگاه من', phone: '', address: '' })
  const [returnItem, setReturnItem] = useState<DetailRow | null>(null)
  const [returnQty, setReturnQty] = useState('1')
  const [returnQuality, setReturnQuality] = useState('sellable')
  const [returnError, setReturnError] = useState<string | null>(null)
  const [returnInfo, setReturnInfo] = useState<string | null>(null)
  const [returnBusy, setReturnBusy] = useState(false)
  const [refundAccount, setRefundAccount] = useState('')
  const [accounts, setAccounts] = useState<CashAccount[]>([])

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

  useEffect(() => {
    api
      .cashAccounts()
      .then((list) => setAccounts(Array.isArray(list) ? list : []))
      .catch(() => undefined)
  }, [])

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

  function startReturn(item: DetailRow) {
    setReturnItem(item)
    setReturnQty('1')
    setReturnQuality('sellable')
    setRefundAccount('')
    setReturnError(null)
    setReturnInfo(null)
  }

  async function submitReturn() {
    if (!detail || !returnItem || !expandedId) return
    const remaining = returnItem.quantity - returnItem.returnedQuantity
    const qty = Number(returnQty)
    if (!Number.isInteger(qty) || qty <= 0 || qty > remaining) {
      setReturnError(`مقدار برگشت باید بین ۱ تا ${remaining} باشد`)
      return
    }
    setReturnBusy(true)
    setReturnError(null)
    setReturnInfo(null)
    try {
      if (kind === 'sales') {
        const res = await api.saleReturn(expandedId, {
          financialDate: detail.financialDate,
          cashAccountId: refundAccount || undefined,
          items: [{ saleItemId: returnItem.key, quantity: qty, qualityStatus: returnQuality }],
        })
        setReturnInfo(`برگشت ${res.documentNo} ثبت شد`)
      } else {
        const res = await api.purchaseReturn(expandedId, {
          financialDate: detail.financialDate,
          items: [{ purchaseItemId: returnItem.key, quantity: qty }],
        })
        setReturnInfo(`برگشت ${res.documentNo} ثبت شد`)
      }
      setReturnItem(null)
      const row = rows.find((r) => r.id === expandedId)
      if (row) await openDetail(row)
      load(kind, query, showDrafts)
    } catch (err) {
      setReturnError((err as Error).message)
    } finally {
      setReturnBusy(false)
    }
  }

  return (
    <div className="stack invoices-page">
      <PageHelp
        title="فاکتورها"
        can={[
          "با دکمه‌های بالا بین فاکتورهای فروش و خرید جابه‌جا شوید و با جست‌وجو بر اساس شماره سند یا نام طرف حساب فیلتر کنید.",
          "روی هر سند کلیک کنید تا اقلام، جمع‌ها و بلوک امضا همان‌جا زیر ردیف باز شود.",
          "دکمهٔ «چاپ» همان سند باز‌شده را با سربرگ فروشگاه چاپ می‌کند.",
          "از پنل جزئیات سند می‌توانید برگشت از فروش یا برگشت به تأمین‌کننده ثبت کنید.",
        ]}
        inputs={[
          "اسناد از فروش و خرید می‌آیند و وضعیت/مبالغ آن‌ها از همان‌جا تعیین می‌شود.",
          "برگشت‌ها به موجودی و بهای کالا از انبار و به ماندهٔ طرف حساب از طرف حساب‌ها وابسته‌اند.",
        ]}
        outputs={[
          "برگشت از فروش سند معکوس می‌زند، موجودی و بهای انبار را برمی‌گرداند، درآمد را کم می‌کند و در صورت لزوم به صندوق/بانک یا طلب مشتری برمی‌گرداند.",
          "برگشت به تأمین‌کننده موجودی و بهای انبار را کم می‌کند و بدهی تأمین‌کننده را کاهش می‌دهد.",
          "همهٔ اثرها در گزارش‌ها و داشبورد دیده می‌شود؛ چاپ فقط نمایش است و سندی نمی‌سازد.",
        ]}
        note="سند قطعی‌شده تغییرناپذیر است؛ اصلاح فقط با برگشت یا سند اصلاحی دستی در گزارش‌ها ممکن است."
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
                    } else {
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
                                  <th>عملیات</th>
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
                                    <td className="no-print">
                                      {detail.status === 'posted' && it.quantity - it.returnedQuantity > 0 ? (
                                        <button
                                          className="ghost"
                                          onClick={(e) => {
                                            e.stopPropagation()
                                            startReturn(it)
                                          }}
                                        >
                                          برگشت
                                        </button>
                                      ) : (
                                        '—'
                                      )}
                                    </td>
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
                            {returnInfo && (
                              <div className="alert ok no-print" role="status">
                                {returnInfo}
                              </div>
                            )}
                            {returnItem && (
                              <div
                                className="no-print"
                                style={{ border: '1px solid var(--line)', borderRadius: 8, padding: 10, marginTop: 8 }}
                              >
                                <strong>
                                  برگشت از {detail.title} {detail.documentNo} — {returnItem.productName}
                                </strong>
                                <div className="muted">
                                  باقی‌مانده قابل برگشت: {returnItem.quantity - returnItem.returnedQuantity}
                                </div>
                                <div className="row" style={{ marginTop: 8 }}>
                                  <label>
                                    مقدار برگشت
                                    <input
                                      type="number"
                                      min={1}
                                      max={returnItem.quantity - returnItem.returnedQuantity}
                                      value={returnQty}
                                      onChange={(e) => setReturnQty(e.target.value)}
                                      style={{ width: 90 }}
                                    />
                                  </label>
                                  {kind === 'sales' && (
                                    <>
                                      <label>
                                        وضعیت کالای برگشتی
                                        <select
                                          data-testid="return-quality"
                                          value={returnQuality}
                                          onChange={(e) => setReturnQuality(e.target.value)}
                                        >
                                          <option value="sellable">قابل فروش</option>
                                          <option value="defective">معیوب (قرنطینه)</option>
                                          <option value="unsellable">ضایعات</option>
                                        </select>
                                      </label>
                                      <label>
                                        حساب بازپرداخت (در صورت تسویهٔ قبلی)
                                        <select
                                          data-testid="refund-account"
                                          value={refundAccount}
                                          onChange={(e) => setRefundAccount(e.target.value)}
                                        >
                                          <option value="">بدون بازپرداخت نقدی (کسر از بدهی مشتری)</option>
                                          {accounts
                                            .filter((a) => a.isActive)
                                            .map((a) => (
                                              <option key={a.id} value={a.id}>
                                                {a.name}
                                              </option>
                                            ))}
                                        </select>
                                      </label>
                                    </>
                                  )}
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
                                  <button
                                    className="ghost"
                                    onClick={(e) => {
                                      e.stopPropagation()
                                      setReturnItem(null)
                                    }}
                                  >
                                    انصراف
                                  </button>
                                </div>
                                {returnError && <div className="alert error">{returnError}</div>}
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
