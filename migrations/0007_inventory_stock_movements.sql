-- ============================================================
-- Migration 0007: انبار، گردش موجودی و محل‌ها
-- ============================================================
-- FIX BUG-001: BOOLEAN → INTEGER (در این فایل BOOLEAN وجود ندارد)
-- FIX BUG-002: Trigger stock_movements_no_update — منطق اشتباه اصلاح شد
--   قدیم: فقط وقتی id تغییر می‌کرد abort می‌کرد (هرگز اتفاق نمی‌افتاد)
--   جدید: تمام UPDATE ها را блок می‌کند (گردش تغییرناپذیر است)
-- ============================================================

CREATE TABLE stock_documents (
    id TEXT PRIMARY KEY,
    business_event_id TEXT NOT NULL,
    document_type TEXT NOT NULL
        CHECK (document_type IN (
            'purchase_receipt', 'sale_issue', 'sales_return',
            'purchase_return', 'adjustment_in', 'adjustment_out',
            'opening_balance', 'damage', 'transfer'
        )),
    document_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (document_status IN ('draft', 'posted', 'reversed')),
    source_document_id TEXT,
    source_document_type TEXT,
    financial_date TEXT NOT NULL,
    occurred_at INTEGER NOT NULL,
    reason TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (business_event_id) REFERENCES business_events(id)
) STRICT;

CREATE TABLE stock_movements (
    id TEXT PRIMARY KEY,
    stock_document_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    quantity_delta INTEGER NOT NULL,
    occurred_at INTEGER NOT NULL,
    sequence_no INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (stock_document_id) REFERENCES stock_documents(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id),
    CHECK (quantity_delta <> 0),
    UNIQUE (business_event_id, product_id, sequence_no)
) STRICT;

CREATE TABLE stock_balances (
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    quantity_balance INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (product_id, stock_location_id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id)
) STRICT;

CREATE TABLE stock_adjustments (
    id TEXT PRIMARY KEY,
    stock_document_id TEXT NOT NULL,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    quantity_before INTEGER NOT NULL,
    quantity_after INTEGER NOT NULL,
    adjustment_delta INTEGER NOT NULL,
    adjustment_type TEXT NOT NULL
        CHECK (adjustment_type IN ('counting', 'damage', 'loss', 'surplus', 'revaluation', 'other')),
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (stock_document_id) REFERENCES stock_documents(id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id)
) STRICT;

CREATE INDEX idx_stock_docs_event ON stock_documents(business_event_id);
CREATE INDEX idx_stock_docs_type ON stock_documents(document_type);
CREATE INDEX idx_stock_docs_date ON stock_documents(financial_date);
CREATE INDEX idx_stock_docs_source ON stock_documents(source_document_id, source_document_type);
CREATE INDEX idx_stock_movements_product ON stock_movements(product_id, occurred_at, sequence_no);
CREATE INDEX idx_stock_movements_location ON stock_movements(stock_location_id);
CREATE INDEX idx_stock_movements_event ON stock_movements(business_event_id);
CREATE INDEX idx_stock_adjustments_product ON stock_adjustments(product_id);

-- --- Trigger: محافظت از گردش تغییرناپذیر ---
-- BUG-002 FIX: منطق اصلاح شد — تمام UPDATE ها مسدود می‌شوند
CREATE TRIGGER trg_stock_movements_no_update
BEFORE UPDATE ON stock_movements
FOR EACH ROW
BEGIN
    SELECT RAISE(ABORT, 'stock_movements rows are immutable — cannot update');
END;

CREATE TRIGGER trg_stock_movements_no_delete
BEFORE DELETE ON stock_movements
FOR EACH ROW
BEGIN
    SELECT RAISE(ABORT, 'stock_movements rows are immutable — cannot delete');
END;

INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (7, 'inventory_stock_movements', strftime('%s', 'now') * 1000, '0007_checksum_placeholder');
