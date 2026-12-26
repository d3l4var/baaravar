package costing

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// LocationBackfillReport خلاصهٔ اجرای backfill ارزش‌گذاری مکان‌محور (فاز ۱ ADR-005).
type LocationBackfillReport struct {
	LayersMapped       int
	AllocationsMapped  int
	AveragesMapped     int
	ShortfallsMapped   int
	SettlementsMapped  int
	PendingMapped      int
	RevaluationsMapped int
	LegacyValueTotal   int64
	MappedValueTotal   int64
	PerLocationValue   map[string]int64
}

// BackfillLocationValuation جدول‌های مکان‌محور (valuation_*) را از روی دادهٔ
// تاریخی و فقط با نگاشت قطعی پر می‌کند: هر لایه به مکان حرکت ورودی همان رویداد
// نسبت داده می‌شود، تخصیص‌ها مکان لایه را به ارث می‌برند و میانگین موزون فقط وقتی
// پذیرفته می‌شود که موجودی فیزیکی محصول در یک مکان باشد. هر ابهام یا مغایرت با
// جدول‌های قدیمی، کل تراکنش را برمی‌گرداند (بدون تغییر داده).
func BackfillLocationValuation(ctx context.Context, db *sql.DB) (LocationBackfillReport, error) {
	var report LocationBackfillReport
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return report, fmt.Errorf("cannot begin backfill transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM valuation_layers`).Scan(&existing); err != nil {
		return report, fmt.Errorf("cannot inspect valuation_layers: %w", err)
	}
	if existing > 0 {
		return report, fmt.Errorf("ارزش‌گذاری مکان‌محور قبلاً پر شده است (valuation_layers دارای %d ردیف است)", existing)
	}

	now := time.Now().UTC().UnixMilli()
	layerLocation := map[string]string{}

	// ۱) لایه‌ها: مکان از حرکت‌های ورودی همان رویداد کسب‌وکار.
	rows, err := tx.QueryContext(ctx,
		`SELECT id, product_id, business_event_id, source_document_id, quantity_in, quantity_remaining,
		        unit_cost, total_cost, remaining_value, layer_date, sequence_no, is_active, created_at
		   FROM cost_layers
		  ORDER BY product_id, sequence_no, created_at, id`)
	if err != nil {
		return report, fmt.Errorf("cannot read cost_layers: %w", err)
	}
	type legacyLayer struct {
		id, productID, eventID, sourceDocID, layerDate           string
		qtyIn, qtyRemaining, unitCost, totalCost, remainingValue int64
		sequenceNo, isActive, createdAt                          int64
	}
	var layers []legacyLayer
	for rows.Next() {
		var l legacyLayer
		if err := rows.Scan(&l.id, &l.productID, &l.eventID, &l.sourceDocID, &l.qtyIn, &l.qtyRemaining,
			&l.unitCost, &l.totalCost, &l.remainingValue, &l.layerDate, &l.sequenceNo, &l.isActive, &l.createdAt); err != nil {
			rows.Close()
			return report, fmt.Errorf("cannot scan cost layer: %w", err)
		}
		layers = append(layers, l)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return report, fmt.Errorf("cannot iterate cost_layers: %w", err)
	}
	rows.Close()

	for _, l := range layers {
		location, err := inboundLocation(ctx, tx, l.eventID, l.productID, l.qtyIn)
		if err != nil {
			return report, fmt.Errorf("لایهٔ %s (کالا %s، رویداد %s): %w", l.id, l.productID, l.eventID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_layers
			 (id, product_id, stock_location_id, business_event_id, source_document_id, legacy_layer_id,
			  quantity_in, quantity_remaining, unit_cost, total_cost, remaining_value, layer_date,
			  sequence_no, is_active, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"vly-"+l.id, l.productID, location, l.eventID, l.sourceDocID, l.id,
			l.qtyIn, l.qtyRemaining, l.unitCost, l.totalCost, l.remainingValue, l.layerDate,
			l.sequenceNo, l.isActive, l.createdAt); err != nil {
			return report, fmt.Errorf("cannot insert valuation layer %s: %w", l.id, err)
		}
		layerLocation[l.id] = location
	}
	report.LayersMapped = len(layers)

	// ۲) تخصیص‌ها: مکان لایه را به ارث می‌برند.
	allocRows, err := tx.QueryContext(ctx,
		`SELECT id, cost_layer_id, business_event_id, source_document_id, source_document_type, product_id,
		        quantity_allocated, unit_cost, total_cost, allocation_date, is_provisional, created_at
		   FROM cost_allocations ORDER BY created_at, id`)
	if err != nil {
		return report, fmt.Errorf("cannot read cost_allocations: %w", err)
	}
	type legacyAlloc struct {
		id, layerID, eventID, sourceDocID, sourceDocType, productID, allocDate string
		qty, unitCost, totalCost                                               int64
		isProvisional, createdAt                                               int64
	}
	var allocs []legacyAlloc
	for allocRows.Next() {
		var a legacyAlloc
		if err := allocRows.Scan(&a.id, &a.layerID, &a.eventID, &a.sourceDocID, &a.sourceDocType, &a.productID,
			&a.qty, &a.unitCost, &a.totalCost, &a.allocDate, &a.isProvisional, &a.createdAt); err != nil {
			allocRows.Close()
			return report, fmt.Errorf("cannot scan cost allocation: %w", err)
		}
		allocs = append(allocs, a)
	}
	if err := allocRows.Err(); err != nil {
		allocRows.Close()
		return report, fmt.Errorf("cannot iterate cost_allocations: %w", err)
	}
	allocRows.Close()
	for _, a := range allocs {
		location, ok := layerLocation[a.layerID]
		if !ok {
			return report, fmt.Errorf("تخصیص %s به لایهٔ ناشناخته %s اشاره دارد", a.id, a.layerID)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_allocations
			 (id, layer_id, stock_location_id, business_event_id, source_document_id, source_document_type,
			  product_id, quantity_allocated, unit_cost, total_cost, allocation_date, is_provisional,
			  legacy_allocation_id, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"vla-"+a.id, "vly-"+a.layerID, location, a.eventID, a.sourceDocID, a.sourceDocType,
			a.productID, a.qty, a.unitCost, a.totalCost, a.allocDate, a.isProvisional, a.id, a.createdAt); err != nil {
			return report, fmt.Errorf("cannot insert valuation allocation %s: %w", a.id, err)
		}
	}
	report.AllocationsMapped = len(allocs)

	// ۳) میانگین موزون: فقط تک‌مکانی و با تطبیق مقدار.
	avgRows, err := tx.QueryContext(ctx,
		`SELECT product_id, quantity_total, value_total, updated_at FROM moving_average_values ORDER BY product_id`)
	if err != nil {
		return report, fmt.Errorf("cannot read moving_average_values: %w", err)
	}
	type avgRow struct {
		productID  string
		qty, value int64
		updatedAt  int64
	}
	var avgRowsList []avgRow
	for avgRows.Next() {
		var a avgRow
		if err := avgRows.Scan(&a.productID, &a.qty, &a.value, &a.updatedAt); err != nil {
			avgRows.Close()
			return report, fmt.Errorf("cannot scan moving average: %w", err)
		}
		avgRowsList = append(avgRowsList, a)
	}
	if err := avgRows.Err(); err != nil {
		avgRows.Close()
		return report, fmt.Errorf("cannot iterate moving_average_values: %w", err)
	}
	avgRows.Close()
	for _, a := range avgRowsList {
		locs, err := stockLocations(ctx, tx, a.productID)
		if err != nil {
			return report, err
		}
		if a.qty == 0 && a.value == 0 {
			if len(locs) > 0 {
				return report, fmt.Errorf("کالای %s مقدار میانگین موزون صفر دارد اما در %d مکان موجودی فیزیکی دارد", a.productID, len(locs))
			}
			continue
		}
		if len(locs) == 0 {
			return report, fmt.Errorf("کالای %s مقدار میانگین موزون %d/%d دارد اما موجودی فیزیکی ندارد", a.productID, a.qty, a.value)
		}
		if len(locs) > 1 {
			return report, fmt.Errorf("کالای %s میانگین موزون مکان‌محور ندارد و موجودی فیزیکی آن در %d مکان است (%v)؛ بازکردن دستی ارزش به تفکیک مکان لازم است", a.productID, len(locs), locs)
		}
		loc := locs[0].locationID
		if locs[0].quantity != a.qty {
			return report, fmt.Errorf("کالای %s مقدار فیزیکی مکان %s (%d) با مقدار میانگین موزون (%d) برابر نیست", a.productID, loc, locs[0].quantity, a.qty)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_averages (product_id, stock_location_id, quantity_total, value_total, updated_at)
			 VALUES (?, ?, ?, ?, ?)`, a.productID, loc, a.qty, a.value, a.updatedAt); err != nil {
			return report, fmt.Errorf("cannot insert valuation average for %s: %w", a.productID, err)
		}
		report.AveragesMapped++
	}

	// ۴) کسری‌های موجودی منفی: مکان از حرکت‌های خروجی همان رویداد.
	shortfallRows, err := tx.QueryContext(ctx,
		`SELECT id, product_id, business_event_id, COALESCE(sale_item_id,''), shortfall_quantity,
		        provisional_unit_cost, provisional_total, COALESCE(provisional_source,'none'),
		        settled_quantity, status, created_at, settled_at
		   FROM negative_stock_shortfalls ORDER BY created_at, id`)
	if err != nil {
		return report, fmt.Errorf("cannot read negative_stock_shortfalls: %w", err)
	}
	type legacyShortfall struct {
		id, productID, eventID, saleItemID, provisionalSource, status string
		shortfallQty, settledQty                                      int64
		provisionalUnitCost, provisionalTotal                         sql.NullInt64
		createdAt                                                     int64
		settledAt                                                     sql.NullInt64
	}
	var shortfalls []legacyShortfall
	for shortfallRows.Next() {
		var s legacyShortfall
		if err := shortfallRows.Scan(&s.id, &s.productID, &s.eventID, &s.saleItemID, &s.shortfallQty,
			&s.provisionalUnitCost, &s.provisionalTotal, &s.provisionalSource,
			&s.settledQty, &s.status, &s.createdAt, &s.settledAt); err != nil {
			shortfallRows.Close()
			return report, fmt.Errorf("cannot scan shortfall: %w", err)
		}
		shortfalls = append(shortfalls, s)
	}
	if err := shortfallRows.Err(); err != nil {
		shortfallRows.Close()
		return report, fmt.Errorf("cannot iterate shortfalls: %w", err)
	}
	shortfallRows.Close()
	shortfallLocation := map[string]string{}
	for _, s := range shortfalls {
		locs, err := movementLocations(ctx, tx, s.eventID, s.productID, -1)
		if err != nil {
			return report, fmt.Errorf("کسری %s: %w", s.id, err)
		}
		if len(locs) != 1 {
			return report, fmt.Errorf("کسری %s (کالا %s، رویداد %s) به‌طور قطعی به یک مکان قابل انتساب نیست (%d مکان)", s.id, s.productID, s.eventID, len(locs))
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_shortfalls
			 (id, legacy_shortfall_id, product_id, stock_location_id, business_event_id, sale_item_id,
			  shortfall_quantity, provisional_unit_cost, provisional_total, provisional_source,
			  settled_quantity, status, created_at, settled_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"vsf-"+s.id, s.id, s.productID, locs[0], s.eventID, s.saleItemID,
			s.shortfallQty, s.provisionalUnitCost, s.provisionalTotal, s.provisionalSource,
			s.settledQty, s.status, s.createdAt, s.settledAt); err != nil {
			return report, fmt.Errorf("cannot insert valuation shortfall %s: %w", s.id, err)
		}
		shortfallLocation[s.id] = locs[0]
	}
	report.ShortfallsMapped = len(shortfalls)

	// ۵) تسویه‌های کسری: مکان کسری.
	settleRows, err := tx.QueryContext(ctx,
		`SELECT id, shortfall_id, purchase_item_id, settled_quantity, actual_unit_cost, actual_total,
		        provisional_total, adjustment_amount, settled_at FROM shortfall_settlements ORDER BY settled_at, id`)
	if err != nil {
		return report, fmt.Errorf("cannot read shortfall_settlements: %w", err)
	}
	type legacySettlement struct {
		id, shortfallID                                                                  string
		purchaseItemID                                                                   string
		settledQty, actualUnitCost, actualTotal, provisionalTotal, adjustment, settledAt int64
	}
	var settlements []legacySettlement
	for settleRows.Next() {
		var s legacySettlement
		if err := settleRows.Scan(&s.id, &s.shortfallID, &s.purchaseItemID, &s.settledQty, &s.actualUnitCost,
			&s.actualTotal, &s.provisionalTotal, &s.adjustment, &s.settledAt); err != nil {
			settleRows.Close()
			return report, fmt.Errorf("cannot scan settlement: %w", err)
		}
		settlements = append(settlements, s)
	}
	if err := settleRows.Err(); err != nil {
		settleRows.Close()
		return report, fmt.Errorf("cannot iterate settlements: %w", err)
	}
	settleRows.Close()
	for _, s := range settlements {
		loc, ok := shortfallLocation[s.shortfallID]
		if !ok {
			return report, fmt.Errorf("تسویه %s به کسری ناشناخته %s اشاره دارد", s.id, s.shortfallID)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_settlements
			 (id, legacy_settlement_id, shortfall_id, stock_location_id, purchase_item_id, settled_quantity,
			  actual_unit_cost, actual_total, provisional_total, adjustment_amount, settled_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"vst-"+s.id, s.id, "vsf-"+s.shortfallID, loc, s.purchaseItemID, s.settledQty,
			s.actualUnitCost, s.actualTotal, s.provisionalTotal, s.adjustment, s.settledAt); err != nil {
			return report, fmt.Errorf("cannot insert valuation settlement %s: %w", s.id, err)
		}
	}
	report.SettlementsMapped = len(settlements)

	// ۶) ارزش‌گذاری‌های معلق: باید به کسری با مکان روشن متصل باشند.
	pendingRows, err := tx.QueryContext(ctx,
		`SELECT id, product_id, shortfall_id, source_document_id, source_document_type, quantity,
		        resolved_quantity, status, created_at, resolved_at FROM pending_valuations ORDER BY created_at, id`)
	if err != nil {
		return report, fmt.Errorf("cannot read pending_valuations: %w", err)
	}
	type legacyPending struct {
		id, productID, sourceDocID, sourceDocType, status, createdAt string
		shortfallID                                                  sql.NullString
		quantity, resolvedQty                                        int64
		resolvedAt                                                   sql.NullString
	}
	var pendings []legacyPending
	for pendingRows.Next() {
		var p legacyPending
		if err := pendingRows.Scan(&p.id, &p.productID, &p.shortfallID, &p.sourceDocID, &p.sourceDocType,
			&p.quantity, &p.resolvedQty, &p.status, &p.createdAt, &p.resolvedAt); err != nil {
			pendingRows.Close()
			return report, fmt.Errorf("cannot scan pending valuation: %w", err)
		}
		pendings = append(pendings, p)
	}
	if err := pendingRows.Err(); err != nil {
		pendingRows.Close()
		return report, fmt.Errorf("cannot iterate pending_valuations: %w", err)
	}
	pendingRows.Close()
	for _, p := range pendings {
		if !p.shortfallID.Valid || p.shortfallID.String == "" {
			return report, fmt.Errorf("ارزش‌گذاری معلق %s (کالا %s) به کسری متصل نیست و مکان آن قطعی نیست", p.id, p.productID)
		}
		loc, ok := shortfallLocation[p.shortfallID.String]
		if !ok {
			return report, fmt.Errorf("ارزش‌گذاری معلق %s به کسری ناشناخته %s اشاره دارد", p.id, p.shortfallID.String)
		}
		var resolvedValue any
		if p.resolvedAt.Valid {
			resolvedValue = p.resolvedAt.String
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_pending
			 (id, legacy_pending_id, product_id, stock_location_id, shortfall_id, source_document_id,
			  source_document_type, quantity, resolved_quantity, status, created_at, resolved_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"vpd-"+p.id, p.id, p.productID, loc, "vsf-"+p.shortfallID.String, p.sourceDocID,
			p.sourceDocType, p.quantity, p.resolvedQty, p.status, p.createdAt, resolvedValue); err != nil {
			return report, fmt.Errorf("cannot insert valuation pending %s: %w", p.id, err)
		}
	}
	report.PendingMapped = len(pendings)

	// ۷) باز ارزش‌یابی‌ها: مکان از حرکت‌های همان رویداد.
	revalRows, err := tx.QueryContext(ctx,
		`SELECT id, product_id, business_event_id, revaluation_type, adjustment_amount, reason, created_at
		   FROM cost_revaluations ORDER BY created_at, id`)
	if err != nil {
		return report, fmt.Errorf("cannot read cost_revaluations: %w", err)
	}
	type legacyReval struct {
		id, productID, eventID, revalType string
		adjustment                        int64
		reason                            sql.NullString
		createdAt                         int64
	}
	var revals []legacyReval
	for revalRows.Next() {
		var r legacyReval
		if err := revalRows.Scan(&r.id, &r.productID, &r.eventID, &r.revalType, &r.adjustment, &r.reason, &r.createdAt); err != nil {
			revalRows.Close()
			return report, fmt.Errorf("cannot scan revaluation: %w", err)
		}
		revals = append(revals, r)
	}
	if err := revalRows.Err(); err != nil {
		revalRows.Close()
		return report, fmt.Errorf("cannot iterate cost_revaluations: %w", err)
	}
	revalRows.Close()
	for _, r := range revals {
		locs, err := movementLocations(ctx, tx, r.eventID, r.productID, 0)
		if err != nil {
			return report, fmt.Errorf("باز ارزش‌یابی %s: %w", r.id, err)
		}
		if len(locs) != 1 {
			return report, fmt.Errorf("باز ارزش‌یابی %s (کالا %s، رویداد %s) به‌طور قطعی به یک مکان قابل انتساب نیست (%d مکان)", r.id, r.productID, r.eventID, len(locs))
		}
		var reason any
		if r.reason.Valid {
			reason = r.reason.String
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO valuation_revaluations
			 (id, legacy_revaluation_id, product_id, stock_location_id, business_event_id, revaluation_type,
			  adjustment_amount, reason, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"vrv-"+r.id, r.id, r.productID, locs[0], r.eventID, r.revalType, r.adjustment, reason, r.createdAt); err != nil {
			return report, fmt.Errorf("cannot insert valuation revaluation %s: %w", r.id, err)
		}
	}
	report.RevaluationsMapped = len(revals)

	// ۸) تطبیق مجموع‌ها با جدول‌های قدیمی: مقدار و مقدار باقی‌ماندهٔ لایه‌ها +
	// مقدار میانگین موزون باید عیناً برابر باشند.
	var legacyLayerValue, legacyAvgValue, legacyLayerQty, legacyAvgQty int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(remaining_value),0), COALESCE(SUM(quantity_remaining),0) FROM cost_layers`).Scan(&legacyLayerValue, &legacyLayerQty); err != nil {
		return report, fmt.Errorf("cannot total legacy layers: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(value_total),0), COALESCE(SUM(quantity_total),0) FROM moving_average_values`).Scan(&legacyAvgValue, &legacyAvgQty); err != nil {
		return report, fmt.Errorf("cannot total legacy averages: %w", err)
	}
	var mappedLayerValue, mappedAvgValue, mappedLayerQty, mappedAvgQty int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(remaining_value),0), COALESCE(SUM(quantity_remaining),0) FROM valuation_layers`).Scan(&mappedLayerValue, &mappedLayerQty); err != nil {
		return report, fmt.Errorf("cannot total mapped layers: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(value_total),0), COALESCE(SUM(quantity_total),0) FROM valuation_averages`).Scan(&mappedAvgValue, &mappedAvgQty); err != nil {
		return report, fmt.Errorf("cannot total mapped averages: %w", err)
	}
	legacyTotal := legacyLayerValue + legacyAvgValue
	mappedTotal := mappedLayerValue + mappedAvgValue
	if legacyTotal != mappedTotal || legacyLayerQty+legacyAvgQty != mappedLayerQty+mappedAvgQty {
		return report, fmt.Errorf("مغایرت بازسازی: قدیم مقدار %d/تعداد %d در برابر مکان‌محور مقدار %d/تعداد %d",
			legacyTotal, legacyLayerQty+legacyAvgQty, mappedTotal, mappedLayerQty+mappedAvgQty)
	}
	report.LegacyValueTotal = legacyTotal
	report.MappedValueTotal = mappedTotal
	report.PerLocationValue = map[string]int64{}
	for _, query := range []string{
		`SELECT stock_location_id, SUM(remaining_value) FROM valuation_layers GROUP BY stock_location_id`,
		`SELECT stock_location_id, SUM(value_total) FROM valuation_averages GROUP BY stock_location_id`,
	} {
		r, err := tx.QueryContext(ctx, query)
		if err != nil {
			return report, fmt.Errorf("cannot total per-location value: %w", err)
		}
		for r.Next() {
			var loc string
			var v int64
			if err := r.Scan(&loc, &v); err != nil {
				r.Close()
				return report, fmt.Errorf("cannot scan per-location value: %w", err)
			}
			report.PerLocationValue[loc] += v
		}
		if err := r.Err(); err != nil {
			r.Close()
			return report, fmt.Errorf("cannot iterate per-location value: %w", err)
		}
		r.Close()
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO location_valuation_migration_report
		 (id, executed_at, layers_mapped, allocations_mapped, averages_mapped, shortfalls_mapped,
		  settlements_mapped, pending_mapped, revaluations_mapped, legacy_value_total, mapped_value_total)
		 VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, report.LayersMapped, report.AllocationsMapped, report.AveragesMapped, report.ShortfallsMapped,
		report.SettlementsMapped, report.PendingMapped, report.RevaluationsMapped,
		report.LegacyValueTotal, report.MappedValueTotal); err != nil {
		return report, fmt.Errorf("cannot write migration report: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return report, fmt.Errorf("cannot commit backfill: %w", err)
	}
	return report, nil
}

// inboundLocation مکان حرکت‌های ورودی (quantity_delta > 0) یک رویداد و کالا را
// برمی‌گرداند؛ اگر چند مکان باشد با تطبیق مقدار لایه تلاش می‌کند و در غیر این صورت
// خطای ابهام می‌دهد.
func inboundLocation(ctx context.Context, tx *sql.Tx, eventID, productID string, qtyIn int64) (string, error) {
	locs, err := movementLocations(ctx, tx, eventID, productID, 1)
	if err != nil {
		return "", err
	}
	switch len(locs) {
	case 0:
		return "", fmt.Errorf("حرکت ورودی برای رویداد یافت نشد؛ مکان لایه قطعی نیست")
	case 1:
		return locs[0], nil
	}
	// چند مکان: با مقدار حرکت برابر quantity_in تفکیک کن.
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT stock_location_id FROM stock_movements
		  WHERE business_event_id = ? AND product_id = ? AND quantity_delta = ?`,
		eventID, productID, qtyIn)
	if err != nil {
		return "", fmt.Errorf("cannot resolve layer location by quantity: %w", err)
	}
	defer rows.Close()
	var candidates []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return "", fmt.Errorf("cannot scan candidate location: %w", err)
		}
		candidates = append(candidates, loc)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("cannot iterate candidate locations: %w", err)
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	return "", fmt.Errorf("رویداد در چند مکان (%v) حرکت ورودی دارد و انتساب لایه قطعی نیست", locs)
}

// movementLocations مکان‌های متمایز حرکت‌های یک رویداد/کالا را برمی‌گرداند.
// sign > 0 فقط ورودی، sign < 0 فقط خروجی، sign == 0 همه.
func movementLocations(ctx context.Context, tx *sql.Tx, eventID, productID string, sign int) ([]string, error) {
	query := `SELECT DISTINCT stock_location_id FROM stock_movements WHERE business_event_id = ? AND product_id = ?`
	args := []any{eventID, productID}
	switch {
	case sign > 0:
		query += ` AND quantity_delta > 0`
	case sign < 0:
		query += ` AND quantity_delta < 0`
	}
	query += ` ORDER BY stock_location_id`
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot read movement locations: %w", err)
	}
	defer rows.Close()
	var locs []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, fmt.Errorf("cannot scan movement location: %w", err)
		}
		locs = append(locs, loc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot iterate movement locations: %w", err)
	}
	return locs, nil
}

type locationQuantity struct {
	locationID string
	quantity   int64
}

func stockLocations(ctx context.Context, tx *sql.Tx, productID string) ([]locationQuantity, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT stock_location_id, quantity_balance FROM stock_balances
		  WHERE product_id = ? AND quantity_balance <> 0 ORDER BY stock_location_id`, productID)
	if err != nil {
		return nil, fmt.Errorf("cannot read stock balances: %w", err)
	}
	defer rows.Close()
	var result []locationQuantity
	for rows.Next() {
		var lq locationQuantity
		if err := rows.Scan(&lq.locationID, &lq.quantity); err != nil {
			return nil, fmt.Errorf("cannot scan stock balance: %w", err)
		}
		result = append(result, lq)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot iterate stock balances: %w", err)
	}
	return result, nil
}
