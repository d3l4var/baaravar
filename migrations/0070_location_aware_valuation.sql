-- ============================================================
-- Migration 0070: جدول‌های ارزش‌گذاری مکان‌محور (فاز ۱ ADR-005)
-- ============================================================
-- این migration فقط ساختار نسخهٔ مکان‌محور را می‌سازد و جدول‌های قدیمی را
-- دست‌نخورده می‌گذارد. پرکردن تاریخی با ابزار قطعی
-- (internal/costing.BackfillLocationValuation / scripts/backfill-location-valuation)
-- و در یک تراکنش انجام می‌شود و در صورت هر ابهام کل تراکنش را برمی‌گرداند.
-- ============================================================

CREATE TABLE valuation_layers (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    legacy_layer_id TEXT UNIQUE,
    quantity_in INTEGER NOT NULL CHECK (quantity_in > 0),
    quantity_remaining INTEGER NOT NULL CHECK (quantity_remaining >= 0),
    unit_cost INTEGER NOT NULL CHECK (unit_cost >= 0),
    total_cost INTEGER NOT NULL CHECK (total_cost >= 0),
    remaining_value INTEGER NOT NULL CHECK (remaining_value >= 0),
    layer_date TEXT NOT NULL,
    sequence_no INTEGER NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    UNIQUE (product_id, stock_location_id, sequence_no)
) STRICT;

CREATE INDEX idx_valuation_layers_product_location
    ON valuation_layers(product_id, stock_location_id, sequence_no);
CREATE INDEX idx_valuation_layers_event
    ON valuation_layers(business_event_id);

CREATE TABLE valuation_allocations (
    id TEXT PRIMARY KEY,
    layer_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL,
    product_id TEXT NOT NULL,
    quantity_allocated INTEGER NOT NULL CHECK (quantity_allocated > 0),
    unit_cost INTEGER NOT NULL CHECK (unit_cost >= 0),
    total_cost INTEGER NOT NULL CHECK (total_cost >= 0),
    allocation_date TEXT NOT NULL,
    is_provisional INTEGER NOT NULL DEFAULT 0,
    legacy_allocation_id TEXT UNIQUE,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (layer_id) REFERENCES valuation_layers(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id),
    FOREIGN KEY (product_id) REFERENCES products(id)
) STRICT;

CREATE INDEX idx_valuation_allocations_layer ON valuation_allocations(layer_id);

-- هر تخصیص باید به همان مکان لایه باشد؛ نقض این قاعده در سطح دیتابیس رد می‌شود.
CREATE TRIGGER trg_valuation_allocations_location_match
BEFORE INSERT ON valuation_allocations
WHEN (SELECT stock_location_id FROM valuation_layers WHERE id = NEW.layer_id) <> NEW.stock_location_id
BEGIN
    SELECT RAISE(ABORT, 'valuation allocation location must equal its layer location');
END;

CREATE TABLE valuation_averages (
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    quantity_total INTEGER NOT NULL DEFAULT 0,
    value_total INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (product_id, stock_location_id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id),
    CHECK (quantity_total <> 0 OR value_total = 0)
) STRICT;

CREATE TABLE valuation_shortfalls (
    id TEXT PRIMARY KEY,
    legacy_shortfall_id TEXT UNIQUE,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    sale_item_id TEXT,
    shortfall_quantity INTEGER NOT NULL CHECK (shortfall_quantity > 0),
    provisional_unit_cost INTEGER,
    provisional_total INTEGER,
    provisional_source TEXT
        CHECK (provisional_source IN ('last_cost', 'last_purchase', 'user_estimate', 'none')),
    settled_quantity INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'partial', 'settled', 'blocked')),
    created_at INTEGER NOT NULL,
    settled_at INTEGER,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id)
) STRICT;

CREATE INDEX idx_valuation_shortfalls_product_location
    ON valuation_shortfalls(product_id, stock_location_id, status);

CREATE TABLE valuation_settlements (
    id TEXT PRIMARY KEY,
    legacy_settlement_id TEXT UNIQUE,
    shortfall_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    purchase_item_id TEXT NOT NULL,
    settled_quantity INTEGER NOT NULL CHECK (settled_quantity > 0),
    actual_unit_cost INTEGER NOT NULL CHECK (actual_unit_cost >= 0),
    actual_total INTEGER NOT NULL,
    provisional_total INTEGER NOT NULL,
    adjustment_amount INTEGER NOT NULL,
    settled_at INTEGER NOT NULL,
    FOREIGN KEY (shortfall_id) REFERENCES valuation_shortfalls(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id)
) STRICT;

CREATE TABLE valuation_pending (
    id TEXT PRIMARY KEY,
    legacy_pending_id TEXT UNIQUE,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    shortfall_id TEXT REFERENCES valuation_shortfalls(id),
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    resolved_quantity INTEGER NOT NULL DEFAULT 0
        CHECK (resolved_quantity >= 0 AND resolved_quantity <= quantity),
    status TEXT NOT NULL CHECK (status IN ('pending', 'valued', 'blocked', 'cancelled')),
    created_at TEXT NOT NULL,
    resolved_at TEXT,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id)
) STRICT;

CREATE TABLE valuation_revaluations (
    id TEXT PRIMARY KEY,
    legacy_revaluation_id TEXT UNIQUE,
    product_id TEXT NOT NULL,
    stock_location_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    revaluation_type TEXT NOT NULL
        CHECK (revaluation_type IN ('shortfall_settlement', 'method_change', 'adjustment')),
    adjustment_amount INTEGER NOT NULL,
    reason TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (stock_location_id) REFERENCES stock_locations(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id)
) STRICT;

-- گزارش هر اجرای backfill برای حسابرسی اپراتور (فقط یک ردیف در هر اجرا).
CREATE TABLE location_valuation_migration_report (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    executed_at INTEGER NOT NULL,
    layers_mapped INTEGER NOT NULL,
    allocations_mapped INTEGER NOT NULL,
    averages_mapped INTEGER NOT NULL,
    shortfalls_mapped INTEGER NOT NULL,
    settlements_mapped INTEGER NOT NULL,
    pending_mapped INTEGER NOT NULL,
    revaluations_mapped INTEGER NOT NULL,
    legacy_value_total INTEGER NOT NULL,
    mapped_value_total INTEGER NOT NULL
) STRICT;
