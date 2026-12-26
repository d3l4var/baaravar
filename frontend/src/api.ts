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
  cashOverages: number
  provisionalCost: number
  hasProvisional: boolean
  operatingExpenses: number
  netProfit: number
}

export interface BalanceSheetLine {
  code: string
  name: string
  amount: number
}

export interface BalanceSheet {
  asOf: string
  assets: BalanceSheetLine[]
  liabilities: BalanceSheetLine[]
  equity: BalanceSheetLine[]
  totalAssets: number
  totalLiabilities: number
  totalEquity: number
  currentProfit: number
  balanced: boolean
}

export interface StockMovementLine {
  date: string
  documentType: string
  documentNo: string
  location: string
  quantity: number
  runningBalance: number
  reason?: string
}

export interface StockCardex {
  productId: string
  sku: string
  name: string
  unit: string
  openingQty: number
  lines: StockMovementLine[]
  closingQty: number
  totalIn: number
  totalOut: number
}

export interface StockRow {
  productId: string
  sku: string
  name: string
  quantity: number
  quarantineQuantity: number
  scrapQuantity: number
  physicalQuantity: number
  value: number
  minStock: number
  belowMin: boolean
  supplierId?: string
  supplierName?: string
  supplierPhone?: string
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
  productUnitRowId: string
  unitId: string
  unitName: string
  factorNumerator: number
  factorDenominator: number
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

export interface CashAccount {
  id: string
  name: string
  type: string
  accountCode: string
  balance: number
  isActive: boolean
  accountNo?: string
  bankName?: string
  branch?: string
  iban?: string
  cardNo?: string
  notes?: string
}

export interface ReconcileStatementLine {
  date: string
  amount: number
  description?: string
  reference?: string
}

export interface ReconcileMatch extends ReconcileStatementLine {
  transactionId: string
  bookDate: string
  bookAmount: number
  bookDescription?: string
}

export interface ReconcileBookLine {
  transactionId: string
  date: string
  amount: number
  type: string
  description?: string
}

export interface ReconcileResult {
  accountId: string
  accountName: string
  statementDate: string
  bookBalance: number
  hasClosingBalance: boolean
  statementClosingBalance: number
  difference: number
  statementTotal: number
  bookTotal: number
  matched: ReconcileMatch[]
  statementOnly: ReconcileStatementLine[]
  bookOnly: ReconcileBookLine[]
}

export interface CashResult {
  transactionId: string
  eventId: string
  allocated: number
  unallocated: number
  prepaymentId?: string
}

export interface ProductUnit {
  id: string
  unitId: string
  unitName: string
  isBase: boolean
  factorNumerator: number
  factorDenominator: number
  sellPrice: number
}

export interface Unit {
  id: string
  name: string
  symbol: string
  unitType: string
}

export interface SaleListItem {
  saleId: string
  documentNo: string
  financialDate: string
  customerName?: string
  total: number
  paid: number
  due: number
  status: string
}

export interface SaleDetailItem {
  saleItemId: string
  productId: string
  productName: string
  sku: string
  unitName: string
  quantity: number
  unitPrice: number
  lineDiscount: number
  lineTotal: number
  returnedQuantity: number
  costAmount: number
  costStatus: string
}

export interface PurchaseListItem {
  purchaseId: string
  documentNo: string
  financialDate: string
  supplierName?: string
  total: number
  paid: number
  due: number
  status: string
}

export interface PurchaseDetailItem {
  purchaseItemId: string
  productId: string
  productName: string
  sku: string
  unitName: string
  quantity: number
  unitPrice: number
  lineDiscount: number
  lineTotal: number
  returnedQuantity: number
}

export interface PurchaseDetail {
  purchase: PurchaseListItem
  items: PurchaseDetailItem[]
}

export interface SaleDetail {
  sale: SaleListItem
  items: SaleDetailItem[]
}

export interface ProductSales {
  productId: string
  sku: string
  name: string
  quantitySold: number
  revenue: number
  returns: number
  netRevenue: number
  cogs: number
  grossProfit: number
  provisional: boolean
  adjusted: boolean
}

export interface SalesDaily {
  date: string
  count: number
  total: number
}

export interface FiscalPeriod {
  id: string
  name: string
  startDate: string
  endDate: string
  status: string
  isCurrent: boolean
}

export interface BackupInfo {
  path: string
  createdAt: string
  sizeBytes: number
  migrations?: number
  integrityOk?: boolean
}

export interface ExpenseAccount {
  code: string
  name: string
}

export interface ExpenseItem {
  expenseId: string
  documentNo: string
  financialDate: string
  accountCode: string
  accountName: string
  cashAccount: string
  amount: number
  description?: string
}

export interface Category {
  id: string
  code: string
  name: string
  parentId?: string
  productCount: number
}

export interface AccountRef {
  code: string
  name: string
  accountType: string
  nature: string
}

export interface LedgerLine {
  date: string
  documentNo: string
  description: string
  debit: number
  credit: number
  balance: number
}

export interface AccountLedger {
  code: string
  name: string
  nature: string
  openingBalance: number
  lines: LedgerLine[]
  totalDebit: number
  totalCredit: number
  closingBalance: number
}

export interface LowStockAlert {
  id: string
  productId: string
  sku: string
  productName: string
  currentStock: number
  minStock: number
  supplierName?: string
  supplierPhone?: string
  createdAt: number
}

export interface CategoryProfit {
  categoryId: string
  categoryName: string
  quantitySold: number
  revenue: number
  cogs: number
  grossProfit: number
}

export interface MonthRow {
  key: string
  label: string
  count: number
  revenue: number
  cogs: number
  grossProfit: number
}

export interface StockAdjustment {
  stockDocumentId: string
  kind: string
  financialDate: string
  sku: string
  productName: string
  quantity: number
  reason?: string
}

export interface Setting {
  category: string
  key: string
  value: string
  valueType: string
  description?: string
  isSystem: boolean
}

export interface ProductDetail {
  id: string
  sku: string
  name: string
  barcode?: string
  categoryId?: string
  categoryName?: string
  unitName: string
  costMethod: string
  minStock: number
  reorderPoint: number
  salePrice: number
  quantity: number
  quarantineQuantity: number
  scrapQuantity: number
  physicalQuantity: number
  stockValue: number
  expiryDate?: string
  isActive: boolean
  baseUnitRowId: string
}

export interface ProductListItem {
  id: string
  sku: string
  name: string
  unitName: string
  costMethod: string
  minStock: number
  reorderPoint: number
  salePrice: number
  isActive: boolean
  baseUnitRowId: string
  categoryId?: string
  categoryName?: string
  expiryDate?: string
}

export interface ExpiringRow {
  productId: string
  sku: string
  name: string
  expiryDate: string
  daysLeft: number
  expired: boolean
  quantity: number
  stockValue: number
}

export interface Contact {
  id: string
  name: string
  type: string
  roles: string[]
  phone?: string
  mobile?: string
  nationalId?: string
  address?: string
  notes?: string
}

export interface ContactBalance {
  contactId: string
  receivable: number
  payable: number
  net: number
  hasFinancial: boolean
}

export interface PurchaseResult {
  purchaseId: string
  documentNo: string
  total: number
  costAdjustment: number
}

export interface SaleItemInput {
  productId: string
  unitRowId?: string
  quantity: number
  unitPrice: number
  lineDiscount: number
  tax?: number
}

const REQUEST_TIMEOUT_MS = 20_000

// کد دسترسی فقط در حالت --host غیرمحلی لازم است؛ در حالت معمول خالی است.
const TOKEN_KEY = 'baravar.token'

export function getAccessToken(): string {
  try {
    return window.sessionStorage.getItem(TOKEN_KEY) ?? ''
  } catch {
    return ''
  }
}

export function setAccessToken(token: string) {
  try {
    window.sessionStorage.setItem(TOKEN_KEY, token)
  } catch {
    // حافظهٔ مرورگر در دسترس نیست؛ کاربر باید دوباره کد را وارد کند
  }
}

// کلید ایدمپوتنسی درخواست‌های POST: تا وقتی نتیجهٔ درخواست قطعی نشده (خطای
// شبکه یا مهلت) همان کلید برای تلاش بعدیِ همان محتوا استفاده می‌شود تا سرور
// درخواست را بازپخش کند نه اینکه اثر دوم بسازد. پس از موفقیت یا خطای 4xx کلید
// آزاد می‌شود تا ثبت عمدیِ مشابه بعدی کلید تازه بگیرد.
const pendingIdempotencyKeys = new Map<string, string>()

function pendingKeyCacheKey(path: string, body: BodyInit | null | undefined): string {
  return `${path}|${typeof body === 'string' ? body : ''}`
}

function idempotencyKeyFor(path: string, body: BodyInit | null | undefined): string {
  const cacheKey = pendingKeyCacheKey(path, body)
  const existing = pendingIdempotencyKeys.get(cacheKey)
  if (existing) return existing
  const key = window.crypto.randomUUID()
  pendingIdempotencyKeys.set(cacheKey, key)
  return key
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  // بدون مهلت، درخواست معلق رابط کاربری را قفل می‌کند
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS)
  const token = getAccessToken()
  const explicitHeaders = (init?.headers as Record<string, string> | undefined) ?? {}
  const isPost = (init?.method ?? 'GET').toUpperCase() === 'POST'
  const idemKey = isPost && !explicitHeaders['Idempotency-Key']
    ? idempotencyKeyFor(path, init?.body)
    : ''
  const res = await fetch(path, {
    signal: controller.signal,
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(idemKey ? { 'Idempotency-Key': idemKey } : {}),
      ...explicitHeaders,
    },
  }).finally(() => clearTimeout(timer))
  if (idemKey && (res.ok || res.status < 500)) {
    // درخواست قطعی شد (موفق یا رد اعتبارسنجی)؛ کلید برای ثبت بعدی آزاد است.
    pendingIdempotencyKeys.delete(pendingKeyCacheKey(path, init?.body))
  }
  if (res.status === 401) {
    window.dispatchEvent(new Event('baravar:unauthorized'))
    throw new Error('کد دسترسی نامعتبر است')
  }
  if (res.status === 204) {
    return undefined as T
  }
  const text = await res.text()
  let body: unknown
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      // پاسخ غیر‌جیسون (مثلاً خطای پروکسی یا HTML) نباید باعث خطای تجزیه شود
      if (!res.ok) throw new Error(`خطای سرور (${res.status})`)
      throw new Error('پاسخ سرور قابل خواندن نیست')
    }
  }
  if (!res.ok) {
    const message = (body as { message?: string } | undefined)?.message ?? `خطای سرور (${res.status})`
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
  expiring: (days = 7) => request<ExpiringRow[]>(`/api/reports/expiring?days=${days}`),
  lookup: (barcode: string) =>
    request<ProductMatch>(`/api/products/${encodeURIComponent(barcode)}`),
  searchProducts: (q: string) =>
    request<ProductMatch[]>(`/api/products/search?q=${encodeURIComponent(q)}`),
  productDetail: (id: string) => request<ProductDetail>(`/api/products/${id}/detail`),
  updateProduct: (
    id: string,
    payload: { name?: string; categoryId?: string; minStock?: number; reorderPoint?: number; expiryDate?: string },
  ) =>
    request<ProductDetail>(`/api/products/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteProduct: (id: string) =>
    request<void>(`/api/products/${id}`, { method: 'DELETE' }),
  deleteCategory: (id: string) =>
    request<void>(`/api/categories/${id}`, { method: 'DELETE' }),
  createSaleDraft: (payload: {
    customerId?: string
    financialDate: string
    items: SaleItemInput[]
    paidTotal: number
    cashAccountId?: string
    idempotencyKey?: string
    notes?: string
    invoiceDiscountTotal?: number
  }) =>
    request<{ saleId: string; documentNo: string }>('/api/sales/drafts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  postSale: (saleId: string) =>
    request<SaleResult>(`/api/sales/${saleId}/post`, { method: 'POST' }),
  saleReturn: (
    saleId: string,
    payload: {
      financialDate: string
      cashAccountId?: string
      notes?: string
      items: { saleItemId: string; quantity: number; qualityStatus: string }[]
    },
  ) =>
    request<{ returnId: string; documentNo: string; returnTotal: number; recoveredCost: number }>(
      `/api/sales/${saleId}/returns`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  purchaseReturn: (
    purchaseId: string,
    payload: {
      financialDate: string
      notes?: string
      items: { purchaseItemId: string; quantity: number }[]
    },
  ) =>
    request<{ returnId: string; documentNo: string; returnTotal: number; removedValue: number }>(
      `/api/purchases/${purchaseId}/returns`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  deleteSaleDraft: (saleId: string) =>
    request<void>(`/api/sales/${saleId}`, { method: 'DELETE' }),
  cashAccounts: () => request<CashAccount[]>('/api/cash/accounts'),
  createCashAccount: (payload: {
    name: string
    accountType: string
    accountNo?: string
    bankName?: string
    branch?: string
    iban?: string
    cardNo?: string
    notes?: string
  }) =>
    request<CashAccount>('/api/cash/accounts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateCashAccount: (
    id: string,
    payload: {
      name?: string
      accountType?: string
      isActive?: boolean
      accountNo?: string
      bankName?: string
      branch?: string
      iban?: string
      cardNo?: string
      notes?: string
    },
  ) =>
    request<CashAccount>(`/api/cash/accounts/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteCashAccount: (id: string) =>
    request<void>(`/api/cash/accounts/${id}`, { method: 'DELETE' }),
  adjustCashBalance: (
    id: string,
    payload: { actualBalance: number; reason?: string; financialDate: string },
  ) =>
    request<CashAccount>(`/api/cash/accounts/${id}/balance`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  reconcileAccount: (
    id: string,
    payload: {
      statementDate: string
      closingBalance?: number
      lines: ReconcileStatementLine[]
    },
  ) =>
    request<ReconcileResult>(`/api/cash/accounts/${id}/reconcile`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  receipt: (payload: {
    cashAccountId: string
    contactId?: string
    amount: number
    financialDate: string
    description?: string
  }) =>
    request<CashResult>('/api/cash/receipts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  payment: (payload: {
    cashAccountId: string
    contactId?: string
    amount: number
    financialDate: string
    description?: string
  }) =>
    request<CashResult>('/api/cash/payments', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  transfer: (payload: {
    fromAccountId: string
    toAccountId: string
    amount: number
    financialDate: string
    description?: string
  }) =>
    request<CashResult>('/api/cash/transfers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  settlePOS: (payload: {
    posAccountId: string
    bankAccountId: string
    amount: number
    fee: number
    financialDate: string
    description?: string
  }) =>
    request<CashResult>('/api/cash/pos-settlements', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  units: () => request<Unit[]>('/api/units'),
  productUnits: (productId: string) =>
    request<ProductUnit[]>(`/api/products/${productId}/units`),
  expenses: (params: { from?: string; to?: string } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    const suffix = query.toString()
    return request<ExpenseItem[]>(`/api/expenses${suffix ? `?${suffix}` : ''}`)
  },
  expenseAccounts: () => request<ExpenseAccount[]>('/api/expense-accounts'),
  createExpense: (payload: {
    expenseAccountCode: string
    cashAccountId: string
    amount: number
    financialDate: string
    description?: string
  }) =>
    request<{ expenseId: string; documentNo: string; amount: number }>('/api/expenses', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  categories: () => request<Category[]>('/api/categories'),
  createCategory: (payload: { code: string; name: string; parentId?: string }) =>
    request<Category>('/api/categories', { method: 'POST', body: JSON.stringify(payload) }),
  accounts: () => request<AccountRef[]>('/api/accounts'),
  ledger: (account: string, params: { from?: string; to?: string } = {}) => {
    const query = new URLSearchParams({ account })
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    return request<AccountLedger>(`/api/reports/ledger?${query.toString()}`)
  },
  stockAdjustments: (params: { productId?: string; from?: string; to?: string } = {}) => {
    const query = new URLSearchParams()
    if (params.productId) query.set('productId', params.productId)
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    const suffix = query.toString()
    return request<StockAdjustment[]>(`/api/stock-adjustments${suffix ? `?${suffix}` : ''}`)
  },
  createStockAdjustment: (payload: {
    kind: string
    productId: string
    quantity: number
    unitCost?: number
    financialDate: string
    reason?: string
  }) =>
    request<{ stockDocumentId: string; kind: string; quantity: number; value: number }>(
      '/api/stock-adjustments',
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  alerts: () => request<LowStockAlert[]>('/api/alerts/low-stock'),
  syncAlerts: () =>
    request<{ created: number; updated: number; resolved: number; activeNow: number }>(
      '/api/alerts/low-stock/sync',
      { method: 'POST' },
    ),
  dismissAlert: (id: string) =>
    request<{ status: string }>(`/api/alerts/${id}/dismiss`, { method: 'POST' }),
  profitByCategory: (params: { from?: string; to?: string } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    const suffix = query.toString()
    return request<CategoryProfit[]>(`/api/reports/profit-by-category${suffix ? `?${suffix}` : ''}`)
  },
  monthlySales: (params: { from?: string; to?: string } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    const suffix = query.toString()
    return request<MonthRow[]>(`/api/reports/monthly-sales${suffix ? `?${suffix}` : ''}`)
  },
  balanceSheet: (asOf?: string) =>
    request<BalanceSheet>(`/api/reports/balance-sheet${asOf ? `?asOf=${asOf}` : ''}`),
  cardex: (productId: string, params: { from?: string; to?: string } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    const suffix = query.toString()
    return request<StockCardex>(`/api/products/${productId}/movements${suffix ? `?${suffix}` : ''}`)
  },
  backups: () => request<BackupInfo[]>('/api/backup'),
  createBackup: () => request<BackupInfo>('/api/backup', { method: 'POST' }),
  periods: () => request<FiscalPeriod[]>('/api/periods'),
  closePeriod: (id: string, reason: string) =>
    request<{ netProfit: number; closedAccounts: number }>(`/api/periods/${id}/close`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),
  reopenPeriod: (id: string, reason: string) =>
    request<unknown>(`/api/periods/${id}/reopen`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),
  settings: () => request<Setting[]>('/api/settings'),
  createJournalEntry: (payload: {
    financialDate: string
    description: string
    lines: { accountCode: string; debit: number; credit: number }[]
  }) =>
    request<{ entryId: string; documentNo: string; totalDebit: number; totalCredit: number }>(
      '/api/journal-entries',
      {
        method: 'POST',
        headers: { 'Idempotency-Key': window.crypto.randomUUID() },
        body: JSON.stringify(payload),
      },
    ),
  updateSetting: (payload: { category: string; key: string; value: string }) =>
    request<{ category: string; key: string; value: string }>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  setPrice: (productId: string, payload: { unitRowId?: string; priceType?: string; amount: number }) =>
    request<{ productId: string; unitRowId: string; priceType: string; amount: number }>(
      `/api/products/${productId}/prices`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  stockTransfer: (payload: {
    productId: string
    fromLocationId: string
    toLocationId: string
    quantity: number
    financialDate: string
    reason?: string
  }) =>
    request<{
      transferId: string
      documentNo: string
      quantity: number
      valueMoved: number
      fromLocation: string
      toLocation: string
    }>('/api/stock-transfers', { method: 'POST', body: JSON.stringify(payload) }),
  productList: (params: { categoryId?: string } = {}) =>
    request<ProductListItem[]>(
      `/api/products${params.categoryId ? `?categoryId=${params.categoryId}` : ''}`,
    ),
  createProduct: (payload: {
    sku: string
    name: string
    categoryId?: string
    defaultSupplierId?: string
    baseUnitId: string
    costMethod: string
    minStock: number
    reorderPoint?: number
    salePrice: number
    barcode?: string
    barcodeType?: string
    expiryDate?: string
  }) =>
    request<{ id: string; sku: string; name: string }>('/api/products', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  salesList: (params: { from?: string; to?: string; q?: string; drafts?: boolean } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    if (params.q) query.set('q', params.q)
    if (params.drafts) query.set('drafts', '1')
    const suffix = query.toString()
    return request<SaleListItem[]>(`/api/sales${suffix ? `?${suffix}` : ''}`)
  },
  saleDetail: (saleId: string) => request<SaleDetail>(`/api/sales/${saleId}`),
  purchasesList: (params: { from?: string; to?: string; q?: string; drafts?: boolean } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    if (params.q) query.set('q', params.q)
    if (params.drafts) query.set('drafts', '1')
    const suffix = query.toString()
    return request<PurchaseListItem[]>(`/api/purchases${suffix ? `?${suffix}` : ''}`)
  },
  purchaseDetail: (purchaseId: string) =>
    request<PurchaseDetail>(`/api/purchases/${purchaseId}`),
  productSales: (params: { from?: string; to?: string } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    const suffix = query.toString()
    return request<ProductSales[]>(`/api/reports/product-sales${suffix ? `?${suffix}` : ''}`)
  },
  dailySales: (params: { from?: string; to?: string } = {}) => {
    const query = new URLSearchParams()
    if (params.from) query.set('from', params.from)
    if (params.to) query.set('to', params.to)
    const suffix = query.toString()
    return request<SalesDaily[]>(`/api/reports/daily-sales${suffix ? `?${suffix}` : ''}`)
  },
  createContact: (payload: {
    name: string
    type: string
    roles: string[]
    phone?: string
    mobile?: string
    nationalId?: string
    address?: string
    notes?: string
  }) =>
    request<{ id: string; name: string; roles: string[] }>('/api/contacts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  contacts: (role?: string) =>
    request<Contact[]>(`/api/contacts${role ? `?role=${role}` : ''}`),
  contact: (id: string) => request<Contact>(`/api/contacts/${id}`),
  updateContact: (
    id: string,
    payload: {
      name?: string
      type?: string
      phone?: string
      mobile?: string
      nationalId?: string
      address?: string
      notes?: string
      roles?: string[]
    },
  ) =>
    request<Contact>(`/api/contacts/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteContact: (id: string) =>
    request<void>(`/api/contacts/${id}`, { method: 'DELETE' }),
  contactBalance: (id: string) =>
    request<ContactBalance>(`/api/contacts/${id}/balance`),
  cheques: (params: { direction?: string; status?: string } = {}) => {
    const q = new URLSearchParams()
    if (params.direction) q.set('direction', params.direction)
    if (params.status) q.set('status', params.status)
    return request<Cheque[]>(`/api/cheques?${q.toString()}`)
  },
  upcomingCheques: (days = 7) => request<Cheque[]>(`/api/cheques/upcoming?days=${days}`),
  createCheque: (payload: {
    direction: string
    contactId: string
    amount: number
    dueDate: string
    chequeNo?: string
    bankName?: string
    financialDate?: string
    notes?: string
  }) =>
    request<Cheque>('/api/cheques', { method: 'POST', body: JSON.stringify(payload) }),
  collectCheque: (id: string, cashAccountId?: string) =>
    request<Cheque>(`/api/cheques/${id}/collect`, {
      method: 'POST',
      ...(cashAccountId ? { body: JSON.stringify({ cashAccountId }) } : {}),
    }),
  bounceCheque: (id: string) =>
    request<Cheque>(`/api/cheques/${id}/bounce`, { method: 'POST' }),
  settleCheque: (id: string, cashAccountId?: string) =>
    request<Cheque>(`/api/cheques/${id}/settle`, {
      method: 'POST',
      ...(cashAccountId ? { body: JSON.stringify({ cashAccountId }) } : {}),
    }),
  stocktakes: () => request<StocktakeHeader[]>('/api/stocktakes'),
  stocktake: (id: string) => request<StocktakeDetail>(`/api/stocktakes/${id}`),
  createStocktake: (payload: { financialDate: string; notes?: string }) =>
    request<StocktakeDetail>('/api/stocktakes', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  setStocktakeCount: (id: string, payload: { productId: string; locationId?: string; counted: number; unitCost?: number }) =>
    request<StocktakeDetail>(`/api/stocktakes/${id}/items`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  postStocktake: (id: string) =>
    request<StocktakeDetail>(`/api/stocktakes/${id}/post`, { method: 'POST' }),
  importProducts: (csv: string) =>
    request<ImportResult>('/api/products/import', {
      method: 'POST',
      body: JSON.stringify({ csv }),
    }),
  purchaseSuggestions: () =>
    request<PurchaseSuggestion[]>('/api/reports/purchase-suggestions'),
  zReport: (date?: string) =>
    request<ZReport>(`/api/reports/z-report?date=${date ?? ''}`),
  cashFlow: (from?: string, to?: string) =>
    request<CashFlowReport>(
      `/api/reports/cash-flow?from=${from ?? ''}&to=${to ?? ''}`,
    ),
  createPurchaseDraft: (payload: {
    supplierId: string
    financialDate: string
    items: SaleItemInput[]
    landedCost?: number
    paidTotal: number
    cashAccountId?: string
    notes?: string
    invoiceDiscountTotal?: number
  }) =>
    request<{ purchaseId: string; documentNo: string }>('/api/purchases/drafts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  postPurchase: (purchaseId: string) =>
    request<PurchaseResult>(`/api/purchases/${purchaseId}/post`, { method: 'POST' }),
  deletePurchaseDraft: (purchaseId: string) =>
    request<void>(`/api/purchases/${purchaseId}`, { method: 'DELETE' }),
}

// واحد نمایش مبالغ در رابط کاربری. ذخیره‌سازی همیشه ریال است؛ این فقط
// قالب‌بندی نمایش را عوض می‌کند (تنظیم ui/currency_display، پورت P0-0056).
let currencyDisplay: 'rial' | 'toman' = 'rial'

export function setCurrencyDisplay(mode: string): void {
  currencyDisplay = mode === 'toman' ? 'toman' : 'rial'
}

export function getCurrencyDisplay(): 'rial' | 'toman' {
  return currencyDisplay
}

export function rial(value: number): string {
  const sign = value < 0 ? '-' : ''
  const abs = Math.abs(value)
  if (currencyDisplay === 'toman') {
    const whole = Math.floor(abs / 10)
    const frac = abs % 10
    const grouped = whole.toString().replace(/\B(?=(\d{3})+(?!\d))/g, '٬')
    return `${sign}${grouped}${frac ? `.${frac}` : ''} تومان`
  }
  const digits = abs.toString()
  const grouped = digits.replace(/\B(?=(\d{3})+(?!\d))/g, '٬')
  return `${sign}${grouped} ریال`
}

export interface CashFlowLine {
  section: 'operating' | 'investing' | 'financing'
  label: string
  amount: number
}

export interface CashFlowReport {
  from: string
  to: string
  lines: CashFlowLine[]
  operating: number
  investing: number
  financing: number
  netChange: number
  openingCash: number
  closingCash: number
}

export interface ZReport {
  date: string
  salesCount: number
  salesTotal: number
  cashReceived: number
  creditTotal: number
  returnsCount: number
  returnsTotal: number
  revenue: number
  cogs: number
  grossProfit: number
  expenses: number
  netProfit: number
  cashBalance: number
  lowStock: number
}

export interface ImportRowError {
  line: number
  message: string
}

export interface ImportResult {
  created: number
  skipped: number
  errors: ImportRowError[]
}

export interface PurchaseSuggestion {
  productId: string
  sku: string
  name: string
  onHand: number
  minStock: number
  suggestedQty: number
  lastPrice: number
  supplierId?: string
  supplierName?: string
  supplierPhone?: string
}

export interface StocktakeHeader {
  id: string
  documentNo: string
  financialDate: string
  status: 'draft' | 'posted'
  notes?: string
  itemCount: number
  diffCount: number
  createdAt: number
}

export interface StocktakeItem {
  productId: string
  sku: string
  name: string
  locationId: string
  locationName: string
  expectedQty: number
  countedQty: number
  difference: number
  unitCost: number
}

export interface StocktakeDetail {
  header: StocktakeHeader
  items: StocktakeItem[]
}

export interface Cheque {
  id: string
  direction: 'received' | 'paid'
  contactId: string
  contactName: string
  amount: number
  allocatedAmount: number
  unallocatedAmount: number
  allocationState: 'legacy_unreconciled' | 'allocated' | 'reversed'
  dueDate: string
  chequeNo?: string
  bankName?: string
  status: 'in_hand' | 'collected' | 'bounced' | 'settled'
  financialDate: string
  notes?: string
  createdAt: number
}
