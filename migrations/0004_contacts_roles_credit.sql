-- ============================================================
-- Migration 0004: اشخاص، نقش‌ها و سقف اعتبار
-- ============================================================
-- مدیریت مشتریان، تأمین‌کنندگان و سایر اشخاص.
-- مشتری و تأمین‌کننده یک موجودیت واحد به نام contacts هستند.
-- یک شخص می‌تواند هم مشتری باشد و هم تأمین‌کننده.
-- وابستگی: 0001 (settings)
-- ============================================================

-- --- جدول contacts ---
-- اطلاعات اشخاص (مشتری، تأمین‌کننده، یا هر دو)
CREATE TABLE contacts (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    contact_type TEXT NOT NULL
        CHECK (contact_type IN ('individual', 'organization')),
    national_id TEXT,                   -- کد ملی / شناسه ملی
    economic_code TEXT,                 -- کد اقتصادی
    phone TEXT,
    mobile TEXT,
    email TEXT,
    address TEXT,
    city TEXT,
    postal_code TEXT,
    notes TEXT,
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

-- --- جدول contact_roles ---
-- نقش‌های اشخاص (یک شخص می‌تواند چند نقش داشته باشد)
CREATE TABLE contact_roles (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    role_type TEXT NOT NULL
        CHECK (role_type IN ('customer', 'supplier', 'employee', 'other')),
    is_primary BOOLEAN NOT NULL DEFAULT 0,
    assigned_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id),
    UNIQUE (contact_id, role_type)
) STRICT;

-- --- جدول contact_credit_limits ---
-- سقف اعتبار مشتری
CREATE TABLE contact_credit_limits (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    credit_limit INTEGER NOT NULL DEFAULT 0
        CHECK (credit_limit >= 0),
    effective_from TEXT NOT NULL,        -- ISO-8601
    effective_until TEXT,
    set_by TEXT,                         -- کاربر تنظیم‌کننده
    reason TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id),
    CHECK (effective_until IS NULL OR effective_until > effective_from)
) STRICT;

-- --- جدول supplier_info ---
-- اطلاعات تکمیلی تأمین‌کنندگان (شماره بازاریاب)
-- کاربر صراحتاً درخواست «پیشنهاد شماره بازاریاب کالا هنگام کاهش موجودی» کرده است.
CREATE TABLE supplier_info (
    id TEXT PRIMARY KEY,
    contact_id TEXT NOT NULL,
    marketer_name TEXT,                  -- نام بازاریاب
    marketer_phone TEXT,                 -- شماره تلفن بازاریاب
    default_lead_days INTEGER,           -- زمان تحویل پیش‌فرض (روز)
    default_payment_terms TEXT,          -- شرایط پرداخت پیش‌فرض
    is_preferred BOOLEAN NOT NULL DEFAULT 0, -- تأمین‌کننده پیشنهادی
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id)
) STRICT;

-- --- جدول product_suppliers ---
-- ارتباط کالا با تأمین‌کننده (برای پیشنهاد شماره بازاریاب)
CREATE TABLE product_suppliers (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    contact_id TEXT NOT NULL,            -- تأمین‌کننده
    is_primary_supplier BOOLEAN NOT NULL DEFAULT 0,
    last_purchase_price INTEGER,         -- آخرین قیمت خرید (ریال)
    last_purchase_date TEXT,             -- ISO-8601
    lead_days INTEGER,                   -- زمان تحویل (روز)
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (contact_id)
        REFERENCES contacts(id),
    UNIQUE (product_id, contact_id)
) STRICT;

-- --- ایندکس‌ها ---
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

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (4, 'contacts_roles_credit_limits', strftime('%s', 'now') * 1000, '0004_checksum_placeholder');
