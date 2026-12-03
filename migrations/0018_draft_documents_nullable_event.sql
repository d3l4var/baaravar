-- ============================================================
-- Migration 0018: پیش‌نویس سند فروش و خرید
-- ============================================================
-- migrate:no-transaction
--
-- چرخه عمر سند (MODULE_CONTRACTS §8): draft → posted → reversed.
-- در وضعیت پیش‌نویس هنوز رویداد کسب‌وکار و سند دفتر کل وجود ندارد؛ بنابراین
-- business_event_id باید NULL بپذیرد. SQLite ستون NOT NULL را ALTER نمی‌کند،
-- پس جدول بازسازی می‌شود. این عملیات به PRAGMA در سطح اتصال نیاز دارد و
-- اتمیک بودن آن با BEGIN/COMMIT داخل همین فایل تأمین می‌شود.
-- ============================================================

PRAGMA foreign_keys = OFF;

BEGIN;

-- --- بازسازی sales ---
CREATE TABLE sales_new (
    id TEXT PRIMARY KEY,
    document_no TEXT NOT NULL,
    business_event_id TEXT,
    customer_id TEXT,
    financial_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    subtotal INTEGER NOT NULL DEFAULT 0,
    discount_total INTEGER NOT NULL DEFAULT 0,
    tax_total INTEGER NOT NULL DEFAULT 0,
    total INTEGER NOT NULL DEFAULT 0,
    paid_total INTEGER NOT NULL DEFAULT 0,
    due_total INTEGER NOT NULL DEFAULT 0,
    document_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (document_status IN ('draft', 'posted', 'reversed')),
    payment_status TEXT NOT NULL DEFAULT 'unpaid'
        CHECK (payment_status IN ('unpaid', 'partial', 'paid', 'overpaid')),
    revenue_status TEXT NOT NULL DEFAULT 'pending'
        CHECK (revenue_status IN ('pending', 'recognized')),
    notes TEXT,
    reversed_by TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    posted_at INTEGER,
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    FOREIGN KEY (customer_id) REFERENCES contacts(id),
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id),
    CHECK (subtotal >= 0),
    CHECK (discount_total >= 0),
    CHECK (tax_total >= 0),
    CHECK (total >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

INSERT INTO sales_new (id, document_no, business_event_id, customer_id, financial_date,
    fiscal_period_id, subtotal, discount_total, tax_total, total, paid_total, due_total,
    document_status, payment_status, revenue_status, notes, reversed_by,
    created_at, updated_at, posted_at)
SELECT id, document_no, business_event_id, customer_id, financial_date,
    fiscal_period_id, subtotal, discount_total, tax_total, total, paid_total, due_total,
    document_status, payment_status, revenue_status, notes, reversed_by,
    created_at, updated_at, posted_at
FROM sales;

DROP TABLE sales;
ALTER TABLE sales_new RENAME TO sales;

CREATE INDEX idx_sales_event ON sales(business_event_id);
CREATE INDEX idx_sales_customer ON sales(customer_id);
CREATE INDEX idx_sales_date ON sales(financial_date);
CREATE INDEX idx_sales_status ON sales(document_status);
CREATE INDEX idx_sales_period ON sales(fiscal_period_id);

-- --- بازسازی purchases ---
CREATE TABLE purchases_new (
    id TEXT PRIMARY KEY,
    document_no TEXT NOT NULL,
    business_event_id TEXT,
    supplier_id TEXT NOT NULL,
    financial_date TEXT NOT NULL,
    receipt_date TEXT,
    fiscal_period_id TEXT NOT NULL,
    subtotal INTEGER NOT NULL DEFAULT 0,
    discount_total INTEGER NOT NULL DEFAULT 0,
    tax_deductible INTEGER NOT NULL DEFAULT 0,
    tax_nondeductible INTEGER NOT NULL DEFAULT 0,
    landed_cost_total INTEGER NOT NULL DEFAULT 0,
    total INTEGER NOT NULL DEFAULT 0,
    paid_total INTEGER NOT NULL DEFAULT 0,
    due_total INTEGER NOT NULL DEFAULT 0,
    invoice_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (invoice_status IN ('draft', 'posted', 'reversed')),
    receipt_status TEXT NOT NULL DEFAULT 'pending'
        CHECK (receipt_status IN ('pending', 'partial', 'received', 'returned')),
    payment_status TEXT NOT NULL DEFAULT 'unpaid'
        CHECK (payment_status IN ('unpaid', 'partial', 'paid', 'overpaid')),
    notes TEXT,
    reversed_by TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    posted_at INTEGER,
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    FOREIGN KEY (supplier_id) REFERENCES contacts(id),
    FOREIGN KEY (fiscal_period_id) REFERENCES fiscal_periods(id),
    CHECK (total >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

INSERT INTO purchases_new (id, document_no, business_event_id, supplier_id, financial_date,
    receipt_date, fiscal_period_id, subtotal, discount_total, tax_deductible, tax_nondeductible,
    landed_cost_total, total, paid_total, due_total, invoice_status, receipt_status,
    payment_status, notes, reversed_by, created_at, updated_at, posted_at)
SELECT id, document_no, business_event_id, supplier_id, financial_date,
    receipt_date, fiscal_period_id, subtotal, discount_total, tax_deductible, tax_nondeductible,
    landed_cost_total, total, paid_total, due_total, invoice_status, receipt_status,
    payment_status, notes, reversed_by, created_at, updated_at, posted_at
FROM purchases;

DROP TABLE purchases;
ALTER TABLE purchases_new RENAME TO purchases;

CREATE INDEX idx_purchases_event ON purchases(business_event_id);
CREATE INDEX idx_purchases_supplier ON purchases(supplier_id);
CREATE INDEX idx_purchases_date ON purchases(financial_date);
CREATE INDEX idx_purchases_status ON purchases(invoice_status, receipt_status);

COMMIT;

PRAGMA foreign_keys = ON;
