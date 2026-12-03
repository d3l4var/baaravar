// لایه دسترسی به API محلی بارآور
// همه درخواست‌ها به همان مبدأ (سرور Go) ارسال می‌شوند؛ در حالت توسعه Vite
// مسیر /api را به 127.0.0.1:8080 پروکسی می‌کند.

export interface PnL {
  from: string
  to: string
  revenue: number
  salesReturns: number
  salesDiscounts: number
  netRevenue: number
  cogs: number
  grossProfit: number
  provisionalCost: number
  hasProvisional: boolean
}

export interface StockRow {
  productId: string
  sku: string
  name: string
  quantity: number
  value: number
  minStock: number
  belowMin: boolean
}

export interface AccountBalance {
  code: string
  name: string
  debit: number
  credit: number
  balance: number
}

export interface TrialBalance {
  accounts: AccountBalance[]
  totalDebit: number
  totalCredit: number
  balanced: boolean
}

export interface ProductMatch {
  productId: string
  sku: string
  name: string
  unitName: string
  salePrice: number
  hasPrice: boolean
}

export interface SaleResult {
  saleId: string
  documentNo: string
  total: number
  paid: number
  due: number
  cost: number
  provisional: boolean
}

export interface SaleItemInput {
  productId: string
  quantity: number
  unitPrice: number
  lineDiscount: number
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    headers: { 'Content-Type': 'application/json' },
    ...init,
  })
  if (res.status === 204) {
    return undefined as T
  }
  const text = await res.text()
  const body = text ? JSON.parse(text) : undefined
  if (!res.ok) {
    const message = body?.message ?? `خطای سرور (${res.status})`
    throw new Error(message)
  }
  return body as T
}

export const api = {
  health: () => request<{ status: string; sqlite: string; migrations: number }>('/api/health'),
  pnl: (from = '0000-01-01', to = '9999-12-31') =>
    request<PnL>(`/api/reports/pnl?from=${from}&to=${to}`),
  trialBalance: () => request<TrialBalance>('/api/reports/trial-balance'),
  stock: () => request<StockRow[]>('/api/reports/stock'),
  lowStock: () => request<StockRow[]>('/api/reports/low-stock'),
  lookup: (barcode: string) =>
    request<ProductMatch>(`/api/products/${encodeURIComponent(barcode)}`),
  createSaleDraft: (payload: {
    customerId?: string
    financialDate: string
    items: SaleItemInput[]
    paidTotal: number
    notes?: string
  }) =>
    request<{ saleId: string; documentNo: string }>('/api/sales/drafts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  postSale: (saleId: string) =>
    request<SaleResult>(`/api/sales/${saleId}/post`, { method: 'POST' }),
  deleteSaleDraft: (saleId: string) =>
    request<void>(`/api/sales/${saleId}`, { method: 'DELETE' }),
}

export function rial(value: number): string {
  const sign = value < 0 ? '-' : ''
  const digits = Math.abs(value).toString()
  const grouped = digits.replace(/\B(?=(\d{3})+(?!\d))/g, '٬')
  return `${sign}${grouped} ریال`
}
