-- ============================================================
-- Migration 0011: تخصیص تسویه، پرداخت ترکیبی و برگشت‌ها
-- ============================================================
-- مدل تخصیص دریافت/پرداخت به فاکتور (رابطه چند‌به‌چند).
-- برگشت از فروش و خرید با کنترل مقدار.
-- وابستگی: 0002 (business_events), 0006 (sales, purchases), 0010 (cash_transactions)
-- ============================================================

-- --- جدول receivables ---
-- مطالبات ایجادشده از فروش نسیه
CREATE TABLE receivables (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL
        CHECK (source_document_type IN ('sale', 'opening_balance')),
    business_event_id TEXT NOT NULL,
    original_amount INTEGER NOT NULL,
    allocated_amount INTEGER NOT NULL DEFAULT 0, -- مجموع تخصیص‌ها
    balance INTEGER NOT NULL,                 -- مانده: original - allocated
    due_date TEXT,                            -- سررسید (ISO-8601)
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'partial', 'settled', 'written_off')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id),
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    CHECK (original_amount > 0),
    CHECK (allocated_amount >= 0),
    CHECK (allocated_amount <= original_amount),
    CHECK (balance = original_amount - allocated_amount)
) STRICT;

-- --- جدول payables ---
-- بدهی‌های ایجادشده از خرید نسیه
CREATE TABLE payables (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL
        CHECK (source_document_type IN ('purchase', 'opening_balance')),
    business_event_id TEXT NOT NULL,
    original_amount INTEGER NOT NULL,
    allocated_amount INTEGER NOT NULL DEFAULT 0,
    balance INTEGER NOT NULL,
    due_date TEXT,
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'partial', 'settled', 'written_off')),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id),
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    CHECK (original_amount > 0),
    CHECK (allocated_amount >= 0),
    CHECK (allocated_amount <= original_amount),
    CHECK (balance = original_amount - allocated_amount)
) STRICT;

-- --- جدول receivable_allocations ---
-- تخصیص دریافت به مطالبات (چند‌به‌چند)
CREATE TABLE receivable_allocations (
    id TEXT PRIMARY KEY,
    cash_transaction_id TEXT NOT NULL,    -- تراکنش دریافت
    receivable_id TEXT NOT NULL,
    allocated_amount INTEGER NOT NULL,
    allocation_date TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (cash_transaction_id)
        REFERENCES cash_transactions(id),
    FOREIGN KEY (receivable_id)
        REFERENCES receivables(id),
    CHECK (allocated_amount > 0)
) STRICT;

-- --- جدول payable_allocations ---
-- تخصیص پرداخت به بدهی‌ها
CREATE TABLE payable_allocations (
    id TEXT PRIMARY KEY,
    cash_transaction_id TEXT NOT NULL,
    payable_id TEXT NOT NULL,
    allocated_amount INTEGER NOT NULL,
    allocation_date TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (cash_transaction_id)
        REFERENCES cash_transactions(id),
    FOREIGN KEY (payable_id)
        REFERENCES payables(id),
    CHECK (allocated_amount > 0)
) STRICT;

-- --- جدول sales_returns ---
-- سربرگ برگشت از فروش
CREATE TABLE sales_returns (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    original_sale_id TEXT NOT NULL,
    document_no TEXT NOT NULL,
    financial_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    return_total INTEGER NOT NULL,
    document_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (document_status IN ('draft', 'posted', 'reversed')),
    notes TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    FOREIGN KEY (original_sale_id)
        REFERENCES sales(id),
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    CHECK (return_total >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

-- --- جدول sales_return_items ---
-- اقلام برگشتی فروش با کنترل مقدار برگشت
CREATE TABLE sales_return_items (
    id TEXT PRIMARY KEY,
    sales_return_id TEXT NOT NULL,
    original_sale_item_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    return_quantity INTEGER NOT NULL,
    return_amount INTEGER NOT NULL,
    quality_status TEXT NOT NULL
        CHECK (quality_status IN ('sellable', 'defective', 'unsellable')),
    destination_location_id TEXT NOT NULL, -- محل مقصد (قابل فروش/قرنطینه/ضایعات)
    recovered_cost INTEGER,                -- بهای بازیابی‌شده از فروش اصلی
    created_at INTEGER NOT NULL,
    FOREIGN KEY (sales_return_id)
        REFERENCES sales_returns(id),
    FOREIGN KEY (original_sale_item_id)
        REFERENCES sale_items(id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (destination_location_id)
        REFERENCES stock_locations(id),
    CHECK (return_quantity > 0),
    CHECK (return_amount >= 0)
) STRICT;

-- --- جدول purchase_returns ---
-- سربرگ برگشت از خرید
CREATE TABLE purchase_returns (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    original_purchase_id TEXT NOT NULL,
    document_no TEXT NOT NULL,
    financial_date TEXT NOT NULL,
    fiscal_period_id TEXT NOT NULL,
    return_total INTEGER NOT NULL,
    document_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (document_status IN ('draft', 'posted', 'reversed')),
    notes TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    FOREIGN KEY (original_purchase_id)
        REFERENCES purchases(id),
    FOREIGN KEY (fiscal_period_id)
        REFERENCES fiscal_periods(id),
    CHECK (return_total >= 0),
    UNIQUE (document_no, fiscal_period_id)
) STRICT;

-- --- جدول purchase_return_items ---
-- اقلام برگشتی خرید
CREATE TABLE purchase_return_items (
    id TEXT PRIMARY KEY,
    purchase_return_id TEXT NOT NULL,
    original_purchase_item_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    return_quantity INTEGER NOT NULL,
    return_amount INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (purchase_return_id)
        REFERENCES purchase_returns(id),
    FOREIGN KEY (original_purchase_item_id)
        REFERENCES purchase_items(id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    CHECK (return_quantity > 0),
    CHECK (return_amount >= 0)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_receivables_contact ON receivables(contact_id, status);
CREATE INDEX idx_receivables_source ON receivables(source_document_id);
CREATE INDEX idx_receivables_due ON receivables(due_date) WHERE status IN ('open', 'partial');
CREATE INDEX idx_payables_contact ON payables(contact_id, status);
CREATE INDEX idx_payables_source ON payables(source_document_id);
CREATE INDEX idx_payables_due ON payables(due_date) WHERE status IN ('open', 'partial');
CREATE INDEX idx_recv_alloc_txn ON receivable_allocations(cash_transaction_id);
CREATE INDEX idx_recv_alloc_recv ON receivable_allocations(receivable_id);
CREATE INDEX idx_payb_alloc_txn ON payable_allocations(cash_transaction_id);
CREATE INDEX idx_payb_alloc_payb ON payable_allocations(payable_id);
CREATE INDEX idx_sales_returns_orig ON sales_returns(original_sale_id);
CREATE INDEX idx_sales_return_items_orig ON sales_return_items(original_sale_item_id);
CREATE INDEX idx_purchase_returns_orig ON purchase_returns(original_purchase_id);

-- --- Trigger: کنترل تخصیص از مبلغ تراکنش ---
CREATE TRIGGER trg_recv_alloc_check_transaction
BEFORE INSERT ON receivable_allocations
FOR EACH ROW
BEGIN
    SELECT CASE
        WHEN (SELECT amount FROM cash_transactions WHERE id = NEW.cash_transaction_id)
             < (SELECT COALESCE(SUM(allocated_amount), 0) + NEW.allocated_amount
                FROM receivable_allocations
                WHERE cash_transaction_id = NEW.cash_transaction_id)
        THEN RAISE(ABORT, 'allocation exceeds transaction amount')
    END;
END;

CREATE TRIGGER trg_payb_alloc_check_transaction
BEFORE INSERT ON payable_allocations
FOR EACH ROW
BEGIN
    SELECT CASE
        WHEN (SELECT amount FROM cash_transactions WHERE id = NEW.cash_transaction_id)
             < (SELECT COALESCE(SUM(allocated_amount), 0) + NEW.allocated_amount
                FROM payable_allocations
                WHERE cash_transaction_id = NEW.cash_transaction_id)
        THEN RAISE(ABORT, 'allocation exceeds transaction amount')
    END;
END;

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (11, 'allocations_returns', strftime('%s', 'now') * 1000, '0011_checksum_placeholder');
