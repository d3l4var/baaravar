-- ============================================================
-- Migration 0007: انبار، گردش موجودی و محل‌ها
-- ============================================================
-- stock_movements مرجع اصلی گردش مقداری است.
-- stock_balances صرفاً یک Projection است.
-- وابستگی: 0001 (stock_locations), 0002 (business_events), 0003 (products)
-- ============================================================

-- --- جدول stock_documents ---
-- سند انبار (ورود، خروج، انتقال، اصلاح)
CREATE TABLE stock_documents (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    document_type TEXT NOT NULL
        CHECK (document_type IN (
            'purchase_receipt',
            'sale_issue',
            'sales_return',
            'purchase_return',
            'adjustment_in',
            'adjustment_out',
            'opening_balance',
            'damage',
            'transfer'
        )),
    document_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (document_status IN ('draft', 'posted', 'reversed')),
    source_document_id TEXT,             -- سند مرتبط (sale_id, purchase_id, ...)
    source_document_type TEXT,
    financial_date TEXT NOT NULL,
    occurred_at INTEGER NOT NULL,
    reason TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id)
) STRICT;

-- --- جدول stock_movements ---
-- گردش تغییرناپذیر موجودی (مرجع اصلی)
-- ورود: مقدار مثبت، خروج: مقدار منفی
CREATE TABLE stock_movements (
    id TEXT PRIMARY KEY,
    stock_document_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    quantity_delta INTEGER NOT NULL,     -- تغییر مقدار (در واحد پایه)
    occurred_at INTEGER NOT NULL,
    sequence_no INTEGER NOT NULL,        -- ترتیب قطعی
    created_at INTEGER NOT NULL,
    FOREIGN KEY (stock_document_id)
        REFERENCES stock_documents(id),
    FOREIGN KEY (business_event_id)
        REFERENCES business_events(id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (stock_location_id)
        REFERENCES stock_locations(id),
    CHECK (quantity_delta <> 0),         -- حرکت صفر مجاز نیست
    UNIQUE (business_event_id, product_id, sequence_no)
) STRICT;

-- --- جدول stock_balances ---
-- مانده محاسبه‌شده (Projection) — قابل بازسازی از stock_movements
CREATE TABLE stock_balances (
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    quantity_balance INTEGER NOT NULL,   -- در واحد پایه
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (product_id, stock_location_id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (stock_location_id)
        REFERENCES stock_locations(id)
) STRICT;

-- --- جدول stock_adjustments ---
-- اصلاح موجودی با علت (شامل انبارگردانی)
CREATE TABLE stock_adjustments (
    id TEXT PRIMARY KEY,
    stock_document_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    quantity_before INTEGER NOT NULL,
    quantity_after INTEGER NOT NULL,
    adjustment_delta INTEGER NOT NULL,
    adjustment_type TEXT NOT NULL
        CHECK (adjustment_type IN (
            'counting',      -- انبارگردانی
            'damage',        -- ضایعات
            'loss',          -- کسری
            'surplus',       -- ما‌زاد
            'revaluation',   -- ارزش‌گذاری مجدد
            'other'
        )),
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (stock_document_id)
        REFERENCES stock_documents(id),
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (stock_location_id)
        REFERENCES stock_locations(id)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_stock_docs_event ON stock_documents(business_event_id);
CREATE INDEX idx_stock_docs_type ON stock_documents(document_type);
CREATE INDEX idx_stock_docs_date ON stock_documents(financial_date);
CREATE INDEX idx_stock_docs_source ON stock_documents(source_document_id, source_document_type);
CREATE INDEX idx_stock_movements_product ON stock_movements(product_id, occurred_at, sequence_no);
CREATE INDEX idx_stock_movements_location ON stock_movements(stock_location_id);
CREATE INDEX idx_stock_movements_event ON stock_movements(business_event_id);
CREATE INDEX idx_stock_adjustments_product ON stock_adjustments(product_id);

-- --- Trigger: محافظت از گردش تغییرناپذیر ---
-- جلوگیری از ویرایش و حذف مستقیم stock_movements پس از ثبت
-- قاعده: منطق پیچیده باید در Go باشد، Trigger فقط برای محافظت فیزیکی (REV-019)
CREATE TRIGGER trg_stock_movements_no_update
BEFORE UPDATE ON stock_movements
FOR EACH ROW
BEGIN
    SELECT CASE
        WHEN NEW.id <> OLD.id THEN
            RAISE(ABORT, 'stock_movements rows are immutable')
    END;
END;

CREATE TRIGGER trg_stock_movements_no_delete
BEFORE DELETE ON stock_movements
FOR EACH ROW
BEGIN
    SELECT RAISE(ABORT, 'stock_movements rows cannot be deleted');
END;

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (7, 'inventory_stock_movements', strftime('%s', 'now') * 1000, '0007_checksum_placeholder');
