// Package stocktake — انبارگردانی: شمارش فیزیکی، مغایرت‌گیری و صدور سند تعدیل
package stocktake

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/d3l4var/baaravar/internal/audit"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/stockadj"
)

// Service سرویس انبارگردانی
type Service struct {
	db  *sql.DB
	adj *stockadj.Service
}

// New ساخت سرویس
func New(db *sql.DB) *Service {
	return &Service{db: db, adj: stockadj.New(db)}
}

// Header سرصفحهٔ سند شمارش
type Header struct {
	ID            string `json:"id"`
	DocumentNo    string `json:"documentNo"`
	FinancialDate string `json:"financialDate"`
	Status        string `json:"status"`
	Notes         string `json:"notes,omitempty"`
	ItemCount     int64  `json:"itemCount"`
	DiffCount     int64  `json:"diffCount"`
	CreatedAt     int64  `json:"createdAt"`
}

// Item یک سطر شمارش (به تفکیک کالا و مکان دارایی)
type Item struct {
	ProductID    string `json:"productId"`
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	LocationID   string `json:"locationId"`
	LocationName string `json:"locationName"`
	ExpectedQty  int64  `json:"expectedQty"`
	CountedQty   int64  `json:"countedQty"`
	Difference   int64  `json:"difference"` // شمارش‌شده − سیستم
	UnitCost     int64  `json:"unitCost"`
}

// Detail سند شمارش با اقلام
type Detail struct {
	Header Header `json:"header"`
	Items  []Item `json:"items"`
}

// Create پیش‌نویس شمارش را با عکس فوری از موجودی فعلی می‌سازد.
// counted_qty با expected_qty مقداردهی می‌شود تا کاربر فقط مغایرت‌ها را ویرایش کند.
func (s *Service) Create(ctx context.Context, financialDate, notes string) (Detail, error) {
	if financialDate == "" {
		return Detail{}, domainerrors.New(domainerrors.CodeValidationFailed, "تاریخ شمارش الزامی است")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Detail{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	period, err := fiscal.RequireOpen(ctx, tx, financialDate)
	if err != nil {
		return Detail{}, err
	}

	year := financialDate
	if len(year) >= 4 {
		year = year[:4]
	}
	var seq int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(CAST(substr(document_no, length(?) + 2) AS INTEGER)), 0) + 1
		   FROM stocktakes WHERE fiscal_period_id = ? AND document_no LIKE ?`,
		"ST-"+year, period.ID, "ST-"+year+"-%").Scan(&seq); err != nil {
		return Detail{}, fmt.Errorf("cannot compute stocktake number: %w", err)
	}
	docNo := fmt.Sprintf("ST-%s-%06d", year, seq)

	takeID := ids.New("stk")
	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO stocktakes (id, document_no, financial_date, fiscal_period_id, status, notes, created_at)
		 VALUES (?, ?, ?, ?, 'draft', ?, ?)`,
		takeID, docNo, financialDate, period.ID, nullString(notes), now); err != nil {
		return Detail{}, fmt.Errorf("cannot insert stocktake: %w", err)
	}

	// عکس فوری موجودی به تفکیک (کالا، مکان دارایی): برای انبار اصلی همهٔ کالاهای
	// فعال (حتی با موجودی صفر، مثل قبل) و برای قرنطینه فقط کالاهایی که موجودی
	// غیرصفر در قرنطینه دارند. مرز گردش (movement seq) برای هر جفت جداست.
	rows, err := tx.QueryContext(ctx,
		`SELECT p.id, sl.id, COALESCE(SUM(sm.quantity_delta), 0), COALESCE(MAX(sm.rowid), 0)
		   FROM products p
		   JOIN stock_locations sl
		     ON sl.is_active = 1 AND sl.location_type IN ('sales', 'quarantine')
		   LEFT JOIN stock_movements sm
		     ON sm.product_id = p.id AND sm.stock_location_id = sl.id
		  WHERE p.is_active = 1 AND p.is_service = 0
		    AND (sl.location_type = 'sales' OR EXISTS (
		         SELECT 1 FROM stock_balances b
		          WHERE b.product_id = p.id AND b.stock_location_id = sl.id
		            AND b.quantity_balance <> 0))
		  GROUP BY p.id, sl.id
		  ORDER BY p.sku, sl.id`)
	if err != nil {
		return Detail{}, fmt.Errorf("cannot snapshot stock: %w", err)
	}
	type snap struct {
		productID   string
		locationID  string
		qty         int64
		movementSeq int64
	}
	var snaps []snap
	for rows.Next() {
		var sn snap
		if err := rows.Scan(&sn.productID, &sn.locationID, &sn.qty, &sn.movementSeq); err != nil {
			rows.Close()
			return Detail{}, fmt.Errorf("cannot scan snapshot: %w", err)
		}
		snaps = append(snaps, sn)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Detail{}, err
	}
	rows.Close()

	for _, sn := range snaps {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO stocktake_items
			 (id, stocktake_id, product_id, stock_location_id, expected_qty, counted_qty,
			  unit_cost, snapshot_movement_seq, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			ids.New("sti"), takeID, sn.productID, sn.locationID, sn.qty, sn.qty, sn.movementSeq, now); err != nil {
			return Detail{}, fmt.Errorf("cannot insert stocktake item: %w", err)
		}
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "create", EntityType: "stocktake", EntityID: takeID,
		Reason: "شمارش " + docNo,
	}); err != nil {
		return Detail{}, err
	}
	if err := tx.Commit(); err != nil {
		return Detail{}, fmt.Errorf("cannot commit stocktake: %w", err)
	}
	return s.Detail(ctx, takeID)
}

// SetCount مقدار شمارش‌شدهٔ یک کالا در انبار اصلی را در پیش‌نویس ثبت می‌کند.
func (s *Service) SetCount(ctx context.Context, takeID, productID string, counted int64) error {
	return s.SetCountAndUnitCostAt(ctx, takeID, productID, "loc-main", counted, nil)
}

// SetCountAndUnitCost مقدار فیزیکی و بهای اختیاری آن را در انبار اصلی ثبت می‌کند.
// این کار مانع قطعی‌شدن شمارش بین ثبت مقدار و بهای آن می‌شود.
func (s *Service) SetCountAndUnitCost(ctx context.Context, takeID, productID string, counted int64, unitCost *int64) error {
	return s.SetCountAndUnitCostAt(ctx, takeID, productID, "loc-main", counted, unitCost)
}

// SetCountAndUnitCostAt مقدار فیزیکی و بهای اختیاری یک (کالا، مکان) را در یک
// تراکنش ثبت می‌کند و مرز گردش همان (کالا، مکان) را ذخیره می‌کند (ADR-005).
func (s *Service) SetCountAndUnitCostAt(ctx context.Context, takeID, productID, locationID string, counted int64, unitCost *int64) error {
	if locationID == "" {
		locationID = "loc-main"
	}
	if counted < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "مقدار شمارش‌شده نمی‌تواند منفی باشد")
	}
	if unitCost != nil && *unitCost < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "بهای واحد نمی‌تواند منفی باشد")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin stocktake count update: %w", err)
	}
	defer tx.Rollback()

	if err := requireDraftStocktake(ctx, tx, takeID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE stocktake_items
		    SET counted_qty = ?, counted_at = ?,
		        counted_movement_seq = (SELECT COALESCE(MAX(rowid), 0) FROM stock_movements
		                                 WHERE product_id = ? AND stock_location_id = ?),
		        unit_cost = CASE WHEN ? IS NULL THEN unit_cost ELSE ? END
		  WHERE stocktake_id = ? AND product_id = ? AND stock_location_id = ?`,
		counted, time.Now().UTC().UnixMilli(), productID, locationID,
		nullableInt64(unitCost), nullableInt64(unitCost),
		takeID, productID, locationID)
	if err != nil {
		return fmt.Errorf("cannot update stocktake count: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot verify stocktake count update: %w", err)
	}
	if n != 1 {
		return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
			"این کالا در این مکان در سند شمارش نیست", productID+"@"+locationID)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit stocktake count: %w", err)
	}
	return nil
}

// SetUnitCost بهای واحد سطر انبار اصلی را فقط در پیش‌نویس ثبت می‌کند.
func (s *Service) SetUnitCost(ctx context.Context, takeID, productID string, cost int64) error {
	return s.SetUnitCostAt(ctx, takeID, productID, "loc-main", cost)
}

// SetUnitCostAt بهای واحد سطر یک (کالا، مکان) را فقط در پیش‌نویس ثبت می‌کند.
func (s *Service) SetUnitCostAt(ctx context.Context, takeID, productID, locationID string, cost int64) error {
	if locationID == "" {
		locationID = "loc-main"
	}
	if cost < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "بهای واحد نمی‌تواند منفی باشد")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin stocktake unit-cost update: %w", err)
	}
	defer tx.Rollback()
	if err := requireDraftStocktake(ctx, tx, takeID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE stocktake_items SET unit_cost = ?
		  WHERE stocktake_id = ? AND product_id = ? AND stock_location_id = ?`,
		cost, takeID, productID, locationID)
	if err != nil {
		return fmt.Errorf("cannot update unit cost: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot verify unit-cost update: %w", err)
	}
	if n != 1 {
		return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound,
			"این کالا در این مکان در سند شمارش نیست", productID+"@"+locationID)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit unit-cost update: %w", err)
	}
	return nil
}

func requireDraftStocktake(ctx context.Context, tx *sql.Tx, takeID string) error {
	var status string
	if err := tx.QueryRowContext(ctx,
		`SELECT status FROM stocktakes WHERE id = ?`, takeID).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "سند شمارش یافت نشد", takeID)
		}
		return fmt.Errorf("cannot load stocktake: %w", err)
	}
	if status != "draft" {
		return domainerrors.NewWithDetail(domainerrors.CodePostedDocImmutable,
			"شمارش قطعی‌شده قابل ویرایش نیست", status)
	}
	return nil
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

// Detail سند شمارش را با اقلام برمی‌گرداند.
func (s *Service) Detail(ctx context.Context, takeID string) (Detail, error) {
	var d Detail
	var notes sql.NullString
	var postedAt sql.NullInt64
	if err := s.db.QueryRowContext(ctx,
		`SELECT id, document_no, financial_date, status, notes, created_at, posted_at
		   FROM stocktakes WHERE id = ?`, takeID).
		Scan(&d.Header.ID, &d.Header.DocumentNo, &d.Header.FinancialDate,
			&d.Header.Status, &notes, &d.Header.CreatedAt, &postedAt); err != nil {
		if err == sql.ErrNoRows {
			return Detail{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "سند شمارش یافت نشد", takeID)
		}
		return Detail{}, fmt.Errorf("cannot load stocktake: %w", err)
	}
	d.Header.Notes = notes.String

	rows, err := s.db.QueryContext(ctx,
		`SELECT si.product_id, p.sku, p.name, si.stock_location_id, sl.name,
		        si.expected_qty + COALESCE((
		            SELECT SUM(sm.quantity_delta)
		              FROM stock_movements sm
		              WHERE sm.product_id = si.product_id
		               AND sm.stock_location_id = si.stock_location_id
		               AND sm.rowid > COALESCE(si.snapshot_movement_seq, 0)
		               AND sm.rowid <= COALESCE(si.counted_movement_seq, si.snapshot_movement_seq, 0)
		        ), 0) AS expected_at_count,
		        si.counted_qty, si.unit_cost
		   FROM stocktake_items si
		   JOIN stocktakes st ON st.id = si.stocktake_id
		   JOIN products p ON p.id = si.product_id
		   JOIN stock_locations sl ON sl.id = si.stock_location_id
		  WHERE si.stocktake_id = ?
		  ORDER BY p.sku, si.stock_location_id`, takeID)
	if err != nil {
		return Detail{}, fmt.Errorf("cannot load stocktake items: %w", err)
	}
	defer rows.Close()
	d.Items = []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ProductID, &it.SKU, &it.Name,
			&it.LocationID, &it.LocationName,
			&it.ExpectedQty, &it.CountedQty, &it.UnitCost); err != nil {
			return Detail{}, fmt.Errorf("cannot scan stocktake item: %w", err)
		}
		it.Difference = it.CountedQty - it.ExpectedQty
		if it.Difference != 0 {
			d.Header.DiffCount++
		}
		d.Header.ItemCount++
		d.Items = append(d.Items, it)
	}
	return d, rows.Err()
}

// Post مغایرت‌ها را قطعی می‌کند: برای هر اختلاف یک سند تعدیل انبار در همان
// تراکنش صادر می‌شود (اضافه‌شمارش = in، کسری = out). پیش‌نویس بدون اثر است.
func (s *Service) Post(ctx context.Context, takeID string) (Detail, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Detail{}, fmt.Errorf("cannot begin transaction: %w", err)
	}
	defer tx.Rollback()

	var date, status string
	if err := tx.QueryRowContext(ctx,
		`SELECT financial_date, status FROM stocktakes WHERE id = ?`, takeID).
		Scan(&date, &status); err != nil {
		if err == sql.ErrNoRows {
			return Detail{}, domainerrors.NewWithDetail(domainerrors.CodeDocumentNotFound, "سند شمارش یافت نشد", takeID)
		}
		return Detail{}, fmt.Errorf("cannot load stocktake: %w", err)
	}
	if status != "draft" {
		return Detail{}, domainerrors.NewWithDetail(domainerrors.CodeConflict,
			"این شمارش قبلاً قطعی شده است", status)
	}

	// Legacy drafts may contain edited counts without a timestamp. Their
	// physical count time cannot be reconstructed safely, so require recount
	// instead of silently applying a potentially duplicated stock adjustment.
	var untrackedCounts int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM stocktake_items
		  WHERE stocktake_id = ? AND counted_qty <> expected_qty
		    AND (snapshot_movement_seq IS NULL OR counted_movement_seq IS NULL)`,
		takeID).Scan(&untrackedCounts); err != nil {
		return Detail{}, fmt.Errorf("cannot validate count timestamps: %w", err)
	}
	if untrackedCounts > 0 {
		return Detail{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"برای قطعی‌سازی این پیش‌نویس قدیمی، مقدار شمارش‌شدهٔ اقلام دارای مغایرت را دوباره ثبت کنید")
	}

	type diffRow struct {
		productID  string
		locationID string
		diff       int64
		unitCost   int64
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT si.product_id, si.stock_location_id,
		        si.counted_qty - (
		            si.expected_qty + COALESCE((
		                SELECT SUM(sm.quantity_delta)
		                  FROM stock_movements sm
		                  WHERE sm.product_id = si.product_id
		               AND sm.stock_location_id = si.stock_location_id
		               AND sm.rowid > COALESCE(si.snapshot_movement_seq, 0)
		               AND sm.rowid <= COALESCE(si.counted_movement_seq, si.snapshot_movement_seq, 0)
		            ), 0)
		        ) AS difference,
		        si.unit_cost
		   FROM stocktake_items si
		   JOIN stocktakes st ON st.id = si.stocktake_id
		  WHERE si.stocktake_id = ?
		    AND si.counted_qty <> (
		        si.expected_qty + COALESCE((
		            SELECT SUM(sm.quantity_delta)
		              FROM stock_movements sm
		              WHERE sm.product_id = si.product_id
		               AND sm.stock_location_id = si.stock_location_id
		               AND sm.rowid > COALESCE(si.snapshot_movement_seq, 0)
		               AND sm.rowid <= COALESCE(si.counted_movement_seq, si.snapshot_movement_seq, 0)
		        ), 0)
		    )
		  ORDER BY si.product_id, si.stock_location_id`, takeID)
	if err != nil {
		return Detail{}, fmt.Errorf("cannot load differences: %w", err)
	}
	var diffs []diffRow
	for rows.Next() {
		var d diffRow
		if err := rows.Scan(&d.productID, &d.locationID, &d.diff, &d.unitCost); err != nil {
			rows.Close()
			return Detail{}, fmt.Errorf("cannot scan difference: %w", err)
		}
		diffs = append(diffs, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Detail{}, err
	}
	rows.Close()

	for _, d := range diffs {
		kind := stockadj.KindIn
		qty := d.diff
		if d.diff < 0 {
			kind = stockadj.KindOut
			qty = -d.diff
		}
		unitCost := d.unitCost
		if kind == stockadj.KindIn && unitCost <= 0 {
			// بهای واحد: آخرین قیمت خرید ثبت‌شده
			var lastPrice int64
			if err := tx.QueryRowContext(ctx,
				`SELECT COALESCE(pi.unit_price, 0)
				   FROM purchase_items pi JOIN purchases p ON p.id = pi.purchase_id
				  WHERE pi.product_id = ? AND p.invoice_status = 'posted'
				  ORDER BY p.financial_date DESC, p.created_at DESC LIMIT 1`,
				d.productID).Scan(&lastPrice); err != nil && err != sql.ErrNoRows {
				return Detail{}, fmt.Errorf("cannot read last price: %w", err)
			}
			unitCost = lastPrice
		}
		if kind == stockadj.KindIn && unitCost <= 0 {
			return Detail{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
				"برای اضافه‌شمارش کالای بدون سابقه خرید، بهای واحد را وارد کنید", d.productID)
		}
		if _, err := s.adj.CreateTx(ctx, tx, stockadj.Request{
			Kind: kind, ProductID: d.productID, Quantity: qty, UnitCost: unitCost,
			FinancialDate: date, Reason: "انبارگردانی", LocationID: d.locationID,
		}); err != nil {
			return Detail{}, err
		}
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`UPDATE stocktakes SET status = 'posted', posted_at = ? WHERE id = ?`, now, takeID); err != nil {
		return Detail{}, fmt.Errorf("cannot post stocktake: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Action: "post", EntityType: "stocktake", EntityID: takeID,
		Reason: fmt.Sprintf("قطعی‌سازی با %d مغایرت", len(diffs)),
	}); err != nil {
		return Detail{}, err
	}
	if err := tx.Commit(); err != nil {
		return Detail{}, fmt.Errorf("cannot commit stocktake: %w", err)
	}
	return s.Detail(ctx, takeID)
}

// List سندهای شمارش اخیر
func (s *Service) List(ctx context.Context, limit int) ([]Header, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT st.id, st.document_no, st.financial_date, st.status, COALESCE(st.notes, ''),
		        st.created_at,
		        (SELECT COUNT(*) FROM stocktake_items si WHERE si.stocktake_id = st.id),
		        (SELECT COUNT(*) FROM stocktake_items si
		          WHERE si.stocktake_id = st.id
		            AND si.counted_qty <> (
		                si.expected_qty + COALESCE((
		                    SELECT SUM(sm.quantity_delta)
		                      FROM stock_movements sm
		                      WHERE sm.product_id = si.product_id
		               AND sm.stock_location_id = si.stock_location_id
		               AND sm.rowid > COALESCE(si.snapshot_movement_seq, 0)
		               AND sm.rowid <= COALESCE(si.counted_movement_seq, si.snapshot_movement_seq, 0)
		                ), 0)
		            ))
		   FROM stocktakes st
		  ORDER BY st.created_at DESC
		  LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot list stocktakes: %w", err)
	}
	defer rows.Close()
	out := []Header{}
	for rows.Next() {
		var h Header
		if err := rows.Scan(&h.ID, &h.DocumentNo, &h.FinancialDate, &h.Status,
			&h.Notes, &h.CreatedAt, &h.ItemCount, &h.DiffCount); err != nil {
			return nil, fmt.Errorf("cannot scan stocktake: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
