-- ============================================================
-- Migration 0004: اشخاص، نقش‌ها و سقف اعتبار
-- ============================================================
-- FIX BUG-001: BOOLEAN → INTEGER
-- ============================================================

CREATE TABLE contacts (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    contact_type TEXT NOT NULL
        CHECK (contact_type IN ('individual', 'organization')),
    national_id TEXT,
    economic_code TEXT,
    phone TEXT,
    mobile TEXT,
    email TEXT,
    address TEXT,
    city TEXT,
    postal_code TEXT,
    notes TEXT,
    is_active INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE contact_roles (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    role_type TEXT NOT NULL
        CHECK (role_type IN ('customer', 'supplier', 'employee', 'other')),
    is_primary INTEGER NOT NULL DEFAULT 0,
    assigned_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    UNIQUE (contact_id, role_type)
) STRICT;

CREATE TABLE contact_credit_limits (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    credit_limit INTEGER NOT NULL DEFAULT 0
        CHECK (credit_limit >= 0),
    effective_from TEXT NOT NULL,
    effective_until TEXT,
    set_by TEXT,
    reason TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    CHECK (effective_until IS NULL OR effective_until > effective_from)
) STRICT;

CREATE TABLE supplier_info (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    marketer_name TEXT,
    marketer_phone TEXT,
    default_lead_days INTEGER,
    default_payment_terms TEXT,
    is_preferred INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id) REFERENCES contacts(id)
) STRICT;

CREATE TABLE product_suppliers (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    contact_id TEXT NOT NULL,
    is_primary_supplier INTEGER NOT NULL DEFAULT 0,
    last_purchase_price INTEGER,
    last_purchase_date TEXT,
    lead_days INTEGER,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id) REFERENCES products(id),
    FOREIGN KEY (contact_id) REFERENCES contacts(id),
    UNIQUE (product_id, contact_id)
) STRICT;

CREATE INDEX idx_contacts_name ON contacts(name);
CREATE INDEX idx_contacts_type ON contacts(contact_type);
CREATE INDEX idx_contacts_active ON contacts(is_active);
CREATE INDEX idx_contact_roles_contact ON contact_roles(contact_id);
CREATE INDEX idx_contact_roles_type ON contact_roles(role_type);
CREATE INDEX idx_credit_limits_contact ON contact_credit_limits(contact_id);
CREATE INDEX idx_supplier_info_contact ON supplier_info(contact_id);
CREATE INDEX idx_product_suppliers_product ON product_suppliers(product_id);
CREATE INDEX idx_product_suppliers_contact ON product_suppliers(contact_id);
CREATE INDEX idx_product_suppliers_primary ON product_suppliers(is_primary_supplier);

INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (4, 'contacts_roles_credit_limits', strftime('%s', 'now') * 1000, '0004_checksum_placeholder');
