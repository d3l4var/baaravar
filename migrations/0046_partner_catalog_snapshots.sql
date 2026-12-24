-- ============================================================
-- Migration 0046: Partner catalog/price snapshot store
-- ============================================================
-- مرجع: KEY-INT-001 + قرارداد Catalog/Price Snapshot v0.2 (Keyavar)
--       KEY-REQ-001 FR-A-01…FR-A-16، KEY-SPEC-BAARAVAR-ID-001 (شناسهٔ نصب)
-- این Migration فقط طرح‌واره است؛ snapshot در زمان درخواست شریک ساخته می‌شود
-- (internal/partner) و پس از ساخت تغییرناپذیر است.
-- شمارهٔ 0046: پس از ادغام 0045 (شناسهٔ نصب) در همین شاخه.
-- ============================================================

-- --- اعتبارنامه‌های شریک: فقط هش ذخیره می‌شود؛ هر اعتبارنامه به یک نصب و
--     یک یکپارچگی مصرف‌کننده گره می‌خورد (قرارداد §7) ---
CREATE TABLE IF NOT EXISTS partner_credentials (
    id TEXT PRIMARY KEY,
    installation_id TEXT NOT NULL,
    integration_id TEXT NOT NULL,
    scopes TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    created_at INTEGER NOT NULL,
    revoked_at INTEGER
) STRICT;

-- --- فرادادهٔ snapshot: تغییرناپذیر پس از ایجاد (§4.1) ---
CREATE TABLE IF NOT EXISTS partner_snapshots (
    id TEXT PRIMARY KEY,
    installation_id TEXT NOT NULL,
    integration_id TEXT NOT NULL,
    credential_id TEXT NOT NULL,
    contract_version TEXT NOT NULL,
    include_inactive INTEGER NOT NULL CHECK (include_inactive = 1),
    page_size INTEGER NOT NULL CHECK (page_size BETWEEN 1 AND 500),
    generated_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    item_count INTEGER NOT NULL CHECK (item_count >= 0),
    cursor_key TEXT NOT NULL,
    FOREIGN KEY (credential_id) REFERENCES partner_credentials(id),
    CHECK (expires_at >= generated_at + 86400000)
) STRICT;

-- --- اقلام snapshot: ماده‌ای‌شده و فقط‌خواندنی (ترتیب: کلید کامل tuple) ---
CREATE TABLE IF NOT EXISTS partner_snapshot_items (
    snapshot_id TEXT NOT NULL,
    source_product_id TEXT NOT NULL,
    source_product_unit_id TEXT NOT NULL,
    source_unit_id TEXT NOT NULL,
    sku TEXT,
    product_name TEXT NOT NULL,
    unit_name TEXT NOT NULL,
    item_state TEXT NOT NULL CHECK (item_state IN ('active', 'inactive')),
    factor_numerator INTEGER NOT NULL CHECK (factor_numerator > 0),
    factor_denominator INTEGER NOT NULL CHECK (factor_denominator > 0),
    price_status TEXT NOT NULL CHECK (price_status IN ('priced', 'unpriced')),
    price_amount_rial INTEGER CHECK (price_amount_rial IS NULL OR price_amount_rial >= 0),
    price_valid_from INTEGER,
    price_valid_until INTEGER,
    source_updated_at INTEGER NOT NULL,
    deactivated_at INTEGER,
    PRIMARY KEY (snapshot_id, source_product_id, source_product_unit_id),
    FOREIGN KEY (snapshot_id) REFERENCES partner_snapshots(id),
    CHECK (price_status = 'unpriced' OR price_amount_rial IS NOT NULL),
    CHECK (price_status = 'priced' OR (price_amount_rial IS NULL AND price_valid_from IS NULL AND price_valid_until IS NULL)),
    CHECK (item_state = 'inactive' OR deactivated_at IS NULL),
    CHECK (item_state = 'active' OR deactivated_at IS NOT NULL)
) STRICT;

-- --- کلیدهای idempotency ایجاد snapshot (§4.4) ---
CREATE TABLE IF NOT EXISTS partner_idempotency (
    installation_id TEXT NOT NULL,
    integration_id TEXT NOT NULL,
    idem_key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    snapshot_id TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    PRIMARY KEY (installation_id, integration_id, idem_key),
    FOREIGN KEY (snapshot_id) REFERENCES partner_snapshots(id)
) STRICT;

-- --- رویدادنگاری ممیزی سطح شریک (§9): بدون راز، بدون cursor ---
CREATE TABLE IF NOT EXISTS partner_audit_events (
    id TEXT PRIMARY KEY,
    timestamp INTEGER NOT NULL,
    event TEXT NOT NULL CHECK (event IN (
        'catalog_snapshot_created',
        'catalog_snapshot_page_served',
        'catalog_snapshot_expired',
        'catalog_snapshot_rejected'
    )),
    actor_id TEXT,
    integration_id TEXT,
    installation_id TEXT,
    snapshot_id TEXT,
    contract_version TEXT,
    outcome TEXT NOT NULL,
    item_count INTEGER,
    trace_id TEXT,
    created_at INTEGER NOT NULL
) STRICT;

-- --- تغییرناپذیری ماده‌ای‌شده در سطح پایگاه‌داده ---
CREATE TRIGGER IF NOT EXISTS trg_partner_snapshots_no_update
BEFORE UPDATE ON partner_snapshots
BEGIN
    SELECT RAISE(ABORT, 'partner snapshot metadata is immutable');
END;

CREATE TRIGGER IF NOT EXISTS trg_partner_snapshots_no_delete
BEFORE DELETE ON partner_snapshots
BEGIN
    SELECT RAISE(ABORT, 'partner snapshot metadata is immutable');
END;

CREATE TRIGGER IF NOT EXISTS trg_partner_snapshot_items_no_update
BEFORE UPDATE ON partner_snapshot_items
BEGIN
    SELECT RAISE(ABORT, 'partner snapshot items are immutable');
END;

CREATE TRIGGER IF NOT EXISTS trg_partner_snapshot_items_no_delete
BEFORE DELETE ON partner_snapshot_items
BEGIN
    SELECT RAISE(ABORT, 'partner snapshot items are immutable');
END;
