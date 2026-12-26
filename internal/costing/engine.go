// Package costing — موتور بهای تمام‌شده مکان‌محور (میانگین موزون متحرک و FIFO)
//
// قواعد کلیدی (ACCOUNTING_RULES §8، ADR-005):
//   - هر عملیات ارزش‌گذاری به یک مکان صریح (stock_location_id) نیاز دارد؛
//     جدول‌های valuation_* مکان‌محور هستند (Migration 0070/0071).
//   - مرجع میانگین موزون، مقدار و ارزش هر (کالا، مکان) است؛ نرخ مشتق می‌شود.
//   - در FIFO، لایه‌ها و تخصیص‌ها مکان‌دارند و شمارهٔ ترتیب هر (کالا، مکان) جداست.
//   - فروش از loc-main مصرف می‌کند و هرگز ارزش قرنطینه یا ضایعات را نمی‌گیرد؛
//     خروج از loc-quarantine مجاز نیست.
//   - کسری موجودی برای (کالا، مکان) ثبت و با ورود همان مکان تسویه می‌شود.
package costing

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/core/money"
)

// روش‌های بهای تمام‌شده
const (
	MethodMovingAverage = "moving_average"
	MethodFIFO          = "fifo"
)

// مکان‌های استاندارد
const (
	LocationMain       = "loc-main"
	LocationQuarantine = "loc-quarantine"
	LocationWaste      = "loc-waste"
)

// Result نتیجه محاسبه بهای تمام‌شده یک خروج
type Result struct {
	Amount            int64  // بهای تمام‌شده ثبت‌شده (شامل بخش موقت)
	Method            string // moving_average | fifo
	Provisional       bool   // آیا بخشی از بهای موقت است
	NeedsRevaluation  bool   // آیا پس از تسویه کسری نیاز به تعدیل دارد
	ProvisionalAmount int64  // مبلغ بخش موقت
	ShortfallID       string // شناسه کسری ثبت‌شده (در صورت وجود)
}

// Receipt ورود کالا (خرید یا اصلاح افزایشی) به یک مکان
type Receipt struct {
	EventID            string
	ProductID          string
	LocationID         string
	FinancialDate      string
	Quantity           int64
	UnitCost           int64
	TotalValue         int64
	SourceDocumentID   string
	SourceDocumentType string
	PurchaseItemID     string // اختیاری؛ برای اتصال تسویه کسری به قلم خرید
}

// Settlement نتیجه تسویه کسری‌های قبلی هنگام ورود جدید
type Settlement struct {
	SettledQuantity int64
	SettledValue    int64 // ارزش واقعی بخش تسویه‌شده (مبنای محاسبه ارزش باقی‌مانده)
	Adjustment      int64 // تعدیل بهای تمام‌شده (مثبت = افزایش بهای فروش‌رفته)
}

// RestoreRequest ورود کالای برگشتی با بهای بازیافتی به یک مکان
type RestoreRequest struct {
	EventID            string
	ProductID          string
	LocationID         string
	SaleItemID         string
	FinancialDate      string
	Quantity           int64
	Value              int64
	SourceDocumentID   string
	SourceDocumentType string
}

// IssueRequest درخواست محاسبه بهای خروج کالا از یک مکان
type IssueRequest struct {
	EventID            string
	ProductID          string
	LocationID         string
	FinancialDate      string
	Quantity           int64
	SourceDocumentID   string
	SourceDocumentType string
	SaleItemID         string
}

// CostMethodProvider قرارداد خواندن روش بهای تمام‌شدهٔ کالا (یافتهٔ H6/B5):
// موتور costing نباید جدول products را مستقیم بخواند؛ ماژول products این
// قرارداد را پیاده می‌کند (products.NewCostMethodProvider) و از مسیر
// NewWithProvider تزریق می‌شود.
type CostMethodProvider interface {
	CostMethodTx(ctx context.Context, tx *sql.Tx, productID string) (string, error)
	CostMethod(ctx context.Context, productID string) (string, error)
}

// Engine موتور بهای تمام‌شده
type Engine struct {
	db      *sql.DB
	methods CostMethodProvider
}

// New ایجاد موتور با Provider پیش‌فرض (سازگاری آزمون‌ها و ابزارهای مستقل).
func New(db *sql.DB) *Engine { return NewWithProvider(db, nil) }

// NewWithProvider ایجاد موتور با تزریق Provider روش بهای تمام‌شده؛ مسیر تولید
// از products.NewCostMethodProvider استفاده می‌کند تا مرز ماژولی حفظ شود.
func NewWithProvider(db *sql.DB, provider CostMethodProvider) *Engine {
	if provider == nil {
		provider = fallbackCostMethodProvider{db: db}
	}
	return &Engine{db: db, methods: provider}
}

// requireLocation وجود مکان را بررسی می‌کند؛ مکان خالی مجاز نیست (ADR-005).
func requireLocation(ctx context.Context, tx *sql.Tx, locationID string) error {
	if locationID == "" {
		return domainerrors.New(domainerrors.CodeValidationFailed,
			"مکان ارزش‌گذاری باید مشخص باشد")
	}
	var exists int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_locations WHERE id = ?`, locationID).Scan(&exists)
	if err != nil {
		return fmt.Errorf("cannot validate stock location: %w", err)
	}
	if exists == 0 {
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"مکان انبار یافت نشد", locationID)
	}
	return nil
}

// Receive ورود کالا را ثبت می‌کند: ابتدا کسری‌های همان مکان تسویه می‌شوند،
// سپس باقی مقدار به لایه/میانگین همان مکان اضافه می‌گردد.
func (e *Engine) Receive(ctx context.Context, tx *sql.Tx, r Receipt) (Settlement, error) {
	if r.Quantity <= 0 {
		return Settlement{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مقدار ورود کالا باید مثبت باشد")
	}
	if r.UnitCost < 0 || r.TotalValue < 0 {
		return Settlement{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"بهای واحد و ارزش کل نمی‌توانند منفی باشند")
	}
	if err := requireLocation(ctx, tx, r.LocationID); err != nil {
		return Settlement{}, err
	}
	totalValue := r.TotalValue
	if totalValue == 0 {
		calculated, err := money.MulInt64(r.Quantity, r.UnitCost)
		if err != nil {
			return Settlement{}, err
		}
		totalValue = calculated
	}
	method, err := e.methodOf(ctx, tx, r.ProductID)
	if err != nil {
		return Settlement{}, err
	}

	settlement, err := e.settleShortfalls(ctx, tx, r, totalValue)
	if err != nil {
		return Settlement{}, err
	}

	remaining := r.Quantity - settlement.SettledQuantity
	remainingValue := totalValue - settlement.SettledValue
	if remaining < 0 || remainingValue < 0 {
		return Settlement{}, fmt.Errorf("shortfall settlement exceeds receipt quantity or value")
	}

	switch method {
	case MethodMovingAverage:
		if err := e.addToMovingAverage(ctx, tx, r.ProductID, r.LocationID, r.Quantity, remainingValue); err != nil {
			return Settlement{}, err
		}
	case MethodFIFO:
		if remaining > 0 {
			if err := e.addLayer(ctx, tx, r, remaining, remainingValue); err != nil {
				return Settlement{}, err
			}
		}
	default:
		return Settlement{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"روش بهای تمام‌شده نامعتبر است", method)
	}
	return settlement, nil
}

// Issue بهای تمام‌شده خروج کالا را از مکان اعلام‌شده محاسبه و تخصیص‌ها را ثبت می‌کند.
// خروج از loc-quarantine برای فروش مجاز نیست؛ برای حذف/کسری کالای قرنطینه از WriteOff استفاده کنید.
func (e *Engine) Issue(ctx context.Context, tx *sql.Tx, req IssueRequest) (Result, error) {
	return e.issue(ctx, tx, req, false)
}

// WriteOff خروج کالای کنارگذاشته‌شده (کسری انبارگردانی، خسارت، ضایعات) را از
// مکان دارایی اعلام‌شده (انبار اصلی یا قرنطینه) با همان بهای دفتری آن مکان
// محاسبه می‌کند. برخلاف Issue، خروج از قرنطینه مجاز است چون فروش نیست و ارزش
// همان مکان به هزینه (۵۴۰۱) منتقل می‌شود؛ خروج از loc-waste (غیردارایی) رد می‌شود.
func (e *Engine) WriteOff(ctx context.Context, tx *sql.Tx, req IssueRequest) (Result, error) {
	if req.LocationID == LocationWaste {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"خروج کالا از مکان ضایعات مجاز نیست؛ ضایعات ارزش موجودی ندارد")
	}
	return e.issue(ctx, tx, req, true)
}

func (e *Engine) issue(ctx context.Context, tx *sql.Tx, req IssueRequest, allowQuarantine bool) (Result, error) {
	if req.Quantity <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مقدار خروج کالا باید مثبت باشد")
	}
	if err := requireLocation(ctx, tx, req.LocationID); err != nil {
		return Result{}, err
	}
	if !allowQuarantine && req.LocationID == LocationQuarantine {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"خروج کالا از مکان قرنطینه مجاز نیست؛ قرنطینه فقط با انتقال/تعیین وضعیت جابه‌جا می‌شود")
	}
	method, err := e.methodOf(ctx, tx, req.ProductID)
	if err != nil {
		return Result{}, err
	}

	var res Result
	switch method {
	case MethodMovingAverage:
		res, err = e.issueMovingAverage(ctx, tx, req)
	case MethodFIFO:
		res, err = e.issueFIFO(ctx, tx, req)
	default:
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"روش بهای تمام‌شده نامعتبر است", method)
	}
	if err != nil {
		return Result{}, err
	}
	res.Method = method
	return res, nil
}

// --- میانگین موزون متحرک (به تفکیک کالا + مکان) ---

func (e *Engine) addToMovingAverage(ctx context.Context, tx *sql.Tx, productID, locationID string, qtyDelta, valueDelta int64) error {
	var q, v int64
	err := tx.QueryRowContext(ctx,
		`SELECT quantity_total, value_total FROM valuation_averages
		  WHERE product_id = ? AND stock_location_id = ?`,
		productID, locationID).Scan(&q, &v)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("cannot read moving average: %w", err)
	}
	q, err = money.AddInt64(q, qtyDelta)
	if err != nil {
		return err
	}
	v, err = money.AddInt64(v, valueDelta)
	if err != nil {
		return err
	}
	if q < 0 {
		v = 0
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO valuation_averages (product_id, stock_location_id, quantity_total, value_total, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(product_id, stock_location_id) DO UPDATE SET
		   quantity_total = excluded.quantity_total,
		   value_total = excluded.value_total,
		   updated_at = excluded.updated_at`,
		productID, locationID, q, v, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("cannot upsert moving average: %w", err)
	}
	return nil
}

func (e *Engine) issueMovingAverage(ctx context.Context, tx *sql.Tx, req IssueRequest) (Result, error) {
	var q, v int64
	err := tx.QueryRowContext(ctx,
		`SELECT quantity_total, value_total FROM valuation_averages
		  WHERE product_id = ? AND stock_location_id = ?`,
		req.ProductID, req.LocationID).Scan(&q, &v)
	if err != nil && err != sql.ErrNoRows {
		return Result{}, fmt.Errorf("cannot read moving average: %w", err)
	}

	available := q
	if available < 0 {
		available = 0
	}
	real := req.Quantity
	if real > available {
		real = available
	}

	// نرخ موقت باید از وضعیت «پیش از خروج» همان مکان گرفته شود.
	var lastUnit int64
	if q > 0 && v > 0 {
		lastUnit = v / q
	}

	var cost int64
	if q > 0 && real > 0 {
		c, err := money.MulDiv(v, real, q)
		if err != nil {
			return Result{}, err
		}
		cost = c
	}

	newQty, err := money.AddInt64(q, -req.Quantity)
	if err != nil {
		return Result{}, err
	}
	newVal := v - cost
	if newQty < 0 {
		newVal = 0
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO valuation_averages (product_id, stock_location_id, quantity_total, value_total, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(product_id, stock_location_id) DO UPDATE SET
		   quantity_total = excluded.quantity_total,
		   value_total = excluded.value_total,
		   updated_at = excluded.updated_at`,
		req.ProductID, req.LocationID, newQty, newVal, time.Now().UTC().UnixMilli(),
	); err != nil {
		return Result{}, fmt.Errorf("cannot update moving average: %w", err)
	}

	res := Result{Amount: cost}
	short := req.Quantity - real
	if short > 0 {
		prov, err := e.recordShortfallWithCost(ctx, tx, req, short, lastUnit)
		if err != nil {
			return Result{}, err
		}
		res.Amount, err = money.AddInt64(res.Amount, prov.ProvisionalAmount)
		if err != nil {
			return Result{}, err
		}
		res.Provisional = true
		res.NeedsRevaluation = true
		res.ProvisionalAmount = prov.ProvisionalAmount
		res.ShortfallID = prov.ShortfallID
	}
	return res, nil
}

// --- FIFO (به تفکیک کالا + مکان) ---

func (e *Engine) addLayer(ctx context.Context, tx *sql.Tx, r Receipt, qty, value int64) error {
	var seq int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sequence_no), 0) + 1 FROM valuation_layers
		  WHERE product_id = ? AND stock_location_id = ?`,
		r.ProductID, r.LocationID).Scan(&seq); err != nil {
		return fmt.Errorf("cannot compute layer sequence: %w", err)
	}
	unitCost := int64(0)
	if qty > 0 {
		unitCost = value / qty
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO valuation_layers
		 (id, product_id, stock_location_id, business_event_id, source_document_id, legacy_layer_id,
		  quantity_in, quantity_remaining, unit_cost, total_cost, remaining_value, layer_date,
		  sequence_no, is_active, created_at)
		 VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		ids.New("vly"), r.ProductID, r.LocationID, r.EventID, r.SourceDocumentID, qty, qty,
		unitCost, value, value, r.FinancialDate, seq, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("cannot insert cost layer: %w", err)
	}
	return nil
}

func (e *Engine) issueFIFO(ctx context.Context, tx *sql.Tx, req IssueRequest) (Result, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, quantity_remaining, unit_cost, remaining_value FROM valuation_layers
		  WHERE product_id = ? AND stock_location_id = ? AND quantity_remaining > 0
		  ORDER BY layer_date, sequence_no`, req.ProductID, req.LocationID)
	if err != nil {
		return Result{}, fmt.Errorf("cannot read cost layers: %w", err)
	}
	type layer struct {
		id        string
		remaining int64
		unitCost  int64
		value     int64
	}
	var layers []layer
	for rows.Next() {
		var l layer
		if err := rows.Scan(&l.id, &l.remaining, &l.unitCost, &l.value); err != nil {
			rows.Close()
			return Result{}, fmt.Errorf("cannot scan cost layer: %w", err)
		}
		layers = append(layers, l)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Result{}, err
	}
	rows.Close()

	var (
		cost     int64
		need     = req.Quantity
		lastCost int64
	)
	for _, l := range layers {
		if need == 0 {
			break
		}
		take := need
		if take > l.remaining {
			take = l.remaining
		}
		allocCost := l.value
		if take < l.remaining {
			c, err := money.MulDiv(l.value, take, l.remaining)
			if err != nil {
				return Result{}, err
			}
			allocCost = c
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_allocations
			 (id, layer_id, stock_location_id, business_event_id, source_document_id, source_document_type,
			  product_id, quantity_allocated, unit_cost, total_cost, allocation_date, is_provisional,
			  legacy_allocation_id, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, NULL, ?)`,
			ids.New("vla"), l.id, req.LocationID, req.EventID, req.SourceDocumentID, req.SourceDocumentType,
			req.ProductID, take, l.unitCost, allocCost, req.FinancialDate, time.Now().UTC().UnixMilli(),
		); err != nil {
			return Result{}, fmt.Errorf("cannot insert cost allocation: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE valuation_layers
			    SET quantity_remaining = quantity_remaining - ?,
			        remaining_value = remaining_value - ?,
			        is_active = CASE WHEN quantity_remaining - ? = 0 THEN 0 ELSE is_active END
			  WHERE id = ?`,
			take, allocCost, take, l.id,
		); err != nil {
			return Result{}, fmt.Errorf("cannot update cost layer: %w", err)
		}
		cost, err = money.AddInt64(cost, allocCost)
		if err != nil {
			return Result{}, err
		}
		lastCost = l.unitCost
		need -= take
	}

	res := Result{Amount: cost}
	if need > 0 {
		if lastCost == 0 {
			lastCost = e.lastKnownUnitCost(ctx, tx, req.ProductID, req.LocationID)
		}
		res.ShortfallID, res.ProvisionalAmount = "", 0
		prov, err := e.recordShortfallWithCost(ctx, tx, req, need, lastCost)
		if err != nil {
			return Result{}, err
		}
		res.Amount, err = money.AddInt64(res.Amount, prov.ProvisionalAmount)
		if err != nil {
			return Result{}, err
		}
		res.Provisional = true
		res.NeedsRevaluation = true
		res.ProvisionalAmount = prov.ProvisionalAmount
		res.ShortfallID = prov.ShortfallID
	}
	return res, nil
}

// TransferRequest انتقال کالا بین دو مکان با حفظ بهای دفتری (بدون اثر سود/زیان).
type TransferRequest struct {
	EventID            string
	ProductID          string
	FromLocationID     string
	ToLocationID       string
	FinancialDate      string
	Quantity           int64
	SourceDocumentID   string
	SourceDocumentType string
}

// Transfer موجودی را از یک مکان به مکان دیگر با همان بهای دفتری منتقل می‌کند.
// FIFO: لایه‌های مبدأ به ترتیب قدیمی‌ترین مصرف و لایه‌های مقصد با همان بهای
// واحد و همان تاریخ لایه ساخته می‌شوند (حفظ سن لایه). میانگین موزون: ارزش
// متناسب منتقل و باقی‌ماندهٔ گردکردن در مبدأ می‌ماند. موجودی منفی/کسری برای
// انتقال مجاز نیست و هیچ رویداد درآمد/هزینه‌ای ساخته نمی‌شود.
// انتقال به/از مکان ضایعات نیز مجاز نیست؛ ضایعات غیردارایی است و ارزش آن
// فقط با شناسایی خسارت (WriteOff) تعیین تکلیف می‌شود (ADR-005).
func (e *Engine) Transfer(ctx context.Context, tx *sql.Tx, req TransferRequest) (Result, error) {
	if req.Quantity <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مقدار انتقال باید مثبت باشد")
	}
	if err := requireLocation(ctx, tx, req.FromLocationID); err != nil {
		return Result{}, err
	}
	if err := requireLocation(ctx, tx, req.ToLocationID); err != nil {
		return Result{}, err
	}
	if req.FromLocationID == req.ToLocationID {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مکان مبدأ و مقصد انتقال نباید یکسان باشند")
	}

	// ضایعات غیردارایی است و ارزش موجودی ندارد (ADR-005): ارزش انبار فقط با
	// شناسایی خسارت (WriteOff) از اصلی/قرنطینه به هزینه می‌رود. انتقال به/از
	// هر مکانی با نوع waste، ارزش را در مکانی بدون مسیر خروج حبس می‌کند و
	// تطبیق ارزش انبار با حساب کنترل موجودی ۱۳۰۱ را می‌شکند. گارد بر پایهٔ
	// location_type است تا مکان‌های سفارشی ضایعات را نیز پوشش دهد.
	var wasteLocations int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM stock_locations
		  WHERE id IN (?, ?) AND location_type = 'waste'`,
		req.FromLocationID, req.ToLocationID).Scan(&wasteLocations); err != nil {
		return Result{}, fmt.Errorf("cannot validate transfer locations for waste: %w", err)
	}
	if wasteLocations > 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"انتقال به/از مکان ضایعات مجاز نیست؛ ضایعات غیردارایی است و کالای آن فقط با شناسایی خسارت (WriteOff) تعیین تکلیف می‌شود")
	}

	method, err := e.methodOf(ctx, tx, req.ProductID)
	if err != nil {
		return Result{}, err
	}

	// انتقال، خرید/ورود جدید نیست و اطلاعات لازم برای ثبت تسویهٔ مالی کسری
	// (بهای واقعی تأمین و اتصال به قلم خرید) را ندارد. تا زمانی که کسری مقصد
	// باز است، انتقال را رد می‌کنیم تا موجودی فیزیکی با valuation shortfall
	// از هم جدا نشوند و در MA به حالت quantity=0/value>0 نرسیم.
	var unresolvedShortfalls int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM valuation_shortfalls
		  WHERE product_id = ? AND stock_location_id = ?
		    AND status IN ('pending', 'partial', 'blocked')`,
		req.ProductID, req.ToLocationID).Scan(&unresolvedShortfalls); err != nil {
		return Result{}, fmt.Errorf("cannot check destination shortfalls for transfer: %w", err)
	}
	if unresolvedShortfalls > 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"انتقال به مکانی با کسری ارزش‌گذاری حل‌نشده مجاز نیست؛ ابتدا کسری را از مسیر ورود یا برگشت تعیین تکلیف کنید")
	}

	var available int64
	if method == MethodFIFO {
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(quantity_remaining), 0) FROM valuation_layers
			  WHERE product_id = ? AND stock_location_id = ?`,
			req.ProductID, req.FromLocationID).Scan(&available); err != nil {
			return Result{}, fmt.Errorf("cannot read source layers for transfer: %w", err)
		}
	} else {
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(quantity_total, 0) FROM valuation_averages
			  WHERE product_id = ? AND stock_location_id = ?`,
			req.ProductID, req.FromLocationID).Scan(&available); err != nil && err != sql.ErrNoRows {
			return Result{}, fmt.Errorf("cannot read source average for transfer: %w", err)
		}
	}
	if available < req.Quantity {
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"موجودی مکان مبدأ برای انتقال کافی نیست",
			fmt.Sprintf("موجودی ارزش‌گذاری‌شده: %d، درخواست: %d", available, req.Quantity))
	}

	switch method {
	case MethodMovingAverage:
		var sQty, sVal int64
		if err := tx.QueryRowContext(ctx,
			`SELECT quantity_total, value_total FROM valuation_averages
			  WHERE product_id = ? AND stock_location_id = ?`,
			req.ProductID, req.FromLocationID).Scan(&sQty, &sVal); err != nil {
			return Result{}, fmt.Errorf("cannot read source average for transfer: %w", err)
		}
		moved, err := money.MulDiv(sVal, req.Quantity, sQty)
		if err != nil {
			return Result{}, err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE valuation_averages
			    SET quantity_total = quantity_total - ?, value_total = value_total - ?,
			        updated_at = ?
			  WHERE product_id = ? AND stock_location_id = ?`,
			req.Quantity, moved, time.Now().UTC().UnixMilli(), req.ProductID, req.FromLocationID); err != nil {
			return Result{}, fmt.Errorf("cannot update source average for transfer: %w", err)
		}
		if err := e.addToMovingAverage(ctx, tx, req.ProductID, req.ToLocationID, req.Quantity, moved); err != nil {
			return Result{}, err
		}
		return Result{Amount: moved, Method: method}, nil

	case MethodFIFO:
		rows, err := tx.QueryContext(ctx,
			`SELECT id, quantity_remaining, unit_cost, remaining_value, layer_date
			   FROM valuation_layers
			  WHERE product_id = ? AND stock_location_id = ? AND quantity_remaining > 0
			  ORDER BY layer_date, sequence_no`, req.ProductID, req.FromLocationID)
		if err != nil {
			return Result{}, fmt.Errorf("cannot read source layers for transfer: %w", err)
		}
		type srcLayer struct {
			id        string
			remaining int64
			unitCost  int64
			value     int64
			layerDate string
		}
		var layers []srcLayer
		for rows.Next() {
			var l srcLayer
			if err := rows.Scan(&l.id, &l.remaining, &l.unitCost, &l.value, &l.layerDate); err != nil {
				rows.Close()
				return Result{}, fmt.Errorf("cannot scan source layer: %w", err)
			}
			layers = append(layers, l)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return Result{}, err
		}
		rows.Close()

		need := req.Quantity
		var moved int64
		for _, l := range layers {
			if need == 0 {
				break
			}
			take := need
			if take > l.remaining {
				take = l.remaining
			}
			allocCost := l.value
			if take < l.remaining {
				c, err := money.MulDiv(l.value, take, l.remaining)
				if err != nil {
					return Result{}, err
				}
				allocCost = c
			}
			// مصرف از لایهٔ مبدأ با تخصیص نوع transfer (مکان تخصیص = مبدأ).
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO valuation_allocations
				 (id, layer_id, stock_location_id, business_event_id, source_document_id, source_document_type,
				  product_id, quantity_allocated, unit_cost, total_cost, allocation_date, is_provisional,
				  legacy_allocation_id, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, NULL, ?)`,
				ids.New("vla"), l.id, req.FromLocationID, req.EventID, req.SourceDocumentID, "transfer",
				req.ProductID, take, l.unitCost, allocCost, req.FinancialDate, time.Now().UTC().UnixMilli(),
			); err != nil {
				return Result{}, fmt.Errorf("cannot insert transfer allocation: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE valuation_layers
				    SET quantity_remaining = quantity_remaining - ?,
				        remaining_value = remaining_value - ?,
				        is_active = CASE WHEN quantity_remaining - ? = 0 THEN 0 ELSE is_active END
				  WHERE id = ?`,
				take, allocCost, take, l.id); err != nil {
				return Result{}, fmt.Errorf("cannot update source layer for transfer: %w", err)
			}
			// لایهٔ مقصد با همان بهای واحد و همان تاریخ لایه (سن لایه حفظ می‌شود).
			var seq int64
			if err := tx.QueryRowContext(ctx,
				`SELECT COALESCE(MAX(sequence_no), 0) + 1 FROM valuation_layers
				  WHERE product_id = ? AND stock_location_id = ?`,
				req.ProductID, req.ToLocationID).Scan(&seq); err != nil {
				return Result{}, fmt.Errorf("cannot compute destination layer sequence: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO valuation_layers
				 (id, product_id, stock_location_id, business_event_id, source_document_id, legacy_layer_id,
				  quantity_in, quantity_remaining, unit_cost, total_cost, remaining_value, layer_date,
				  sequence_no, is_active, created_at)
				 VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
				ids.New("vly"), req.ProductID, req.ToLocationID, req.EventID, req.SourceDocumentID,
				take, take, l.unitCost, allocCost, allocCost, l.layerDate, seq,
				time.Now().UTC().UnixMilli(),
			); err != nil {
				return Result{}, fmt.Errorf("cannot insert destination transfer layer: %w", err)
			}
			moved, err = money.AddInt64(moved, allocCost)
			if err != nil {
				return Result{}, err
			}
			need -= take
		}
		if need > 0 {
			return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
				"موجودی لایه‌های مکان مبدأ برای انتقال کافی نیست")
		}
		return Result{Amount: moved, Method: method}, nil

	default:
		return Result{}, domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"روش بهای تمام‌شده نامعتبر است", method)
	}
}

// --- کسری موجودی (به تفکیک کالا + مکان) ---

type shortfallResult struct {
	ShortfallID       string
	ProvisionalAmount int64
}

// recordShortfallWithCost کسری موجودی همان مکان را با نرخ موقت ثبت می‌کند.
func (e *Engine) recordShortfallWithCost(ctx context.Context, tx *sql.Tx, req IssueRequest, short, unitCost int64) (shortfallResult, error) {
	source := "last_cost"
	if unitCost <= 0 {
		source = "none"
		unitCost = 0
	}
	total, err := money.MulInt64(short, unitCost)
	if err != nil {
		return shortfallResult{}, err
	}
	id := ids.New("shf")
	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO valuation_shortfalls
		 (id, legacy_shortfall_id, product_id, stock_location_id, business_event_id, sale_item_id,
		  shortfall_quantity, provisional_unit_cost, provisional_total, provisional_source,
		  settled_quantity, status, created_at, settled_at,
		  returned_quantity, waste_returned_quantity, settled_returned_quantity)
		 VALUES (?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, 0, 'pending', ?, NULL, 0, 0, 0)`,
		id, req.ProductID, req.LocationID, req.EventID, nullString(req.SaleItemID), short,
		unitCost, total, source, now,
	); err != nil {
		return shortfallResult{}, fmt.Errorf("cannot insert shortfall: %w", err)
	}
	if unitCost == 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_pending
			 (id, legacy_pending_id, product_id, stock_location_id, shortfall_id, source_document_id,
			  source_document_type, quantity, resolved_quantity, status, created_at, resolved_at)
			 VALUES (?, NULL, ?, ?, ?, ?, ?, ?, 0, 'pending', ?, NULL)`,
			ids.New("pv"), req.ProductID, req.LocationID, id, req.SourceDocumentID, req.SourceDocumentType,
			short, now,
		); err != nil {
			return shortfallResult{}, fmt.Errorf("cannot insert pending valuation: %w", err)
		}
	}
	return shortfallResult{ShortfallID: id, ProvisionalAmount: total}, nil
}

// settleShortfalls کسری‌های معلق همان مکان را با ورود جدید تسویه می‌کند.
func (e *Engine) settleShortfalls(ctx context.Context, tx *sql.Tx, r Receipt, totalValue int64) (Settlement, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, shortfall_quantity, settled_quantity,
		        COALESCE(returned_quantity, 0), COALESCE(waste_returned_quantity, 0),
		        COALESCE(settled_returned_quantity, 0), COALESCE(provisional_unit_cost, 0)
		   FROM valuation_shortfalls
		  WHERE product_id = ? AND stock_location_id = ? AND status IN ('pending', 'partial')
		  ORDER BY created_at, id`, r.ProductID, r.LocationID)
	if err != nil {
		return Settlement{}, fmt.Errorf("cannot read shortfalls: %w", err)
	}
	type sh struct {
		id              string
		qty, settled    int64
		returned        int64
		wasteReturned   int64
		settledReturned int64
		provUnit        int64
	}
	var list []sh
	for rows.Next() {
		var s sh
		if err := rows.Scan(&s.id, &s.qty, &s.settled, &s.returned, &s.wasteReturned, &s.settledReturned, &s.provUnit); err != nil {
			rows.Close()
			return Settlement{}, fmt.Errorf("cannot scan shortfall: %w", err)
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Settlement{}, err
	}
	rows.Close()

	now := time.Now().UTC().UnixMilli()
	var out Settlement
	left := r.Quantity
	var allocatedQuantity int64
	for _, s := range list {
		if left == 0 {
			break
		}
		remaining := s.qty - s.settled - s.returned
		if remaining <= 0 {
			continue
		}
		take := left
		if take > remaining {
			take = remaining
		}
		actualTotal, err := money.ProportionalDelta(totalValue, allocatedQuantity, take, r.Quantity)
		if err != nil {
			return Settlement{}, err
		}
		allocatedQuantity, err = money.AddInt64(allocatedQuantity, take)
		if err != nil {
			return Settlement{}, err
		}
		provisionalPortion, err := money.MulInt64(take, s.provUnit)
		if err != nil {
			return Settlement{}, err
		}
		adjustment, err := money.AddInt64(actualTotal, -provisionalPortion)
		if err != nil {
			return Settlement{}, err
		}
		newSettled, err := money.AddInt64(s.settled, take)
		if err != nil {
			return Settlement{}, err
		}
		takeWaste := take
		if takeWaste > s.wasteReturned {
			takeWaste = s.wasteReturned
		}
		newWasteReturned := s.wasteReturned - takeWaste
		newSettledReturned, err := money.AddInt64(s.settledReturned, takeWaste)
		if err != nil {
			return Settlement{}, err
		}
		if newSettledReturned > newSettled {
			return Settlement{}, fmt.Errorf("settled-returned quantity exceeds settled shortfall %s", s.id)
		}
		status := "partial"
		if newSettled+s.returned >= s.qty {
			status = "settled"
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE valuation_shortfalls
			    SET settled_quantity = ?, settled_returned_quantity = ?,
			        waste_returned_quantity = ?, status = ?, settled_at = ?
			  WHERE id = ? AND settled_quantity = ? AND returned_quantity = ?
			    AND waste_returned_quantity = ? AND settled_returned_quantity = ?`,
			newSettled, newSettledReturned, newWasteReturned, status, now,
			s.id, s.settled, s.returned, s.wasteReturned, s.settledReturned)
		if err != nil {
			return Settlement{}, fmt.Errorf("cannot update shortfall: %w", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return Settlement{}, fmt.Errorf("shortfall changed during settlement: %s", s.id)
		}
		if err := e.updatePendingValuationOnResolution(ctx, tx, s.id, take, "valued"); err != nil {
			return Settlement{}, err
		}

		purchaseItem := r.PurchaseItemID
		if purchaseItem == "" {
			purchaseItem = r.SourceDocumentID
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_settlements
			 (id, legacy_settlement_id, shortfall_id, stock_location_id, purchase_item_id,
			  settled_quantity, actual_unit_cost, actual_total, provisional_total, adjustment_amount, settled_at)
			 VALUES (?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.New("shs"), s.id, r.LocationID, purchaseItem, take, r.UnitCost,
			actualTotal, provisionalPortion, adjustment, now,
		); err != nil {
			return Settlement{}, fmt.Errorf("cannot insert shortfall settlement: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_revaluations
			 (id, legacy_revaluation_id, product_id, stock_location_id, business_event_id,
			  revaluation_type, adjustment_amount, reason, created_at)
			 VALUES (?, NULL, ?, ?, ?, 'shortfall_settlement', ?, ?, ?)`,
			ids.New("crv"), r.ProductID, r.LocationID, r.EventID, adjustment,
			"تسویه کسری موجودی با ورود خرید", now,
		); err != nil {
			return Settlement{}, fmt.Errorf("cannot insert cost revaluation: %w", err)
		}
		out.SettledQuantity, err = money.AddInt64(out.SettledQuantity, take)
		if err != nil {
			return Settlement{}, err
		}
		out.SettledValue, err = money.AddInt64(out.SettledValue, actualTotal)
		if err != nil {
			return Settlement{}, err
		}
		out.Adjustment, err = money.AddInt64(out.Adjustment, adjustment)
		if err != nil {
			return Settlement{}, err
		}
		left -= take
	}
	return out, nil
}

// Restore ورود کالای برگشتی با بهای بازیافتی را به مکان مقصد ثبت می‌کند.
func (e *Engine) Restore(ctx context.Context, tx *sql.Tx, r RestoreRequest) error {
	if r.Quantity <= 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "مقدار کالای برگشتی باید مثبت باشد")
	}
	if r.Value < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "بهای بازیافتی نمی‌تواند منفی باشد")
	}
	if err := requireLocation(ctx, tx, r.LocationID); err != nil {
		return err
	}
	resolvedQty, resolvedValue, err := e.resolveShortfallsByReturn(ctx, tx, r.SaleItemID, r.Quantity)
	if err != nil {
		return err
	}
	if resolvedQty > r.Quantity || resolvedValue > r.Value {
		return fmt.Errorf("returned shortfall resolution exceeds returned quantity or cost")
	}
	stockQty := r.Quantity - resolvedQty
	stockValue := r.Value - resolvedValue
	if stockQty == 0 && stockValue != 0 {
		return fmt.Errorf("returned stock has value without a remaining quantity")
	}
	method, err := e.methodOf(ctx, tx, r.ProductID)
	if err != nil {
		return err
	}
	switch method {
	case MethodMovingAverage:
		return e.addToMovingAverage(ctx, tx, r.ProductID, r.LocationID, r.Quantity, stockValue)
	case MethodFIFO:
		if stockQty == 0 {
			return nil
		}
		var seq int64
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(sequence_no), 0) + 1 FROM valuation_layers
			  WHERE product_id = ? AND stock_location_id = ?`,
			r.ProductID, r.LocationID).Scan(&seq); err != nil {
			return fmt.Errorf("cannot compute layer sequence: %w", err)
		}
		unitCost := stockValue / stockQty
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_layers
			 (id, product_id, stock_location_id, business_event_id, source_document_id, legacy_layer_id,
			  quantity_in, quantity_remaining, unit_cost, total_cost, remaining_value, layer_date,
			  sequence_no, is_active, created_at)
			 VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
			ids.New("vly"), r.ProductID, r.LocationID, r.EventID, r.SourceDocumentID, stockQty, stockQty,
			unitCost, stockValue, stockValue, r.FinancialDate, seq, time.Now().UTC().UnixMilli(),
		); err != nil {
			return fmt.Errorf("cannot insert return cost layer: %w", err)
		}
		return nil
	default:
		return domainerrors.NewWithDetail(domainerrors.CodeValidationFailed,
			"روش بهای تمام‌شده نامعتبر است", method)
	}
}

// MarkWasteReturned records open shortfall units returned as waste.
func (e *Engine) MarkWasteReturned(ctx context.Context, tx *sql.Tx, shortfallID string, quantity int64) error {
	if quantity <= 0 {
		return nil
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE valuation_shortfalls
		    SET waste_returned_quantity = waste_returned_quantity + ?
		  WHERE id = ? AND status IN ('pending', 'partial')
		    AND settled_quantity + returned_quantity + waste_returned_quantity + ? <= shortfall_quantity`,
		quantity, shortfallID, quantity)
	if err != nil {
		return fmt.Errorf("cannot mark waste-returned shortfall: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("waste-return quantity exceeds outstanding shortfall %s", shortfallID)
	}
	return nil
}

// MarkSettledReturned records returns of units already valued by purchase receipts.
func (e *Engine) MarkSettledReturned(ctx context.Context, tx *sql.Tx, shortfallID string, quantity int64) error {
	if quantity <= 0 {
		return nil
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE valuation_shortfalls
		    SET settled_returned_quantity = settled_returned_quantity + ?
		  WHERE id = ? AND settled_returned_quantity + ? <= settled_quantity`,
		quantity, shortfallID, quantity)
	if err != nil {
		return fmt.Errorf("cannot mark settled shortfall returned: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("settled-return quantity exceeds settled shortfall %s", shortfallID)
	}
	return nil
}

// resolveShortfallsByReturn کسری مربوط به قلم فروش را (در مکان خروج همان فروش)
// با برگشت تسویه می‌کند؛ هر قلم فروش فقط به یک کسری در loc-main گره می‌خورد.
func (e *Engine) resolveShortfallsByReturn(ctx context.Context, tx *sql.Tx, saleItemID string, quantity int64) (resolvedQty, resolvedValue int64, err error) {
	if saleItemID == "" || quantity <= 0 {
		return 0, 0, nil
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, shortfall_quantity, settled_quantity, returned_quantity,
		        waste_returned_quantity, COALESCE(provisional_unit_cost, 0)
		   FROM valuation_shortfalls
		  WHERE sale_item_id = ? AND status IN ('pending', 'partial')
		  ORDER BY created_at, id`, saleItemID)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot read sale shortfalls for return: %w", err)
	}
	type shortfall struct {
		id                                              string
		qty, settled, returned, wasteReturned, provUnit int64
	}
	var list []shortfall
	for rows.Next() {
		var s shortfall
		if err := rows.Scan(&s.id, &s.qty, &s.settled, &s.returned, &s.wasteReturned, &s.provUnit); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("cannot scan sale shortfall for return: %w", err)
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, err
	}
	rows.Close()

	left := quantity
	for _, s := range list {
		if left == 0 {
			break
		}
		remaining := s.qty - s.settled - s.returned - s.wasteReturned
		if remaining <= 0 {
			continue
		}
		take := left
		if take > remaining {
			take = remaining
		}
		newReturned, err := money.AddInt64(s.returned, take)
		if err != nil {
			return 0, 0, err
		}
		resolvedTotal, err := money.AddInt64(s.settled, newReturned)
		if err != nil {
			return 0, 0, err
		}
		status := "partial"
		if resolvedTotal >= s.qty {
			status = "settled"
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE valuation_shortfalls
			    SET returned_quantity = ?, status = ?
			  WHERE id = ? AND settled_quantity = ? AND returned_quantity = ?
			    AND waste_returned_quantity = ?`,
			newReturned, status, s.id, s.settled, s.returned, s.wasteReturned)
		if err != nil {
			return 0, 0, fmt.Errorf("cannot resolve returned shortfall: %w", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return 0, 0, fmt.Errorf("shortfall changed during return resolution: %s", s.id)
		}
		finalStatus := "cancelled"
		if s.settled > 0 {
			finalStatus = "valued"
		}
		if err := e.updatePendingValuationOnResolution(ctx, tx, s.id, take, finalStatus); err != nil {
			return 0, 0, err
		}
		value, err := money.MulInt64(take, s.provUnit)
		if err != nil {
			return 0, 0, err
		}
		resolvedQty, err = money.AddInt64(resolvedQty, take)
		if err != nil {
			return 0, 0, err
		}
		resolvedValue, err = money.AddInt64(resolvedValue, value)
		if err != nil {
			return 0, 0, err
		}
		left -= take
	}
	return resolvedQty, resolvedValue, nil
}

func (e *Engine) updatePendingValuationOnResolution(ctx context.Context, tx *sql.Tx, shortfallID string, quantity int64, finalStatus string) error {
	if quantity <= 0 {
		return nil
	}
	now := time.Now().UTC().UnixMilli()
	_, err := tx.ExecContext(ctx,
		`UPDATE valuation_pending
		    SET resolved_quantity = MIN(quantity, resolved_quantity + ?),
		        status = CASE WHEN resolved_quantity + ? >= quantity THEN ? ELSE status END,
		        resolved_at = CASE WHEN resolved_quantity + ? >= quantity THEN ? ELSE resolved_at END
		  WHERE shortfall_id = ? AND status = 'pending'`,
		quantity, quantity, finalStatus, quantity, now, shortfallID)
	if err != nil {
		return fmt.Errorf("cannot update pending valuation resolution: %w", err)
	}
	return nil
}

// lastKnownUnitCost نرخ شناخته‌شدهٔ کالا را ابتدا در همان مکان و سپس در کل
// مکان‌ها جست‌وجو می‌کند (برای نرخ موقت کسری مکان‌محور).
func (e *Engine) lastKnownUnitCost(ctx context.Context, tx *sql.Tx, productID, locationID string) int64 {
	var unit int64
	if locationID != "" {
		err := tx.QueryRowContext(ctx,
			`SELECT unit_cost FROM valuation_layers
			  WHERE product_id = ? AND stock_location_id = ?
			  ORDER BY layer_date DESC, sequence_no DESC LIMIT 1`,
			productID, locationID).Scan(&unit)
		if err == nil {
			return unit
		}
		var q, v int64
		if err := tx.QueryRowContext(ctx,
			`SELECT quantity_total, value_total FROM valuation_averages
			  WHERE product_id = ? AND stock_location_id = ?`,
			productID, locationID).Scan(&q, &v); err == nil && q > 0 {
			return v / q
		}
	}
	err := tx.QueryRowContext(ctx,
		`SELECT unit_cost FROM valuation_layers WHERE product_id = ?
		  ORDER BY layer_date DESC, sequence_no DESC LIMIT 1`, productID).Scan(&unit)
	if err == nil {
		return unit
	}
	var q, v int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(quantity_total), 0), COALESCE(SUM(value_total), 0)
		   FROM valuation_averages WHERE product_id = ?`, productID).Scan(&q, &v); err == nil && q > 0 {
		return v / q
	}
	return 0
}

func (e *Engine) methodOf(ctx context.Context, tx *sql.Tx, productID string) (string, error) {
	return e.methods.CostMethodTx(ctx, tx, productID)
}

// StockValue ارزش فعلی موجودی کالا در همهٔ مکان‌ها را با احتساب ارزش موقتِ
// کسری‌های باز برمی‌گرداند (مجموع مکان‌محور = حساب کنترل ۱۳۰۱).
func (e *Engine) StockValue(ctx context.Context, productID string) (qty, value int64, err error) {
	method, err := e.methodOfDB(ctx, productID)
	if err != nil {
		return 0, 0, err
	}
	if method == MethodFIFO {
		err = e.db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(quantity_remaining), 0), COALESCE(SUM(remaining_value), 0)
			   FROM valuation_layers WHERE product_id = ?`, productID).Scan(&qty, &value)
	} else {
		err = e.db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(quantity_total), 0), COALESCE(SUM(value_total), 0)
			   FROM valuation_averages WHERE product_id = ?`, productID).Scan(&qty, &value)
		if err == sql.ErrNoRows {
			qty, value, err = 0, 0, nil
		}
	}
	if err != nil {
		return 0, 0, fmt.Errorf("cannot compute stock value: %w", err)
	}
	shortQty, provisionalValue, err := e.outstandingShortfall(ctx, productID)
	if err != nil {
		return 0, 0, err
	}
	if method == MethodFIFO {
		qty, err = money.AddInt64(qty, -shortQty)
		if err != nil {
			return 0, 0, err
		}
	}
	value, err = money.AddInt64(value, -provisionalValue)
	if err != nil {
		return 0, 0, err
	}
	return qty, value, nil
}

// LocationStockValue مقدار و ارزش موجودی یک مکان مشخص را برمی‌گرداند.
func (e *Engine) LocationStockValue(ctx context.Context, productID, locationID string) (qty, value int64, err error) {
	method, err := e.methodOfDB(ctx, productID)
	if err != nil {
		return 0, 0, err
	}
	if method == MethodFIFO {
		err = e.db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(quantity_remaining), 0), COALESCE(SUM(remaining_value), 0)
			   FROM valuation_layers WHERE product_id = ? AND stock_location_id = ?`,
			productID, locationID).Scan(&qty, &value)
	} else {
		err = e.db.QueryRowContext(ctx,
			`SELECT COALESCE(quantity_total, 0), COALESCE(value_total, 0)
			   FROM valuation_averages WHERE product_id = ? AND stock_location_id = ?`,
			productID, locationID).Scan(&qty, &value)
		if err == sql.ErrNoRows {
			qty, value, err = 0, 0, nil
		}
	}
	if err != nil {
		return 0, 0, fmt.Errorf("cannot compute location stock value: %w", err)
	}
	shortQty, provisionalValue, err := e.outstandingShortfallAt(ctx, productID, locationID)
	if err != nil {
		return 0, 0, err
	}
	if method == MethodFIFO {
		qty, err = money.AddInt64(qty, -shortQty)
		if err != nil {
			return 0, 0, err
		}
	}
	value, err = money.AddInt64(value, -provisionalValue)
	if err != nil {
		return 0, 0, err
	}
	return qty, value, nil
}

func (e *Engine) outstandingShortfall(ctx context.Context, productID string) (quantity, provisionalValue int64, err error) {
	err = e.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(shortfall_quantity - settled_quantity - returned_quantity), 0),
		       COALESCE(SUM(provisional_total
		           - COALESCE((
		               SELECT SUM(vs.provisional_total)
		                 FROM valuation_settlements vs
		                WHERE vs.shortfall_id = ns.id
		             ), 0)
		           - returned_quantity * COALESCE(provisional_unit_cost, 0)), 0)
		  FROM valuation_shortfalls ns
		 WHERE ns.product_id = ? AND ns.status IN ('pending', 'partial')`, productID).
		Scan(&quantity, &provisionalValue)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot compute outstanding shortfall valuation: %w", err)
	}
	return quantity, provisionalValue, nil
}

func (e *Engine) outstandingShortfallAt(ctx context.Context, productID, locationID string) (quantity, provisionalValue int64, err error) {
	err = e.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(shortfall_quantity - settled_quantity - returned_quantity), 0),
		       COALESCE(SUM(provisional_total
		           - COALESCE((
		               SELECT SUM(vs.provisional_total)
		                 FROM valuation_settlements vs
		                WHERE vs.shortfall_id = ns.id
		             ), 0)
		           - returned_quantity * COALESCE(provisional_unit_cost, 0)), 0)
		  FROM valuation_shortfalls ns
		 WHERE ns.product_id = ? AND ns.stock_location_id = ? AND ns.status IN ('pending', 'partial')`,
		productID, locationID).Scan(&quantity, &provisionalValue)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot compute location shortfall valuation: %w", err)
	}
	return quantity, provisionalValue, nil
}

func (e *Engine) methodOfDB(ctx context.Context, productID string) (string, error) {
	return e.methods.CostMethod(ctx, productID)
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
