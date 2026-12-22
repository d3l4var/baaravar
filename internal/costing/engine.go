// Package costing — موتور بهای تمام‌شده (میانگین موزون متحرک و FIFO)
//
// قواعد کلیدی (ACCOUNTING_RULES §8):
//   - مرجع اصلی میانگین موزون، «مقدار موجودی» و «ارزش موجودی» است؛ نرخ مشتق می‌شود.
//   - در FIFO، ارزش باقی‌مانده هر لایه پس از هر تخصیص ذخیره می‌شود.
//   - کسری موجودی با ارزش‌گذاری موقت ثبت می‌شود و با ورود بعدی تسویه می‌گردد.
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

// Result نتیجه محاسبه بهای تمام‌شده یک خروج
type Result struct {
	Amount            int64  // بهای تمام‌شده ثبت‌شده (شامل بخش موقت)
	Method            string // moving_average | fifo
	Provisional       bool   // آیا بخشی از بهای موقت است
	NeedsRevaluation  bool   // آیا پس از تسویه کسری نیاز به تعدیل دارد
	ProvisionalAmount int64  // مبلغ بخش موقت
	ShortfallID       string // شناسه کسری ثبت‌شده (در صورت وجود)
}

// Receipt ورود کالا (خرید یا اصلاح افزایشی)
type Receipt struct {
	EventID       string
	ProductID     string
	FinancialDate string
	Quantity      int64
	UnitCost      int64
	// TotalValue ارزش کل قلم (پس از تخفیف سطر). اگر صفر باشد از
	// Quantity × UnitCost محاسبه می‌شود. استفاده از ارزش کل، خطای گردکردن
	// بهای واحد را حذف می‌کند و مانده حساب موجودی را با ارزش انبار برابر نگه می‌دارد.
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

// RestoreRequest ورود کالای برگشتی با بهای بازیافتی
type RestoreRequest struct {
	EventID            string
	ProductID          string
	FinancialDate      string
	Quantity           int64
	Value              int64
	SourceDocumentID   string
	SourceDocumentType string
	// SaleItemID اختیاری؛ برای برگشت فروش، کسری‌های باز همان قلم فروش با
	// مقدار برگشتی رفع می‌شوند تا کسری فیزیکی دوباره با خرید Settlement نشود.
	SaleItemID string
}

// IssueRequest درخواست محاسبه بهای خروج کالا
type IssueRequest struct {
	EventID            string
	ProductID          string
	FinancialDate      string
	Quantity           int64
	SourceDocumentID   string
	SourceDocumentType string
	SaleItemID         string
}

// Engine موتور بهای تمام‌شده
type Engine struct {
	db *sql.DB
}

// New ایجاد موتور
func New(db *sql.DB) *Engine { return &Engine{db: db} }

// Receive ورود کالا را ثبت می‌کند: ابتدا کسری‌های معلق تسویه می‌شوند،
// سپس باقی مقدار به لایه/میانگین اضافه می‌گردد.
func (e *Engine) Receive(ctx context.Context, tx *sql.Tx, r Receipt) (Settlement, error) {
	if r.Quantity <= 0 {
		return Settlement{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مقدار ورود کالا باید مثبت باشد")
	}
	if r.UnitCost < 0 || r.TotalValue < 0 {
		return Settlement{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"بهای واحد و ارزش کل نمی‌توانند منفی باشند")
	}
	totalValue := r.TotalValue
	if totalValue == 0 {
		var err error
		totalValue, err = money.MulInt64(r.Quantity, r.UnitCost)
		if err != nil {
			return Settlement{}, fmt.Errorf("receipt total value overflow: %w", err)
		}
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
	if remaining < 0 {
		remaining = 0
	}
	if remainingValue < 0 {
		remainingValue = 0
	}

	switch method {
	case MethodMovingAverage:
		// مقدار کل ورود به موجودی اضافه می‌شود (کسری قبلی را پوشش می‌دهد)،
		// حتی اگر تمام رسید صرف تسویهٔ کسری شود و remaining صفر باشد؛ در غیر
		// این صورت quantity_total منفی باقی می‌ماند و با موجودی فیزیکی واگرا
		// می‌شود. ارزش فقط برای مقداری که در انبار می‌ماند افزایش می‌یابد؛
		// بهای بخش تسویه‌شده به تعدیل بهای فروش‌رفته رفته است.
		if err := e.addToMovingAverage(ctx, tx, r.ProductID, r.Quantity, remainingValue); err != nil {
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

// Issue بهای تمام‌شده خروج کالا را محاسبه و تخصیص‌ها را ثبت می‌کند.
func (e *Engine) Issue(ctx context.Context, tx *sql.Tx, req IssueRequest) (Result, error) {
	if req.Quantity <= 0 {
		return Result{}, domainerrors.New(domainerrors.CodeValidationFailed,
			"مقدار خروج کالا باید مثبت باشد")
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

// --- میانگین موزون متحرک ---

func (e *Engine) addToMovingAverage(ctx context.Context, tx *sql.Tx, productID string, qtyDelta, valueDelta int64) error {
	var q, v int64
	err := tx.QueryRowContext(ctx,
		`SELECT quantity_total, value_total FROM moving_average_values WHERE product_id = ?`,
		productID).Scan(&q, &v)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("cannot read moving average: %w", err)
	}
	q, err = money.AddInt64(q, qtyDelta)
	if err != nil {
		return fmt.Errorf("moving-average quantity overflow: %w", err)
	}
	v, err = money.AddInt64(v, valueDelta)
	if err != nil {
		return fmt.Errorf("moving-average value overflow: %w", err)
	}
	if q <= 0 {
		// با موجودی صفر یا منفی، ارزش موجودی صفر است؛ نگه‌داشتن ارزش مثبت
		// هم CHECK جدول را می‌شکند و هم ارزش انبار را با دفتر کل ناسازگار می‌کند.
		v = 0
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO moving_average_values (product_id, quantity_total, value_total, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(product_id) DO UPDATE SET
		   quantity_total = excluded.quantity_total,
		   value_total = excluded.value_total,
		   updated_at = excluded.updated_at`,
		productID, q, v, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("cannot upsert moving average: %w", err)
	}
	return nil
}

func (e *Engine) issueMovingAverage(ctx context.Context, tx *sql.Tx, req IssueRequest) (Result, error) {
	var q, v int64
	err := tx.QueryRowContext(ctx,
		`SELECT quantity_total, value_total FROM moving_average_values WHERE product_id = ?`,
		req.ProductID).Scan(&q, &v)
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

	// نرخ موقت باید از وضعیت «پیش از خروج» گرفته شود؛ پس از به‌روزرسانی،
	// موجودی منفی و ارزش صفر می‌شود و نرخ معتبر از دست می‌رود.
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

	newQtyValue, err := money.Money(q).Sub(money.Money(req.Quantity))
	if err != nil {
		return Result{}, fmt.Errorf("moving-average quantity underflow: %w", err)
	}
	newValue, err := money.Money(v).Sub(money.Money(cost))
	if err != nil {
		return Result{}, fmt.Errorf("moving-average value underflow: %w", err)
	}
	newQty := int64(newQtyValue)
	newVal := int64(newValue)
	if newQty < 0 {
		newVal = 0
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO moving_average_values (product_id, quantity_total, value_total, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(product_id) DO UPDATE SET
		   quantity_total = excluded.quantity_total,
		   value_total = excluded.value_total,
		   updated_at = excluded.updated_at`,
		req.ProductID, newQty, newVal, time.Now().UTC().UnixMilli(),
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
			return Result{}, fmt.Errorf("moving-average issue cost overflow: %w", err)
		}
		res.Provisional = true
		res.NeedsRevaluation = true
		res.ProvisionalAmount = prov.ProvisionalAmount
		res.ShortfallID = prov.ShortfallID
	}
	return res, nil
}

// --- FIFO ---

func (e *Engine) addLayer(ctx context.Context, tx *sql.Tx, r Receipt, qty, value int64) error {
	var seq int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sequence_no), 0) + 1 FROM cost_layers WHERE product_id = ?`,
		r.ProductID).Scan(&seq); err != nil {
		return fmt.Errorf("cannot compute layer sequence: %w", err)
	}
	unitCost := int64(0)
	if qty > 0 {
		unitCost = value / qty
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO cost_layers
		 (id, product_id, business_event_id, source_document_id, quantity_in, quantity_remaining,
		  unit_cost, total_cost, remaining_value, layer_date, sequence_no, is_active, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		ids.New("cl"), r.ProductID, r.EventID, r.SourceDocumentID, qty, qty,
		unitCost, value, value, r.FinancialDate, seq, time.Now().UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("cannot insert cost layer: %w", err)
	}
	return nil
}

func (e *Engine) issueFIFO(ctx context.Context, tx *sql.Tx, req IssueRequest) (Result, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, quantity_remaining, unit_cost, remaining_value FROM cost_layers
		  WHERE product_id = ? AND quantity_remaining > 0
		  ORDER BY layer_date, sequence_no`, req.ProductID)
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
		// تخصیص ارزش باید متناسب با ارزش باقی‌مانده لایه باشد؛ ضرب بهای واحد
		// گردشده در مقدار، در مصرف کامل لایه چند ریال باقی می‌گذاشت و ارزش
		// انبار را از دفتر کل جدا می‌کرد.
		allocCost := l.value
		if take < l.remaining {
			c, err := money.MulDiv(l.value, take, l.remaining)
			if err != nil {
				return Result{}, err
			}
			allocCost = c
		}
		// ابتدا تخصیص ثبت می‌شود (Trigger باقی‌مانده لایه را کنترل می‌کند)، سپس لایه کاهش می‌یابد.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cost_allocations
			 (id, cost_layer_id, business_event_id, source_document_id, source_document_type,
			  product_id, quantity_allocated, unit_cost, total_cost, allocation_date, is_provisional, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
			ids.New("ca"), l.id, req.EventID, req.SourceDocumentID, req.SourceDocumentType,
			req.ProductID, take, l.unitCost, allocCost, req.FinancialDate, time.Now().UTC().UnixMilli(),
		); err != nil {
			return Result{}, fmt.Errorf("cannot insert cost allocation: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE cost_layers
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
			return Result{}, fmt.Errorf("FIFO issue cost overflow: %w", err)
		}
		lastCost = l.unitCost
		need -= take
	}

	res := Result{Amount: cost}
	if need > 0 {
		if lastCost == 0 {
			lastCost = e.lastKnownUnitCost(ctx, tx, req.ProductID)
		}
		res.ShortfallID, res.ProvisionalAmount = "", 0
		prov, err := e.recordShortfallWithCost(ctx, tx, req, need, lastCost)
		if err != nil {
			return Result{}, err
		}
		res.Amount, err = money.AddInt64(res.Amount, prov.ProvisionalAmount)
		if err != nil {
			return Result{}, fmt.Errorf("FIFO issue cost overflow: %w", err)
		}
		res.Provisional = true
		res.NeedsRevaluation = true
		res.ProvisionalAmount = prov.ProvisionalAmount
		res.ShortfallID = prov.ShortfallID
	}
	return res, nil
}

// --- کسری موجودی ---

type shortfallResult struct {
	ShortfallID       string
	ProvisionalAmount int64
}

// recordShortfallWithCost کسری موجودی را با نرخ موقت ثبت می‌کند.
// اگر هیچ نرخ معتبری موجود نباشد، وضعیت pending و منبع none ثبت می‌شود
// و عدد صفر به‌عنوان بهای واقعی جا زده نمی‌شود (ACCOUNTING_RULES §7.3).
func (e *Engine) recordShortfallWithCost(ctx context.Context, tx *sql.Tx, req IssueRequest, short, unitCost int64) (shortfallResult, error) {
	source := "last_cost"
	if unitCost <= 0 {
		source = "none"
		unitCost = 0
	}
	total, err := money.MulInt64(short, unitCost)
	if err != nil {
		return shortfallResult{}, fmt.Errorf("provisional shortfall value overflow: %w", err)
	}
	id := ids.New("shf")
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO negative_stock_shortfalls
		 (id, product_id, business_event_id, sale_item_id, shortfall_quantity,
		  provisional_unit_cost, provisional_total, provisional_source, settled_quantity, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 'pending', ?)`,
		id, req.ProductID, req.EventID, nullString(req.SaleItemID), short,
		unitCost, total, source, time.Now().UTC().UnixMilli(),
	); err != nil {
		return shortfallResult{}, fmt.Errorf("cannot insert shortfall: %w", err)
	}
	if unitCost == 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO pending_valuations
			 (id, product_id, shortfall_id, source_document_id, source_document_type, quantity,
			  resolved_quantity, status, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, 0, 'pending', ?)`,
			ids.New("pv"), req.ProductID, id, req.SourceDocumentID, req.SourceDocumentType,
			short, time.Now().UTC().UnixMilli(),
		); err != nil {
			return shortfallResult{}, fmt.Errorf("cannot insert pending valuation: %w", err)
		}
	}
	return shortfallResult{ShortfallID: id, ProvisionalAmount: total}, nil
}

// settleShortfalls کسری‌های معلق را با ورود جدید تسویه می‌کند.
func (e *Engine) settleShortfalls(ctx context.Context, tx *sql.Tx, r Receipt, totalValue int64) (Settlement, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, shortfall_quantity, settled_quantity, COALESCE(returned_quantity, 0),
		        COALESCE(provisional_unit_cost, 0)
		   FROM negative_stock_shortfalls
		  WHERE product_id = ? AND status IN ('pending', 'partial')
		  ORDER BY created_at, id`, r.ProductID)
	if err != nil {
		return Settlement{}, fmt.Errorf("cannot read shortfalls: %w", err)
	}
	type sh struct {
		id       string
		qty      int64
		settled  int64
		returned int64
		provUnit int64
	}
	var list []sh
	for rows.Next() {
		var s sh
		if err := rows.Scan(&s.id, &s.qty, &s.settled, &s.returned, &s.provUnit); err != nil {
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

	var out Settlement
	left := r.Quantity
	now := time.Now().UTC().UnixMilli()
	// تخصیص تجمعی: سهم هر کسری از تفاضل سهم تجمعی فعلی و سهم تخصیص‌یافتهٔ قبلی
	// به دست می‌آید؛ بنابراین باقی‌ماندهٔ تقسیم صحیح بین کسری‌ها گم نمی‌شود و
	// مجموع تخصیص‌ها با مصرف کامل رسید دقیقاً برابر totalValue است.
	var allocatedCum, consumedQty int64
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
		newConsumed, err := money.AddInt64(consumedQty, take)
		if err != nil {
			return Settlement{}, fmt.Errorf("settlement quantity overflow: %w", err)
		}
		shareCum, err := money.MulDiv(totalValue, newConsumed, r.Quantity)
		if err != nil {
			return Settlement{}, err
		}
		actualTotal, err := money.AddInt64(shareCum, -allocatedCum)
		if err != nil {
			return Settlement{}, fmt.Errorf("settlement value overflow: %w", err)
		}
		consumedQty = newConsumed
		allocatedCum = shareCum

		provisionalPortion, err := money.MulInt64(take, s.provUnit)
		if err != nil {
			return Settlement{}, fmt.Errorf("provisional settlement value overflow: %w", err)
		}
		adjustmentValue, err := money.Money(actualTotal).Sub(money.Money(provisionalPortion))
		if err != nil {
			return Settlement{}, fmt.Errorf("shortfall adjustment overflow: %w", err)
		}
		adjustment := int64(adjustmentValue)

		newSettled, err := money.AddInt64(s.settled, take)
		if err != nil {
			return Settlement{}, fmt.Errorf("shortfall settled quantity overflow: %w", err)
		}
		resolvedQty, err := money.AddInt64(newSettled, s.returned)
		if err != nil {
			return Settlement{}, fmt.Errorf("shortfall resolved quantity overflow: %w", err)
		}
		status := "partial"
		if resolvedQty >= s.qty {
			status = "settled"
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE negative_stock_shortfalls
			    SET settled_quantity = ?, status = ?, settled_at = ?
			  WHERE id = ?`, newSettled, status, now, s.id); err != nil {
			return Settlement{}, fmt.Errorf("cannot update shortfall: %w", err)
		}

		purchaseItem := r.PurchaseItemID
		if purchaseItem == "" {
			purchaseItem = r.SourceDocumentID
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO shortfall_settlements
			 (id, shortfall_id, purchase_item_id, settled_quantity, actual_unit_cost,
			  actual_total, provisional_total, adjustment_amount, settled_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ids.New("shs"), s.id, purchaseItem, take, r.UnitCost,
			actualTotal, provisionalPortion, adjustment, now,
		); err != nil {
			return Settlement{}, fmt.Errorf("cannot insert shortfall settlement: %w", err)
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cost_revaluations
			 (id, product_id, business_event_id, revaluation_type, adjustment_amount, reason, created_at)
			 VALUES (?, ?, ?, 'shortfall_settlement', ?, ?, ?)`,
			ids.New("crv"), r.ProductID, r.EventID, adjustment,
			"تسویه کسری موجودی با ورود خرید", now,
		); err != nil {
			return Settlement{}, fmt.Errorf("cannot insert cost revaluation: %w", err)
		}

		// چرخهٔ عمر ارزش‌گذاری معلق: مقدار حل‌شده ثبت و در تسویهٔ کامل وضعیت
		// به valued تغییر می‌کند.
		if err := e.updatePendingValuationOnResolution(ctx, tx, s.id, take, "valued", now); err != nil {
			return Settlement{}, err
		}

		out.SettledQuantity, err = money.AddInt64(out.SettledQuantity, take)
		if err != nil {
			return Settlement{}, fmt.Errorf("settled quantity total overflow: %w", err)
		}
		out.SettledValue, err = money.AddInt64(out.SettledValue, actualTotal)
		if err != nil {
			return Settlement{}, fmt.Errorf("settled value total overflow: %w", err)
		}
		out.Adjustment, err = money.AddInt64(out.Adjustment, adjustment)
		if err != nil {
			return Settlement{}, fmt.Errorf("settlement adjustment total overflow: %w", err)
		}
		left -= take
	}
	return out, nil
}

// updatePendingValuationOnResolution رکورد ارزش‌گذاری معلق متصل به یک کسری را
// به‌روزرسانی می‌کند؛ در تکمیل، وضعیت نهایی (valued یا cancelled) و resolved_at
// ثبت می‌شوند.
func (e *Engine) updatePendingValuationOnResolution(ctx context.Context, tx *sql.Tx, shortfallID string, qty int64, finalStatus string, now int64) error {
	if shortfallID == "" || qty <= 0 {
		return nil
	}
	var total, resolved int64
	err := tx.QueryRowContext(ctx,
		`SELECT quantity, resolved_quantity FROM pending_valuations
		  WHERE shortfall_id = ? AND status = 'pending'
		  ORDER BY created_at LIMIT 1`, shortfallID).Scan(&total, &resolved)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot read pending valuation: %w", err)
	}
	newResolved, err := money.AddInt64(resolved, qty)
	if err != nil {
		return fmt.Errorf("pending valuation quantity overflow: %w", err)
	}
	if newResolved > total {
		newResolved = total
	}
	status := "pending"
	var resolvedAt any
	if newResolved >= total {
		status = finalStatus
		resolvedAt = now
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE pending_valuations
		    SET resolved_quantity = ?, status = ?, resolved_at = COALESCE(?, resolved_at)
		  WHERE shortfall_id = ? AND status = 'pending'`,
		newResolved, status, resolvedAt, shortfallID); err != nil {
		return fmt.Errorf("cannot update pending valuation: %w", err)
	}
	return nil
}

// resolveShortfallsByReturn کسری‌های باز همان قلم فروش را به اندازهٔ مقدار
// برگشتی رفع می‌کند و مقدار و ارزشی را که صرف رفع کسری شده برمی‌گرداند.
// کالای برگشتی در وهلهٔ اول بدهی کسری منفی را تسویه می‌کند؛ فقط مقدار مازاد
// وارد موجودی با ارزش می‌شود.
func (e *Engine) resolveShortfallsByReturn(ctx context.Context, tx *sql.Tx, r RestoreRequest) (int64, int64, error) {
	if r.SaleItemID == "" {
		return 0, 0, nil
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, shortfall_quantity, settled_quantity, COALESCE(returned_quantity, 0),
		        COALESCE(provisional_unit_cost, 0)
		   FROM negative_stock_shortfalls
		  WHERE product_id = ? AND sale_item_id = ? AND status IN ('pending', 'partial')
		  ORDER BY created_at, id`, r.ProductID, r.SaleItemID)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot read return shortfalls: %w", err)
	}
	type sh struct {
		id       string
		qty      int64
		settled  int64
		returned int64
		provUnit int64
	}
	var list []sh
	for rows.Next() {
		var s sh
		if err := rows.Scan(&s.id, &s.qty, &s.settled, &s.returned, &s.provUnit); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("cannot scan return shortfall: %w", err)
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, err
	}
	rows.Close()

	var resolvedQty, resolvedValue int64
	left := r.Quantity
	now := time.Now().UTC().UnixMilli()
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
		newReturned, err := money.AddInt64(s.returned, take)
		if err != nil {
			return 0, 0, fmt.Errorf("shortfall returned quantity overflow: %w", err)
		}
		resolvedTotal, err := money.AddInt64(s.settled, newReturned)
		if err != nil {
			return 0, 0, fmt.Errorf("shortfall resolved quantity overflow: %w", err)
		}
		status := "partial"
		var settledAt any
		if resolvedTotal >= s.qty {
			status = "settled"
			settledAt = now
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE negative_stock_shortfalls
			    SET returned_quantity = ?, status = ?,
			        settled_at = COALESCE(?, settled_at)
			  WHERE id = ?`, newReturned, status, settledAt, s.id); err != nil {
			return 0, 0, fmt.Errorf("cannot update shortfall for return: %w", err)
		}
		value, err := money.MulInt64(take, s.provUnit)
		if err != nil {
			return 0, 0, fmt.Errorf("return shortfall value overflow: %w", err)
		}
		resolvedValue, err = money.AddInt64(resolvedValue, value)
		if err != nil {
			return 0, 0, fmt.Errorf("return shortfall value total overflow: %w", err)
		}
		resolvedQty, err = money.AddInt64(resolvedQty, take)
		if err != nil {
			return 0, 0, fmt.Errorf("return shortfall quantity total overflow: %w", err)
		}
		finalStatus := "cancelled"
		if s.settled > 0 {
			finalStatus = "valued"
		}
		if err := e.updatePendingValuationOnResolution(ctx, tx, s.id, take, finalStatus, now); err != nil {
			return 0, 0, err
		}
		left -= take
	}
	return resolvedQty, resolvedValue, nil
}

// Restore ورود کالای برگشتی را ثبت می‌کند.
// اگر برگشت مربوط به قلم یک فروش باشد، ابتدا کسری‌های باز همان قلم رفع
// می‌شوند؛ بهای بازیافتی از فروش اصلی می‌آید و نباید با نرخ خرید جدید جایگزین شود.
func (e *Engine) Restore(ctx context.Context, tx *sql.Tx, r RestoreRequest) error {
	if r.Quantity <= 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "مقدار کالای برگشتی باید مثبت باشد")
	}
	if r.Value < 0 {
		return domainerrors.New(domainerrors.CodeValidationFailed, "بهای بازیافتی نمی‌تواند منفی باشد")
	}
	method, err := e.methodOf(ctx, tx, r.ProductID)
	if err != nil {
		return err
	}
	resolvedQty, resolvedValue, err := e.resolveShortfallsByReturn(ctx, tx, r)
	if err != nil {
		return err
	}
	stockQty := r.Quantity - resolvedQty
	if stockQty < 0 {
		stockQty = 0
	}
	stockValue := r.Value - resolvedValue
	if stockValue < 0 {
		stockValue = 0
	}
	switch method {
	case MethodMovingAverage:
		// مقدار کل برگشتی به موجودی اضافه می‌شود (بخشی که کسری منفی را صفر
		// می‌کند نیز quantity_total را بالا می‌برد)؛ ارزش فقط برای مقدار
		// باقی‌مانده وارد ارزش موجودی می‌شود.
		return e.addToMovingAverage(ctx, tx, r.ProductID, r.Quantity, stockValue)
	case MethodFIFO:
		if stockQty == 0 {
			return nil
		}
		var seq int64
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(sequence_no), 0) + 1 FROM cost_layers WHERE product_id = ?`,
			r.ProductID).Scan(&seq); err != nil {
			return fmt.Errorf("cannot compute layer sequence: %w", err)
		}
		unitCost := stockValue / stockQty
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO cost_layers
			 (id, product_id, business_event_id, source_document_id, quantity_in, quantity_remaining,
			  unit_cost, total_cost, remaining_value, layer_date, sequence_no, is_active, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
			ids.New("cl"), r.ProductID, r.EventID, r.SourceDocumentID, stockQty, stockQty,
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

func (e *Engine) lastKnownUnitCost(ctx context.Context, tx *sql.Tx, productID string) int64 {
	var unit int64
	err := tx.QueryRowContext(ctx,
		`SELECT unit_cost FROM cost_layers WHERE product_id = ?
		  ORDER BY layer_date DESC, sequence_no DESC LIMIT 1`, productID).Scan(&unit)
	if err == nil {
		return unit
	}
	var q, v int64
	if err := tx.QueryRowContext(ctx,
		`SELECT quantity_total, value_total FROM moving_average_values WHERE product_id = ?`,
		productID).Scan(&q, &v); err == nil && q > 0 {
		return v / q
	}
	return 0
}

func (e *Engine) methodOf(ctx context.Context, tx *sql.Tx, productID string) (string, error) {
	var method string
	err := tx.QueryRowContext(ctx, `SELECT cost_method FROM products WHERE id = ?`, productID).Scan(&method)
	if err == sql.ErrNoRows {
		return "", domainerrors.NewWithDetail(domainerrors.CodeProductNotFound,
			"کالا یافت نشد", productID)
	}
	if err != nil {
		return "", fmt.Errorf("cannot read product cost method: %w", err)
	}
	return method, nil
}

// StockValue ارزش فعلی موجودی یک کالا را بر اساس روش آن برمی‌گرداند.
func (e *Engine) StockValue(ctx context.Context, productID string) (qty, value int64, err error) {
	method, err := e.methodOfDB(ctx, productID)
	if err != nil {
		return 0, 0, err
	}
	if method == MethodFIFO {
		err = e.db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(quantity_remaining), 0), COALESCE(SUM(remaining_value), 0)
			   FROM cost_layers WHERE product_id = ?`, productID).Scan(&qty, &value)
	} else {
		err = e.db.QueryRowContext(ctx,
			`SELECT quantity_total, value_total FROM moving_average_values WHERE product_id = ?`,
			productID).Scan(&qty, &value)
		if err == sql.ErrNoRows {
			return 0, 0, nil
		}
	}
	if err != nil {
		return 0, 0, fmt.Errorf("cannot compute stock value: %w", err)
	}
	return qty, value, nil
}

func (e *Engine) methodOfDB(ctx context.Context, productID string) (string, error) {
	var method string
	err := e.db.QueryRowContext(ctx, `SELECT cost_method FROM products WHERE id = ?`, productID).Scan(&method)
	if err != nil {
		return "", fmt.Errorf("cannot read product cost method: %w", err)
	}
	return method, nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
