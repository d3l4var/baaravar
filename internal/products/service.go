// Package products — مدیریت کالا، بارکد، واحد و قیمت
//
// قواعد کلیدی (PRD §4):
//   - SKU یکتا و بارکد یکتا برای هر کالا
//   - هر کالا دقیقاً یک واحد پایه دارد و واحدهای دیگر با کسر دقیق صورت/مخرج
//   - تغییر قیمت فعلی نباید فاکتورهای قبلی را تغییر دهد (تاریخچه قیمت)
package products

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
)

// BarcodeInput بارکد ورودی
type BarcodeInput struct {
	Barcode string
	Type    string // ean13 | ean8 | upc | code128 | internal
}

// CreateRequest درخواست ایجاد کالا
type CreateRequest struct {
	SKU        string
	Name       string
	CategoryID string
	BaseUnitID string
	CostMethod string // moving_average | fifo
	MinStock   int64
	Barcodes   []BarcodeInput
	SalePrice  int64 // اختیاری؛ صفر = بدون قیمت
	// DefaultSupplierID تأمین‌کننده پیش‌فرض برای پیشنهاد هنگام کمبود موجودی
	DefaultSupplierID string
}

// Product کالای ایجادشده
type Product struct {
	ID         string `json:"id"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	BaseUnitID string `json:"baseUnitId"`
	CostMethod string `json:"costMethod"`
	UnitRowID  string `json:"unitRowId"`
}

// Match نتیجه جست‌وجوی بارکد
type Match struct {
	ProductID         string `json:"productId"`
	SKU               string `json:"sku"`
	Name              string `json:"name"`
	ProductUnitRowID  string `json:"productUnitRowId"`
	UnitID            string `json:"unitId"`
	UnitName          string `json:"unitName"`
	FactorNumerator   int64  `json:"factorNumerator"`
	FactorDenominator int64  `json:"factorDenominator"`
	SalePrice         int64  `json:"salePrice"`
	HasPrice          bool   `json:"hasPrice"`
}

// Service سرویس کالا
type Service struct {
	db *sql.DB
}

// New ایجاد سرویس
func New(db *sql.DB) *Service { return &Service{db: db} }

// Create کالا را با واحد پایه، بارکدها و قیمت اولیه ایجاد می‌کند.
func (s *Service) Create(ctx context.Context, req CreateRequest) (Product, error) {
	if req.SKU == "" || req.Name == "" {
		return Product{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"کد کالا و نام کالا الزامی است")
	}
	if req.BaseUnitID == "" {
		req.BaseUnitID = "unit-piece"
	}
	if req.CostMethod == "" {
		req.CostMethod = "moving_average"
	}
	if req.CostMethod != "moving_average" && req.CostMethod != "fifo" {
		return Product{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"روش بهای تمام‌شده نامعتبر است", req.CostMethod)
	}
	if req.MinStock < 0 {
		return Product{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"حداقل موجودی نمی‌تواند منفی باشد")
	}
	for _, b := range req.Barcodes {
		if err := Validate(b.Barcode, b.Type); err != nil {
			return Product{}, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Product{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	id := ids.New("prd")
	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO products (id, sku, name, category_id, base_unit_id, cost_method, min_stock,
		                       is_active, is_service, default_supplier_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?, ?)`,
		id, req.SKU, req.Name, nullString(req.CategoryID), req.BaseUnitID, req.CostMethod,
		req.MinStock, nullString(req.DefaultSupplierID), now, now,
	); err != nil {
		return Product{}, mapSQLError(err, "کد کالا (SKU) تکراری است", req.SKU)
	}

	unitRowID := ids.New("pu")
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator,
		                            factor_denominator, is_active, created_at)
		 VALUES (?, ?, ?, 1, 1, 1, 1, ?)`,
		unitRowID, id, req.BaseUnitID, now,
	); err != nil {
		return Product{}, fmt.Errorf("cannot insert base product unit: %w", err)
	}

	for _, b := range req.Barcodes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO product_barcodes (id, product_id, product_unit_id, barcode, barcode_type, is_primary, created_at)
			 VALUES (?, ?, ?, ?, ?, 0, ?)`,
			ids.New("bc"), id, unitRowID, Normalize(b.Barcode), b.Type, now,
		); err != nil {
			return Product{}, mapSQLError(err, "بارکد تکراری است", b.Barcode)
		}
	}

	if req.SalePrice > 0 {
		if err := insertPrice(ctx, tx, id, unitRowID, "sale", req.SalePrice, now); err != nil {
			return Product{}, err
		}
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "product", EntityID: id, Reason: req.SKU,
	}); err != nil {
		return Product{}, err
	}
	if err := tx.Commit(); err != nil {
		return Product{}, fmt.Errorf("cannot commit product: %w", err)
	}
	return Product{ID: id, SKU: req.SKU, Name: req.Name, BaseUnitID: req.BaseUnitID,
		CostMethod: req.CostMethod, UnitRowID: unitRowID}, nil
}

// ListItem کالا در فهرست مدیریتی
type ListItem struct {
	ID         string `json:"id"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	UnitName   string `json:"unitName"`
	CostMethod string `json:"costMethod"`
	MinStock   int64  `json:"minStock"`
	SalePrice  int64  `json:"salePrice"`
	IsActive   bool   `json:"isActive"`
	// BaseUnitRowID شناسه ردیف واحد پایه در product_units (برای تغییر قیمت)
	BaseUnitRowID string `json:"baseUnitRowId"`
	CategoryID    string `json:"categoryId,omitempty"`
	CategoryName  string `json:"categoryName,omitempty"`
}

// List فهرست کالاها را به همراه واحد پایه و آخرین قیمت فروش برمی‌گرداند.
func (s *Service) List(ctx context.Context, includeInactive bool) ([]ListItem, error) {
	return s.ListFiltered(ctx, includeInactive, "")
}

// ListFiltered فهرست کالاها با فیلتر دسته‌بندی.
func (s *Service) ListFiltered(ctx context.Context, includeInactive bool, categoryID string) ([]ListItem, error) {
	query := `SELECT p.id, p.sku, p.name, u.name, p.cost_method, p.min_stock, p.is_active,
	                 COALESCE(pu.id, ''),
	                 COALESCE((SELECT pr.amount FROM product_prices pr
	                            WHERE pr.product_unit_id = pu.id AND pr.price_type = 'sale'
	                              AND pr.valid_until IS NULL
	                            ORDER BY pr.valid_from DESC LIMIT 1), 0),
	                 COALESCE(p.category_id, ''), COALESCE(c.name, '')
	            FROM products p
	            JOIN units u ON u.id = p.base_unit_id
	            LEFT JOIN product_units pu ON pu.product_id = p.id AND pu.is_base = 1
	            LEFT JOIN categories c ON c.id = p.category_id`
	conds := []string{}
	args := []any{}
	if !includeInactive {
		conds = append(conds, "p.is_active = 1")
	}
	if categoryID != "" {
		conds = append(conds, "p.category_id = ?")
		args = append(args, categoryID)
	}
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += ` ORDER BY p.name`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot list products: %w", err)
	}
	defer rows.Close()

	out := []ListItem{}
	for rows.Next() {
		var it ListItem
		var active int
		if err := rows.Scan(&it.ID, &it.SKU, &it.Name, &it.UnitName, &it.CostMethod,
			&it.MinStock, &active, &it.BaseUnitRowID, &it.SalePrice,
			&it.CategoryID, &it.CategoryName); err != nil {
			return nil, fmt.Errorf("cannot scan product: %w", err)
		}
		it.IsActive = active == 1
		out = append(out, it)
	}
	return out, rows.Err()
}

// UnitRow یک واحد کالا برای انتخاب در سند
type UnitRow struct {
	ID          string `json:"id"`
	UnitID      string `json:"unitId"`
	UnitName    string `json:"unitName"`
	IsBase      bool   `json:"isBase"`
	Numerator   int64  `json:"factorNumerator"`
	Denominator int64  `json:"factorDenominator"`
	SellPrice   int64  `json:"sellPrice"`
}

// Units واحدهای فعال یک کالا را برمی‌گرداند (واحد پایه اول).
func (s *Service) Units(ctx context.Context, productID string) ([]UnitRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pu.id, pu.unit_id, u.name, pu.is_base, pu.factor_numerator, pu.factor_denominator,
		        COALESCE((SELECT pr.amount FROM product_prices pr
		                   WHERE pr.product_unit_id = pu.id AND pr.price_type = 'sale'
		                     AND pr.valid_until IS NULL
		                   ORDER BY pr.valid_from DESC LIMIT 1), 0)
		   FROM product_units pu
		   JOIN units u ON u.id = pu.unit_id
		  WHERE pu.product_id = ? AND pu.is_active = 1
		  ORDER BY pu.is_base DESC, u.name`, productID)
	if err != nil {
		return nil, fmt.Errorf("cannot list product units: %w", err)
	}
	defer rows.Close()

	out := []UnitRow{}
	for rows.Next() {
		var u UnitRow
		var isBase int
		if err := rows.Scan(&u.ID, &u.UnitID, &u.UnitName, &isBase, &u.Numerator,
			&u.Denominator, &u.SellPrice); err != nil {
			return nil, fmt.Errorf("cannot scan product unit: %w", err)
		}
		u.IsBase = isBase == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

// AddUnit واحد معامله‌پذیر جدید (مثلاً کارتن ۲۴ عددی) اضافه می‌کند.
func (s *Service) AddUnit(ctx context.Context, productID, unitID string, numerator, denominator int64, sellPrice, purchasePrice *int64) (string, error) {
	if numerator <= 0 || denominator <= 0 {
		return "", domainerrors.NewWithDetail(domainerrors.CodeConversionInvalid,
			"ضریب تبدیل باید کسر مثبت باشد",
			fmt.Sprintf("%d/%d", numerator, denominator))
	}
	id := ids.New("pu")
	now := time.Now().UTC().UnixMilli()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator,
		                            factor_denominator, sell_price, purchase_price, is_active, created_at)
		 VALUES (?, ?, ?, 0, ?, ?, ?, ?, 1, ?)`,
		id, productID, unitID, numerator, denominator, sellPrice, purchasePrice, now,
	); err != nil {
		return "", mapSQLError(err, "این واحد قبلاً برای کالا ثبت شده است", unitID)
	}
	return id, nil
}

// AddBarcode بارکد جدید به کالا (واحد پایه) متصل می‌کند.
func (s *Service) AddBarcode(ctx context.Context, productID string, b BarcodeInput) (string, error) {
	if err := Validate(b.Barcode, b.Type); err != nil {
		return "", err
	}
	var unitRowID string
	if err := s.db.QueryRowContext(ctx,
		`SELECT id FROM product_units WHERE product_id = ? AND is_base = 1`, productID).Scan(&unitRowID); err != nil {
		if err == sql.ErrNoRows {
			return "", domainerrors.NewWithDetail(domainerrors.CodeProductNotFound,
				"کالا یا واحد پایه آن یافت نشد", productID)
		}
		return "", fmt.Errorf("cannot read base unit: %w", err)
	}
	id := ids.New("bc")
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO product_barcodes (id, product_id, product_unit_id, barcode, barcode_type, is_primary, created_at)
		 VALUES (?, ?, ?, ?, ?, 0, ?)`,
		id, productID, unitRowID, Normalize(b.Barcode), b.Type, time.Now().UTC().UnixMilli(),
	); err != nil {
		return "", mapSQLError(err, "بارکد تکراری است", b.Barcode)
	}
	return id, nil
}

// LookupByBarcode کالای متناظر با بارکد را همراه واحد و قیمت جاری برمی‌گرداند.
func (s *Service) LookupByBarcode(ctx context.Context, barcode string) (Match, error) {
	var m Match
	err := s.db.QueryRowContext(ctx,
		`SELECT p.id, p.sku, p.name, u.id, u.name, pu.factor_numerator, pu.factor_denominator, pu.id
		   FROM product_barcodes b
		   JOIN product_units pu ON pu.id = b.product_unit_id
		   JOIN products p ON p.id = b.product_id
		   JOIN units u ON u.id = pu.unit_id
		  WHERE b.barcode = ? AND p.is_active = 1`, Normalize(barcode)).
		Scan(&m.ProductID, &m.SKU, &m.Name, &m.UnitID, &m.UnitName,
			&m.FactorNumerator, &m.FactorDenominator, &m.ProductUnitRowID)
	if err == sql.ErrNoRows {
		return Match{}, domainerrors.NewWithDetail(domainerrors.CodeNotFound,
			"کالایی با این بارکد یافت نشد", barcode)
	}
	if err != nil {
		return Match{}, fmt.Errorf("cannot lookup barcode: %w", err)
	}

	// قیمت جاری فروش برای همان واحد
	var price int64
	err = s.db.QueryRowContext(ctx,
		`SELECT amount FROM product_prices
		  WHERE product_id = ? AND product_unit_id = ? AND price_type = 'sale'
		    AND valid_from <= ? AND (valid_until IS NULL OR valid_until > ?)
		  ORDER BY valid_from DESC LIMIT 1`,
		m.ProductID, m.ProductUnitRowID, time.Now().UTC().UnixMilli(), time.Now().UTC().UnixMilli()).Scan(&price)
	if err == nil {
		m.SalePrice = price
		m.HasPrice = true
	} else if err != sql.ErrNoRows {
		return Match{}, fmt.Errorf("cannot read current price: %w", err)
	}
	return m, nil
}

// SetPrice قیمت جدید ثبت می‌کند و قیمت قبلی را می‌بندد (تاریخچه حفظ می‌شود).
func (s *Service) SetPrice(ctx context.Context, productID, unitRowID, priceType string, amount int64, from time.Time) error {
	if amount < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "مبلغ قیمت نمی‌تواند منفی باشد")
	}
	switch priceType {
	case "sale", "purchase", "wholesale", "minimum_sale":
	default:
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"نوع قیمت نامعتبر است", priceType)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	fromMs := from.UTC().UnixMilli()
	// زمان اعتبار قیمت جدید باید بعد از قیمت باز فعلی باشد؛ در غیر این صورت
	// بازه‌های قیمت هم‌پوشانی یا معکوس می‌شوند.
	var prevFrom int64
	err = tx.QueryRowContext(ctx,
		`SELECT valid_from FROM product_prices
		  WHERE product_id = ? AND product_unit_id = ? AND price_type = ? AND valid_until IS NULL`,
		productID, unitRowID, priceType).Scan(&prevFrom)
	switch {
	case err == nil && fromMs == prevFrom:
		// قیمت قبلی در همان میلی‌ثانیه ثبت شده (ثبت سریع یا تست)؛ یک
		// میلی‌ثانیه جلو می‌بریم تا بازه‌ها هم‌پوشانی نکنند.
		fromMs = prevFrom + 1
	case err == nil && fromMs < prevFrom:
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"زمان اعتبار قیمت جدید باید بعد از قیمت فعلی باشد",
			fmt.Sprintf("قیمت فعلی از %d، قیمت جدید از %d", prevFrom, fromMs))
	case err != nil && err != sql.ErrNoRows:
		return fmt.Errorf("cannot read current price: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE product_prices SET valid_until = ?
		  WHERE product_id = ? AND product_unit_id = ? AND price_type = ? AND valid_until IS NULL`,
		fromMs, productID, unitRowID, priceType); err != nil {
		return fmt.Errorf("cannot close previous price: %w", err)
	}
	if err := insertPrice(ctx, tx, productID, unitRowID, priceType, amount, fromMs); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "update", EntityType: "product_price", EntityID: productID,
		Reason: fmt.Sprintf("%s=%d", priceType, amount),
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// Deactivate کالا را غیرفعال می‌کند (حذف فیزیکی کالای دارای سابقه مجاز نیست).
func (s *Service) Deactivate(ctx context.Context, productID string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE products SET is_active = 0, updated_at = ? WHERE id = ?`,
		time.Now().UTC().UnixMilli(), productID)
	if err != nil {
		return fmt.Errorf("cannot deactivate product: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot read affected rows: %w", err)
	}
	if n == 0 {
		return domainerrors.NewWithDetail(domainerrors.CodeProductNotFound, "کالا یافت نشد", productID)
	}
	return nil
}

func insertPrice(ctx context.Context, tx *sql.Tx, productID, unitRowID, priceType string, amount, fromMs int64) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO product_prices (id, product_id, product_unit_id, price_type, amount, valid_from, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ids.New("pp"), productID, unitRowID, priceType, amount, fromMs, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("cannot insert price: %w", err)
	}
	return nil
}

func mapSQLError(err error, message, detail string) error {
	if err == nil {
		return nil
	}
	if isUniqueViolation(err) {
		return domainerrors.NewWithDetail(domainerrors.CodeConflict, message, detail)
	}
	return fmt.Errorf("%s: %w", message, err)
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
