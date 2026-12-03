-- ============================================================
-- Migration 0003: کالا، دسته‌بندی، واحد، بارکد و قیمت
-- ============================================================
-- مدیریت مشخصات کالا، تنوع بسته‌بندی و بارکد.
-- وابستگی: 0001 (settings, units)
-- ============================================================

-- --- جدول categories ---
-- دسته‌بندی درختی کالا
CREATE TABLE categories (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    code TEXT NOT NULL,
    parent_id TEXT,
    level INTEGER NOT NULL DEFAULT 1,
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (parent_id)
        REFERENCES categories(id),
    UNIQUE (code)
) STRICT;

-- --- جدول products ---
-- مشخصات اصلی کالا
CREATE TABLE products (
    id TEXT PRIMARY KEY,
    sku TEXT NOT NULL,                  -- کد داخلی یکتا
    name TEXT NOT NULL,
    category_id TEXT,
    base_unit_id TEXT NOT NULL,         -- واحد پایه
    cost_method TEXT NOT NULL DEFAULT 'moving_average'
        CHECK (cost_method IN ('moving_average', 'fifo')),
    min_stock INTEGER NOT NULL DEFAULT 0,
    max_stock INTEGER,
    description TEXT,
    is_active BOOLEAN NOT NULL DEFAULT 1,
    is_service BOOLEAN NOT NULL DEFAULT 0, -- کالا یا خدمت
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (category_id)
        REFERENCES categories(id),
    FOREIGN KEY (base_unit_id)
        REFERENCES units(id),
    UNIQUE (sku)
) STRICT;

-- --- جدول product_units ---
-- واحدهای مجاز هر کالا و ضریب تبدیل
-- ضریب تبدیل به‌صورت کسر دقیق صورت/مخرج ذخیره می‌شود (ADR-006).
CREATE TABLE product_units (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    unit_id TEXT NOT NULL,
    is_base BOOLEAN NOT NULL DEFAULT 0,  -- آیا واحد پایه است
    factor_numerator INTEGER NOT NULL,   -- صورت ضریب تبدیل
    factor_denominator INTEGER NOT NULL, -- مخرج ضریب تبدیل
    sell_price INTEGER,                  -- قیمت فروش به این واحد (ریال)
    purchase_price INTEGER,              -- قیمت خرید به این واحد (ریال)
    is_active BOOLEAN NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (unit_id)
        REFERENCES units(id),
    CHECK (factor_numerator > 0),
    CHECK (factor_denominator > 0),
    CHECK (sell_price IS NULL OR sell_price >= 0),
    CHECK (purchase_price IS NULL OR purchase_price >= 0),
    UNIQUE (product_id, unit_id)
) STRICT;

-- --- جدول product_barcodes ---
-- بارکدهای کالا و واحد بسته‌بندی
CREATE TABLE product_barcodes (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    product_unit_id TEXT NOT NULL,       -- واحد مربوط به این بارکد
    barcode TEXT NOT NULL,
    barcode_type TEXT NOT NULL DEFAULT 'ean13'
        CHECK (barcode_type IN ('ean13', 'ean8', 'upc', 'code128', 'internal')),
    is_primary BOOLEAN NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (product_unit_id)
        REFERENCES product_units(id),
    UNIQUE (barcode)                     -- بارکد یکتا
) STRICT;

-- --- جدول product_prices ---
-- تاریخچه قیمت خرید و فروش
-- قیمت جدید رکورد جدید ایجاد می‌کند. قیمت قدیمی حذف نمی‌شود.
CREATE TABLE product_prices (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    product_unit_id TEXT NOT NULL,
    price_type TEXT NOT NULL
        CHECK (price_type IN ('sale', 'purchase', 'wholesale', 'minimum_sale')),
    amount INTEGER NOT NULL              -- مبلغ به ریال
        CHECK (amount >= 0),
    valid_from INTEGER NOT NULL,
    valid_until INTEGER,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    FOREIGN KEY (product_unit_id)
        REFERENCES product_units(id),
    CHECK (valid_until IS NULL OR valid_until > valid_from)
) STRICT;

-- --- جدول product_cost_policies ---
-- روش بهای تمام‌شده کالا با تاریخ اعتبار
CREATE TABLE product_cost_policies (
    id TEXT PRIMARY KEY,
    product_id TEXT NOT NULL,
    cost_method TEXT NOT NULL
        CHECK (cost_method IN ('moving_average', 'fifo')),
    effective_from TEXT NOT NULL,        -- ISO-8601
    effective_until TEXT,
    change_reason TEXT,
    created_at INTEGER NOT NULL,
    FOREIGN KEY (product_id)
        REFERENCES products(id),
    CHECK (effective_until IS NULL OR effective_until > effective_from)
) STRICT;

-- --- ایندکس‌ها ---
CREATE INDEX idx_categories_parent ON categories(parent_id);
CREATE INDEX idx_categories_code ON categories(code);
CREATE INDEX idx_products_sku ON products(sku);
CREATE INDEX idx_products_category ON products(category_id);
CREATE INDEX idx_products_active ON products(is_active);
CREATE INDEX idx_product_units_product ON product_units(product_id);
CREATE INDEX idx_product_barcodes_barcode ON product_barcodes(barcode);
CREATE INDEX idx_product_barcodes_product ON product_barcodes(product_id);
CREATE INDEX idx_product_prices_product ON product_prices(product_id, price_type);
CREATE INDEX idx_product_prices_valid ON product_prices(valid_from, valid_until);
CREATE INDEX idx_product_cost_policies_product ON product_cost_policies(product_id);

-- --- داده‌های اولیه: دسته‌بندی ریشه ---
INSERT INTO categories (id, name, code, parent_id, level, is_active, created_at)
VALUES ('cat-root', 'همه کالاها', 'ROOT', NULL, 0, 1, strftime('%s', 'now') * 1000);

INSERT INTO categories (id, name, code, parent_id, level, is_active, created_at)
VALUES ('cat-food', 'مواد غذایی', 'FOOD', 'cat-root', 1, 1, strftime('%s', 'now') * 1000);

INSERT INTO categories (id, name, code, parent_id, level, is_active, created_at)
VALUES ('cat-drinks', 'نوشیدنی‌ها', 'DRINKS', 'cat-root', 1, 1, strftime('%s', 'now') * 1000);

INSERT INTO categories (id, name, code, parent_id, level, is_active, created_at)
VALUES ('cat-cleaning', 'شوینده‌ها', 'CLEAN', 'cat-root', 1, 1, strftime('%s', 'now') * 1000);

-- ثبت Migration
INSERT INTO schema_migrations (version, name, applied_at, checksum)
VALUES (3, 'products_categories_barcodes_prices', strftime('%s', 'now') * 1000, '0003_checksum_placeholder');
