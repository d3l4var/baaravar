-- ============================================================
-- Migration 0006: اسناد خرید و فروش (با Snapshot)
-- ============================================================
-- ساختار هدر و اقلام فاکتور فروش و خرید.
-- قیمت و نام کالا در زمان ثبت Snapshot می‌شوند.
-- وابستگی: 0002 (business_events), 0003 (products), 0004 (contacts)
-- ============================================================

-- --- جدول sales ---
-- سربرگ فاکتور فروش
CREATE TABLE sales (
    id TEXT PRIMARY KEY,
    document_no TEXT NOT NULL,           -- شماره نمایشی (S-1405-000001)
    business_event_id TEXT NOT NULL,
    customer_id TEXT,                    -- NULL = فروش بدون مشتری (نقدی)
    financial_date TEXT NOT NULL,        -- ISO-8601
    fiscal_period_id TEXT NOT NULL,
    subtotal INTEGER NOT NULL DEFAULT 0, -- جمع اقلام قبل از تخفیف
    discount_total INTEGER NOT NULL DEFAULT 0,
    tax_total INTEGER NOT NULL DEFAULT 0,
    total INTEGER NOT NULL DEFAULT 0,    -- مبلغ نهایی
    paid_total INTEGER NOT NULL DEFAULT 0,  -- Projection از پرداخت‌ها
    due_total INTEGER NOT NULL DEFAULT 0,   -- Projection: total - paid_total
    document_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (document_status IN ('draft', 'posted', 'reversed')),
    payment_status TEXT NOT NULL DEFAULT 'unpaid'
        CHECK (payment_status IN ('unpaid', 'partial', 'paid', 'overpaid')),
    revenue_status TEXT NOT NULL DEFAULT 'pending'
        CHECK (revenue_status IN ('pending', 'recognized')),
    notes TEXT,
    reversed_by TEXT,                    -- شناسه سند معکوس
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    posted_at INTEGER,
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    FOREIGN KEY (customer_id)
        REFERENCES contacts(id),
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    CHECK (subtotal >= 0),
    CHECK (discount_total >= 0),
    CHECK (tax_total >= 0),
    CHECK (total >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

-- --- جدول sale_items ---
-- اقلام فاکتور فروش (با Snapshot)
CREATE TABLE sale_items (
    id TEXT PRIMARY KEY,
    sale_id TEXT NOT NULL,
    line_order INTEGER NOT NULL,
    product_id TEXT NOT NULL,
    product_unit_id TEXT NOT NULL,
    -- Snapshot اطلاعات کالا در زمان فروش
    product_name_snapshot TEXT NOT NULL,
    product_sku_snapshot TEXT NOT NULL,
    unit_name_snapshot TEXT NOT NULL,
    -- مقادیر
    quantity INTEGER NOT NULL,           -- مقدار در مقیاس واحد
    quantity_base INTEGER NOT NULL,      -- مقدار تبدیل‌شده به واحد پایه
    unit_price INTEGER NOT NULL,         -- قیمت واحد (ریال)
    line_discount INTEGER NOT NULL DEFAULT 0,
    line_tax INTEGER NOT NULL DEFAULT 0,
    line_total INTEGER NOT NULL,         -- مبلغ خالص ردیف
    -- بهای تمام‌شده
    cost_amount INTEGER,                 -- بهای تمام‌شده این ردیف
    cost_status TEXT NOT NULL DEFAULT 'pending'
        CHECK (cost_status IN ('valued', 'provisional', 'pending', 'revalued', 'blocked')),
    -- اطلاعات ردیف برگشتی
    returned_quantity INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (sale_id)
        REFERENCES sales(id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (product_unit_id)
        REFERENCES product_units(id),
    CHECK (quantity > 0),
    CHECK (unit_price >= 0),
    CHECK (line_total >= 0)
) STRICT;

-- --- جدول purchases ---
-- سربرگ فاکتور خرید
CREATE TABLE purchases (
    id TEXT PRIMARY KEY,
    document_no TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    supplier_id TEXT NOT NULL,
    financial_date TEXT NOT NULL,
    receipt_date TEXT,                   -- تاریخ دریافت کالا (ISO-8601)
    fiscal_period_id TEXT NOT NULL,
    subtotal INTEGER NOT NULL DEFAULT 0,
    discount_total INTEGER NOT NULL DEFAULT 0,
    tax_deductible INTEGER NOT NULL DEFAULT 0,  -- مالیات قابل اعتبار
    tax_nondeductible INTEGER NOT NULL DEFAULT 0, -- مالیات غیرقابل اعتبار
    landed_cost_total INTEGER NOT NULL DEFAULT 0, -- هزینه‌های جانبی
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
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    FOREIGN KEY (supplier_id)
        REFERENCES contacts(id),
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    CHECK (total >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

-- --- جدول purchase_items ---
-- اقلام فاکتور خرید
CREATE TABLE purchase_items (
    id TEXT PRIMARY KEY,
    purchase_id TEXT NOT NULL,
    line_order INTEGER NOT NULL,
    product_id TEXT NOT NULL,
    product_unit_id TEXT NOT NULL,
    -- Snapshot
    product_name_snapshot TEXT NOT NULL,
    product_sku_snapshot TEXT NOT NULL,
    unit_name_snapshot TEXT NOT NULL,
    -- مقادیر
    quantity INTEGER NOT NULL,
    quantity_base INTEGER NOT NULL,
    unit_price INTEGER NOT NULL,
    line_discount INTEGER NOT NULL DEFAULT 0,
    line_tax INTEGER NOT NULL DEFAULT 0,
    line_total INTEGER NOT NULL,
    -- هزینه جانبی تخصیص‌یافته
    landed_cost_allocated INTEGER NOT NULL DEFAULT 0,
    -- دریافت کالا
    received_quantity INTEGER NOT NULL DEFAULT 0,
    returned_quantity INTEGER NOT NULL DEFAULT 0,
    -- روش تخصیص هزینه جانبی
    landed_cost_method TEXT
        CHECK (landed_cost_method IN ('value', 'quantity', 'weight', 'volume', 'manual')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (purchase_id)
        REFERENCES purchases(id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (product_unit_id)
        REFERENCES product_units(id),
    CHECK (quantity > 0),
    CHECK (unit_price >= 0)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_sales_event ON sales(business_event_id);
CREATE INDEX idx_sales_customer ON sales(customer_id);
CREATE INDEX idx_sales_date ON sales(financial_date);
CREATE INDEX idx_sales_status ON sales(document_status);
CREATE INDEX idx_sales_period ON sales(fiscal_period_id);
CREATE INDEX idx_sale_items_sale ON sale_items(sale_id);
CREATE INDEX idx_sale_items_product ON sale_items(product_id);
CREATE INDEX idx_purchases_event ON purchases(business_event_id);
CREATE INDEX idx_purchases_supplier ON purchases(supplier_id);
CREATE INDEX idx_purchases_date ON purchases(financial_date);
CREATE INDEX idx_purchases_status ON purchases(invoice_status, receipt_status);
CREATE INDEX idx_purchase_items_purchase ON purchase_items(purchase_id);
CREATE INDEX idx_purchase_items_product ON purchase_items(product_id);

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (6, 'sales_purchases_documents', strftime('%s', 'now') * 1000, '0006_checksum_placeholder');
