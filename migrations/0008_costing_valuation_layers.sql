-- ============================================================
-- Migration 0008: ارزش‌گذاری، لایه‌های هزینه و کسری
-- ============================================================
-- FIX BUG-001: BOOLEAN → INTEGER
-- ============================================================

CREATE TABLE cost_layers (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    quantity_in INTEGER NOT NULL,
    quantity_remaining INTEGER NOT NULL,
    unit_cost INTEGER NOT NULL,
    total_cost INTEGER NOT NULL,
    remaining_value INTEGER NOT NULL,
    layer_date TEXT NOT NULL,
    sequence_no INTEGER NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    CHECK (quantity_in > 0),
    CHECK (quantity_remaining >= 0),
    CHECK (unit_cost >= 0),
    CHECK (total_cost >= 0),
    CHECK (remaining_value >= 0)
) STRICT;

CREATE TABLE cost_allocations (
    id TEXT PRIMARY KEY,
    cost_layer_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL,
    product_id TEXT NOT NULL,
    quantity_allocated INTEGER NOT NULL,
    unit_cost INTEGER NOT NULL,
    total_cost INTEGER NOT NULL,
    allocation_date TEXT NOT NULL,
    is_provisional INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (cost_layer_id) REFERENCES cost_layers(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    FOREIGN KEY (product_id) REFERENCES products(id),
    CHECK (quantity_allocated > 0),
    CHECK (unit_cost >= 0),
    CHECK (total_cost >= 0)
) STRICT;

CREATE TABLE moving_average_values (
    product_id TEXT PRIMARY KEY,
    quantity_total INTEGER NOT NULL DEFAULT 0,
    value_total INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (product_id) REFERENCES products(id),
    CHECK (quantity_total <> 0 OR value_total = 0)
) STRICT;

CREATE TABLE negative_stock_shortfalls (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    sale_item_id TEXT,
    shortfall_quantity INTEGER NOT NULL,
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
    FOREIGN KEY (business_event_id) REFERENCES business_events(id),
    CHECK (shortfall_quantity > 0),
    CHECK (settled_quantity >= 0),
    CHECK (settled_quantity <= shortfall_quantity)
) STRICT;

CREATE TABLE shortfall_settlements (
    id TEXT PRIMARY KEY,
    shortfall_id TEXT NOT NULL,
    purchase_item_id TEXT NOT NULL,
    settled_quantity INTEGER NOT NULL,
    actual_unit_cost INTEGER NOT NULL,
    actual_total INTEGER NOT NULL,
    provisional_total INTEGER NOT NULL,
    adjustment_amount INTEGER NOT NULL,
    settled_at INTEGER NOT NULL,
    FOREIGN KEY (shortfall_id) REFERENCES negative_stock_shortfalls(id),
    CHECK (settled_quantity > 0),
    CHECK (actual_unit_cost >= 0)
) STRICT;

CREATE TABLE pending_valuations (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    source_document_id TEXT NOT NULL,
    source_document_type TEXT NOT NULL,
    quantity INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'valued', 'blocked')),
    created_at INTEGER NOT NULL,
    resolved_at INTEGER,
    FOREIGN KEY (product_id) REFERENCES products(id)
) STRICT;

CREATE TABLE cost_revaluations (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    business_event_id TEXT NOT NULL,
    revaluation_type TEXT NOT NULL
        CHECK (revaluation_type IN ('shortfall_settlement', 'method_change', 'adjustment')),
    adjustment_amount INTEGER NOT NULL,
    reason TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (business_event_id) REFERENCES business_events(id)
) STRICT;

CREATE INDEX idx_cost_layers_product ON cost_layers(product_id, layer_date, sequence_no);
CREATE INDEX idx_cost_layers_active ON cost_layers(is_active) WHERE is_active = 1;
CREATE INDEX idx_cost_allocations_layer ON cost_allocations(cost_layer_id);
CREATE INDEX idx_cost_allocations_product ON cost_allocations(product_id);
CREATE INDEX idx_cost_allocations_source ON cost_allocations(source_document_id);
CREATE INDEX idx_shortfalls_product ON negative_stock_shortfalls(product_id, status);
CREATE INDEX idx_shortfalls_sale_item ON negative_stock_shortfalls(sale_item_id);
CREATE INDEX idx_shortfall_settles_shortfall ON shortfall_settlements(shortfall_id);
CREATE INDEX idx_pending_valuations_product ON pending_valuations(product_id, status);

CREATE TRIGGER trg_cost_allocations_check_remaining
BEFORE INSERT ON cost_allocations
FOR EACH ROW
BEGIN
    SELECT CASE
        WHEN (SELECT quantity_remaining FROM cost_layers WHERE id = NEW.cost_layer_id)
             < NEW.quantity_allocated
        THEN RAISE(ABORT, 'allocation exceeds remaining layer quantity')
    END;
END;

INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (8, 'costing_valuation_layers', strftime('%s', 'now') * 1000, '0008_checksum_placeholder');
