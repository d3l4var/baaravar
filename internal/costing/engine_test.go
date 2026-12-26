package costing_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func recordEvent(t *testing.T, db *sql.DB, key string, et events.EventType, docType, docID string) string {
	t.Helper()
	var eventID string
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		res, err := events.Record(context.Background(), tx, events.BusinessEvent{
			EventType:        et,
			SourceDocumentID: docID,
			SourceDocType:    docType,
			OccurredAt:       time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC),
			FinancialDate:    testsupport.FinancialDate,
			FiscalPeriodID:   testsupport.PeriodID,
			IdempotencyKey:   key,
			ContentHash:      events.HashContent(key),
		})
		eventID = res.EventID
		return err
	})
	return eventID
}

func receive(t *testing.T, db *sql.DB, e *costing.Engine, ev, productID string, qty, unitCost int64) costing.Settlement {
	t.Helper()
	var s costing.Settlement
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		var err error
		s, err = e.Receive(context.Background(), tx, costing.Receipt{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			LocationID: costing.LocationMain,
			Quantity:   qty, UnitCost: unitCost, SourceDocumentID: "purchase-1", SourceDocumentType: "purchase",
		})
		return err
	})
	return s
}

func issue(t *testing.T, db *sql.DB, e *costing.Engine, ev, productID string, qty int64) costing.Result {
	t.Helper()
	var r costing.Result
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		var err error
		r, err = e.Issue(context.Background(), tx, costing.IssueRequest{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			LocationID: costing.LocationMain,
			Quantity:   qty, SourceDocumentID: "sale-1", SourceDocumentType: "sale",
		})
		return err
	})
	return r
}

// COST-001: میانگین موزون متحرک — مثال سند ACCOUNTING_RULES §8.1
func TestCOST001MovingAverage(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-MA", "شوینده", costing.MethodMovingAverage)

	receive(t, db, e, recordEvent(t, db, "purchase.posted:ma1", events.EventTypePurchasePosted, "purchase", "ma1"), productID, 10, 80000)
	receive(t, db, e, recordEvent(t, db, "purchase.posted:ma2", events.EventTypePurchasePosted, "purchase", "ma2"), productID, 10, 90000)

	qty, value, err := e.StockValue(context.Background(), productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 20 || value != 1700000 {
		t.Fatalf("expected 20 units worth 1700000, got %d units worth %d", qty, value)
	}

	res := issue(t, db, e, recordEvent(t, db, "sale.posted:ma3", events.EventTypeSalePosted, "sale", "ma3"), productID, 12)
	if res.Amount != 1020000 {
		t.Fatalf("expected COGS 1020000, got %d", res.Amount)
	}
	if res.Provisional {
		t.Fatal("expected a fully valued issue")
	}

	qty, value, err = e.StockValue(context.Background(), productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 8 || value != 680000 {
		t.Fatalf("expected 8 units worth 680000, got %d units worth %d", qty, value)
	}
}

// COST-002: FIFO — مصرف لایه‌های قدیمی‌تر ابتدا (ACCOUNTING_RULES §8.2)
func TestCOST002FIFO(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-FIFO", "کنسرو", costing.MethodFIFO)

	receive(t, db, e, recordEvent(t, db, "purchase.posted:f1", events.EventTypePurchasePosted, "purchase", "f1"), productID, 10, 80000)
	receive(t, db, e, recordEvent(t, db, "purchase.posted:f2", events.EventTypePurchasePosted, "purchase", "f2"), productID, 10, 90000)

	res := issue(t, db, e, recordEvent(t, db, "sale.posted:f3", events.EventTypeSalePosted, "sale", "f3"), productID, 12)
	if res.Amount != 980000 {
		t.Fatalf("expected FIFO COGS 980000, got %d", res.Amount)
	}

	qty, value, err := e.StockValue(context.Background(), productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 8 || value != 720000 {
		t.Fatalf("expected 8 units worth 720000, got %d units worth %d", qty, value)
	}

	var allocations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM valuation_allocations WHERE product_id = ?`, productID).Scan(&allocations); err != nil {
		t.Fatalf("cannot count allocations: %v", err)
	}
	if allocations != 2 {
		t.Fatalf("expected 2 layer allocations, got %d", allocations)
	}
}

// COST-003: تسویه کسری — بهای موقت با ورود بعدی تعدیل می‌شود.
func TestCOST003ShortfallSettlement(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-SH", "ماست", costing.MethodMovingAverage)

	receive(t, db, e, recordEvent(t, db, "purchase.posted:sh1", events.EventTypePurchasePosted, "purchase", "sh1"), productID, 10, 80000)

	res := issue(t, db, e, recordEvent(t, db, "sale.posted:sh2", events.EventTypeSalePosted, "sale", "sh2"), productID, 12)
	if res.Amount != 960000 {
		t.Fatalf("expected 800000 real + 160000 provisional = 960000, got %d", res.Amount)
	}
	if !res.Provisional || res.ProvisionalAmount != 160000 {
		t.Fatalf("expected provisional amount 160000, got %+v", res)
	}
	qty, value, err := e.StockValue(context.Background(), productID)
	if err != nil {
		t.Fatalf("cannot read negative stock value: %v", err)
	}
	if qty != -2 || value != -160000 {
		t.Fatalf("negative stock must retain provisional valuation -2 / -160000, got %d / %d", qty, value)
	}

	var status string
	var shortQty int64
	if err := db.QueryRow(`SELECT status, shortfall_quantity FROM valuation_shortfalls WHERE id = ?`, res.ShortfallID).
		Scan(&status, &shortQty); err != nil {
		t.Fatalf("cannot read shortfall: %v", err)
	}
	if status != "pending" || shortQty != 2 {
		t.Fatalf("expected pending shortfall of 2, got %s/%d", status, shortQty)
	}

	settlement := receive(t, db, e, recordEvent(t, db, "purchase.posted:sh3", events.EventTypePurchasePosted, "purchase", "sh3"), productID, 20, 90000)
	if settlement.SettledQuantity != 2 {
		t.Fatalf("expected 2 units settled, got %d", settlement.SettledQuantity)
	}
	if settlement.Adjustment != 20000 {
		t.Fatalf("expected adjustment 20000 (180000 actual - 160000 provisional), got %d", settlement.Adjustment)
	}

	if err := db.QueryRow(`SELECT status FROM valuation_shortfalls WHERE id = ?`, res.ShortfallID).Scan(&status); err != nil {
		t.Fatalf("cannot read shortfall status: %v", err)
	}
	if status != "settled" {
		t.Fatalf("expected settled shortfall, got %s", status)
	}

	qty, value, err = e.StockValue(context.Background(), productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 18 || value != 1620000 {
		t.Fatalf("expected 18 units worth 1620000, got %d units worth %d", qty, value)
	}
}

// COST-004: FIFO shortfalls settled by one receipt must receive cumulative
// proportional value shares; per-row truncation must not leak value to stock.
func TestCOST004MultipleShortfallsPreserveRoundingRemainder(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-SH-MULTI", "کالای کسری چندگانه", costing.MethodFIFO)

	receive(t, db, e, recordEvent(t, db, "purchase.posted:shm1", events.EventTypePurchasePosted, "purchase", "shm1"), productID, 1, 100)
	first := issue(t, db, e, recordEvent(t, db, "sale.posted:shm2", events.EventTypeSalePosted, "sale", "shm2"), productID, 2)
	second := issue(t, db, e, recordEvent(t, db, "sale.posted:shm3", events.EventTypeSalePosted, "sale", "shm3"), productID, 1)
	if !first.Provisional || first.ProvisionalAmount != 100 || !second.Provisional || second.ProvisionalAmount != 100 {
		t.Fatalf("expected two provisional shortfalls of 100, first=%+v second=%+v", first, second)
	}

	var settlement costing.Settlement
	settlementEvent := recordEvent(t, db, "purchase.posted:shm4", events.EventTypePurchasePosted, "purchase", "shm4")
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		var err error
		settlement, err = e.Receive(context.Background(), tx, costing.Receipt{
			EventID: settlementEvent, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			LocationID: costing.LocationMain,
			Quantity:   3, TotalValue: 1001, SourceDocumentID: "purchase-2", SourceDocumentType: "purchase",
		})
		return err
	})
	if settlement.SettledQuantity != 2 || settlement.SettledValue != 667 || settlement.Adjustment != 467 {
		t.Fatalf("cumulative settlement mismatch: %+v", settlement)
	}

	var actual, provisional, adjustment int64
	if err := db.QueryRow(`
		SELECT COALESCE(SUM(ss.actual_total),0), COALESCE(SUM(ss.provisional_total),0), COALESCE(SUM(ss.adjustment_amount),0)
		  FROM valuation_settlements ss
		  JOIN valuation_shortfalls ns ON ns.id = ss.shortfall_id
		 WHERE ns.product_id = ?`, productID).Scan(&actual, &provisional, &adjustment); err != nil {
		t.Fatalf("read shortfall settlements: %v", err)
	}
	if actual != 667 || provisional != 200 || adjustment != 467 {
		t.Fatalf("settlement ledger mismatch: actual=%d provisional=%d adjustment=%d", actual, provisional, adjustment)
	}
	qty, value, err := e.StockValue(context.Background(), productID)
	if err != nil {
		t.Fatalf("read remaining FIFO value: %v", err)
	}
	if qty != 1 || value != 334 {
		t.Fatalf("remaining FIFO stock must retain 1 unit / 334 value, got %d / %d", qty, value)
	}
}

func TestCOST005ReceiptValueOverflowIsRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	productID := testsupport.CreateProduct(t, db, "SKU-SH-OVERFLOW", "کالای سرریز", costing.MethodFIFO)
	overflowEvent := recordEvent(t, db, "purchase.posted:overflow", events.EventTypePurchasePosted, "purchase", "overflow")
	var receiveErr error
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		_, receiveErr = e.Receive(context.Background(), tx, costing.Receipt{
			EventID: overflowEvent, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			LocationID: costing.LocationMain,
			Quantity:   int64(^uint64(0) >> 1), UnitCost: 2,
			SourceDocumentID: "purchase-overflow", SourceDocumentType: "purchase",
		})
		return nil
	})
	if receiveErr == nil {
		t.Fatal("overflowing quantity × unit cost must be rejected")
	}
}

// COST-006: both costing methods keep negative provisional valuation and
// restore quantity correctly when a receipt is consumed entirely by a shortfall.
func TestCOST006NegativeStockValueAndExactSettlement(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			e := costing.New(db)
			productID := testsupport.CreateProduct(t, db, "SKU-SH-EXACT-"+method, "کسری با تسویه دقیق", method)
			receive(t, db, e, recordEvent(t, db, "purchase.posted:exact1:"+method, events.EventTypePurchasePosted, "purchase", "exact1-"+method), productID, 1, 100)
			res := issue(t, db, e, recordEvent(t, db, "sale.posted:exact2:"+method, events.EventTypeSalePosted, "sale", "exact2-"+method), productID, 2)
			if !res.Provisional || res.ProvisionalAmount != 100 {
				t.Fatalf("expected 100 provisional COGS, got %+v", res)
			}
			qty, value, err := e.StockValue(context.Background(), productID)
			if err != nil {
				t.Fatalf("read negative stock value: %v", err)
			}
			if qty != -1 || value != -100 {
				t.Fatalf("negative stock value = %d / %d, want -1 / -100", qty, value)
			}
			settlement := receive(t, db, e, recordEvent(t, db, "purchase.posted:exact3:"+method, events.EventTypePurchasePosted, "purchase", "exact3-"+method), productID, 1, 120)
			if settlement.SettledQuantity != 1 || settlement.SettledValue != 120 || settlement.Adjustment != 20 {
				t.Fatalf("exact shortfall settlement mismatch: %+v", settlement)
			}
			qty, value, err = e.StockValue(context.Background(), productID)
			if err != nil {
				t.Fatalf("read stock after exact settlement: %v", err)
			}
			if qty != 0 || value != 0 {
				t.Fatalf("fully settled negative stock must return to 0 / 0, got %d / %d", qty, value)
			}
		})
	}
}

type fixedCostMethodProvider struct {
	method string
	err    error
}

func (p fixedCostMethodProvider) CostMethodTx(ctx context.Context, tx *sql.Tx, productID string) (string, error) {
	return p.method, p.err
}

func (p fixedCostMethodProvider) CostMethod(ctx context.Context, productID string) (string, error) {
	return p.method, p.err
}

// COST-007: مرز ماژولی H6/B5 — موتور روش بهای تمام‌شده را از Provider تزریقی
// می‌گیرد (هم در تراکنش و هم در خواندن‌ها)، نه از خواندن مستقیم جدول products.
func TestCOST007CostMethodProviderInjection(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-COST-007", "کالای Provider", costing.MethodMovingAverage)

	// Provider تزریقی FIFO را برمی‌گرداند در حالی که جدول products میانگین موزون است.
	engine := costing.NewWithProvider(db, fixedCostMethodProvider{method: costing.MethodFIFO})
	receive(t, db, engine, recordEvent(t, db, "cost007:recv", events.EventTypePurchasePosted, "purchase", "pur-c007"), productID, 2, 100)
	res := issue(t, db, engine, recordEvent(t, db, "cost007:issue", events.EventTypeSalePosted, "sale", "sal-c007"), productID, 1)
	if res.Method != costing.MethodFIFO {
		t.Fatalf("issue method = %s, want fifo from injected provider", res.Method)
	}
	var layers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM valuation_layers WHERE product_id = ?`, productID).Scan(&layers); err != nil {
		t.Fatalf("count layers: %v", err)
	}
	if layers != 1 {
		t.Fatalf("valuation_layers rows = %d, want 1 (FIFO path via provider)", layers)
	}
	qty, value, err := engine.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("stock value: %v", err)
	}
	if qty != 1 || value != 100 {
		t.Fatalf("stock value = %d/%d, want 1/100", qty, value)
	}

	// خطای Provider باید منتقل شود (fail-closed) و هیچ ردیفی ننویسد.
	broken := costing.NewWithProvider(db, fixedCostMethodProvider{err: fmt.Errorf("provider unavailable")})
	ev := recordEvent(t, db, "cost007:broken", events.EventTypePurchasePosted, "purchase", "pur-c007b")
	var recvErr error
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		_, recvErr = broken.Receive(ctx, tx, costing.Receipt{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			LocationID: costing.LocationMain, Quantity: 1, UnitCost: 100,
			SourceDocumentID: "pur-c007b", SourceDocumentType: "purchase",
		})
		return nil
	})
	if recvErr == nil || !strings.Contains(recvErr.Error(), "provider unavailable") {
		t.Fatalf("expected provider error, got %v", recvErr)
	}
}

// COST-008: transfers are rejected when the destination has unresolved
// valuation shortfalls. A transfer is not a purchase receipt and cannot
// silently settle provisional COGS without a purchase-linked valuation event.
func TestCOST008TransferIntoUnresolvedShortfallIsRejected(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			e := costing.New(db)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-TRANSFER-SHORT-"+method, "انتقال به مقصد دارای کسری", method)

			purchaseEvent := recordEvent(t, db, "cost008:purchase:"+method, events.EventTypePurchasePosted, "purchase", "cost008-purchase-"+method)
			testsupport.WithTx(t, db, func(tx *sql.Tx) error {
				_, err := e.Receive(ctx, tx, costing.Receipt{
					EventID: purchaseEvent, ProductID: productID, LocationID: costing.LocationQuarantine,
					FinancialDate: testsupport.FinancialDate, Quantity: 2, UnitCost: 100,
					SourceDocumentID: "cost008-source", SourceDocumentType: "purchase",
				})
				return err
			})

			saleEvent := recordEvent(t, db, "cost008:sale:"+method, events.EventTypeSalePosted, "sale", "cost008-sale-"+method)
			testsupport.WithTx(t, db, func(tx *sql.Tx) error {
				_, err := e.Issue(ctx, tx, costing.IssueRequest{
					EventID: saleEvent, ProductID: productID, LocationID: costing.LocationMain,
					FinancialDate: testsupport.FinancialDate, Quantity: 2,
					SourceDocumentID: "cost008-sale", SourceDocumentType: "sale",
				})
				return err
			})

			// Transfer must reject on the destination shortfall guard before
			// consuming an event. Do not persist an orphan business event for a
			// transfer that is expected to be rejected.
			transferEvent := "evt-cost008-transfer-" + method
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatalf("begin transfer transaction: %v", err)
			}
			_, transferErr := e.Transfer(ctx, tx, costing.TransferRequest{
				EventID: transferEvent, ProductID: productID,
				FromLocationID: costing.LocationQuarantine, ToLocationID: costing.LocationMain,
				FinancialDate: testsupport.FinancialDate, Quantity: 2,
				SourceDocumentID: "cost008-transfer", SourceDocumentType: "stock_document",
			})
			if rollbackErr := tx.Rollback(); rollbackErr != nil {
				t.Fatalf("rollback rejected transfer: %v", rollbackErr)
			}
			if transferErr == nil {
				t.Fatal("transfer into a location with an unresolved shortfall must be rejected")
			}

			var pending int
			if err := db.QueryRow(`SELECT COUNT(*) FROM valuation_shortfalls
				WHERE product_id = ? AND stock_location_id = ? AND status IN ('pending','partial','blocked')`,
				productID, costing.LocationMain).Scan(&pending); err != nil {
				t.Fatalf("count destination shortfalls: %v", err)
			}
			if pending != 1 {
				t.Fatalf("destination shortfall count = %d, want 1", pending)
			}

			if method == costing.MethodMovingAverage {
				var qty, value int64
				if err := db.QueryRow(`SELECT quantity_total, value_total FROM valuation_averages
					WHERE product_id = ? AND stock_location_id = ?`, productID, costing.LocationQuarantine).Scan(&qty, &value); err != nil {
					t.Fatalf("read source moving average: %v", err)
				}
				if qty != 2 || value != 200 {
					t.Fatalf("source moving average changed after rejected transfer: %d/%d", qty, value)
				}
			} else {
				var qty, value int64
				if err := db.QueryRow(`SELECT COALESCE(SUM(quantity_remaining),0), COALESCE(SUM(remaining_value),0)
					FROM valuation_layers WHERE product_id = ? AND stock_location_id = ?`,
					productID, costing.LocationQuarantine).Scan(&qty, &value); err != nil {
					t.Fatalf("read source FIFO layers: %v", err)
				}
				if qty != 2 || value != 200 {
					t.Fatalf("source FIFO layers changed after rejected transfer: %d/%d", qty, value)
				}
			}
		})
	}
}

// COST-009: انتقال به/از مکان ضایعات رد می‌شود؛ ضایعات غیردارایی است و ارزش آن
// فقط با شناسایی خسارت (WriteOff) تعیین تکلیف می‌شود. گارد بر پایهٔ
// location_type است تا مکان‌های سفارشی ضایعات را نیز پوشش دهد.
func TestCOST009TransferWithWasteLocationIsRejected(t *testing.T) {
	for _, method := range []string{costing.MethodMovingAverage, costing.MethodFIFO} {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			e := costing.New(db)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-TRANSFER-WASTE-"+method, "انتقال به ضایعات", method)

			// مکان سفارشی از نوع waste؛ شناسهٔ آن loc-waste نیست.
			if _, err := db.Exec(`INSERT INTO stock_locations
				(id, name, code, location_type, is_active, created_at)
				VALUES ('loc-scrap-custom', 'ضایعات سفارشی', 'SCRAP-C', 'waste', 1, ?)`,
				time.Now().UTC().UnixMilli()); err != nil {
				t.Fatalf("seed custom waste location: %v", err)
			}

			purchaseEvent := recordEvent(t, db, "cost009:purchase:"+method, events.EventTypePurchasePosted, "purchase", "cost009-purchase-"+method)
			testsupport.WithTx(t, db, func(tx *sql.Tx) error {
				_, err := e.Receive(ctx, tx, costing.Receipt{
					EventID: purchaseEvent, ProductID: productID, LocationID: costing.LocationMain,
					FinancialDate: testsupport.FinancialDate, Quantity: 4, UnitCost: 100,
					SourceDocumentID: "cost009-source", SourceDocumentType: "purchase",
				})
				return err
			})

			// هر چهار جهت ممنوع: به/از هر دو مکان ضایعات (استاندارد و سفارشی).
			for _, pair := range [][2]string{
				{costing.LocationMain, costing.LocationWaste},
				{costing.LocationMain, "loc-scrap-custom"},
				{costing.LocationWaste, costing.LocationMain},
				{"loc-scrap-custom", costing.LocationMain},
			} {
				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					t.Fatalf("begin transfer transaction: %v", err)
				}
				_, transferErr := e.Transfer(ctx, tx, costing.TransferRequest{
					EventID: "evt-cost009-rejected", ProductID: productID,
					FromLocationID: pair[0], ToLocationID: pair[1],
					FinancialDate: testsupport.FinancialDate, Quantity: 1,
					SourceDocumentID: "cost009-transfer", SourceDocumentType: "stock_document",
				})
				if rollbackErr := tx.Rollback(); rollbackErr != nil {
					t.Fatalf("rollback rejected transfer: %v", rollbackErr)
				}
				if transferErr == nil {
					t.Fatalf("transfer %s -> %s must be rejected", pair[0], pair[1])
				}
			}

			// هیچ ردیف ارزشی در مکان‌های ضایعات ساخته نشده باشد و مبدأ دست‌نخورده بماند.
			var wasteRows int
			if err := db.QueryRow(`SELECT COUNT(*) FROM (
					SELECT product_id FROM valuation_averages WHERE product_id = ? AND stock_location_id IN ('loc-waste', 'loc-scrap-custom')
					UNION ALL
					SELECT product_id FROM valuation_layers WHERE product_id = ? AND stock_location_id IN ('loc-waste', 'loc-scrap-custom'))`,
				productID, productID).Scan(&wasteRows); err != nil {
				t.Fatalf("count waste valuation rows: %v", err)
			}
			if wasteRows != 0 {
				t.Fatalf("waste locations must hold no valuation rows, got %d", wasteRows)
			}
			mainQty, mainValue, err := e.LocationStockValue(ctx, productID, costing.LocationMain)
			if err != nil {
				t.Fatalf("read main stock value: %v", err)
			}
			if mainQty != 4 || mainValue != 400 {
				t.Fatalf("main stock changed after rejected transfers: %d/%d", mainQty, mainValue)
			}

			// کنترل مثبت: انتقال مجاز main → quarantine با حفظ ارزش.
			transferEvent := recordEvent(t, db, "stock.transferred:cost009-ok:"+method, events.EventTypeStockTransferred, "stock_document", "cost009-ok-"+method)
			testsupport.WithTx(t, db, func(tx *sql.Tx) error {
				_, err := e.Transfer(ctx, tx, costing.TransferRequest{
					EventID: transferEvent, ProductID: productID,
					FromLocationID: costing.LocationMain, ToLocationID: costing.LocationQuarantine,
					FinancialDate: testsupport.FinancialDate, Quantity: 2,
					SourceDocumentID: "cost009-ok", SourceDocumentType: "stock_document",
				})
				return err
			})
			mainQty, mainValue, err = e.LocationStockValue(ctx, productID, costing.LocationMain)
			if err != nil {
				t.Fatalf("read main stock value after transfer: %v", err)
			}
			if mainQty != 2 || mainValue != 200 {
				t.Fatalf("main stock after allowed transfer = %d/%d, want 2/200", mainQty, mainValue)
			}
			quarQty, quarValue, err := e.LocationStockValue(ctx, productID, costing.LocationQuarantine)
			if err != nil {
				t.Fatalf("read quarantine stock value: %v", err)
			}
			if quarQty != 2 || quarValue != 200 {
				t.Fatalf("quarantine stock after transfer = %d/%d, want 2/200", quarQty, quarValue)
			}
			totalQty, totalValue, err := e.StockValue(ctx, productID)
			if err != nil {
				t.Fatalf("read total stock value: %v", err)
			}
			if totalQty != 4 || totalValue != 400 {
				t.Fatalf("total stock value must be conserved (4/400), got %d/%d", totalQty, totalValue)
			}
		})
	}
}

// COST-010: واحدِ کسریِ «برگشتی به ضایعات» همچنان با ورود خرید تعیین تکلیف و
// با بهای واقعی تعدیل می‌شود (سیاست فعلی موتور). علامت‌گذاری ضایعات به‌تنهایی
// ارزش موقت را تغییر نمی‌دهد و تسویهٔ کامل، وضعیت را settled می‌کند.
func TestCOST010WasteReturnedShortfallSettlesByReceipt(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-WASTE-SH", "کسری با برگشت ضایعات", costing.MethodMovingAverage)

	receive(t, db, e, recordEvent(t, db, "purchase.posted:w1", events.EventTypePurchasePosted, "purchase", "w1"), productID, 5, 100)
	saleEvent := recordEvent(t, db, "sale.posted:w2", events.EventTypeSalePosted, "sale", "w2")
	var res costing.Result
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		var err error
		res, err = e.Issue(ctx, tx, costing.IssueRequest{
			EventID: saleEvent, ProductID: productID, LocationID: costing.LocationMain,
			FinancialDate: testsupport.FinancialDate, Quantity: 12,
			SourceDocumentID: "sale-w2", SourceDocumentType: "sale", SaleItemID: "sale-item-w2",
		})
		return err
	})
	if !res.Provisional || res.ProvisionalAmount != 700 {
		t.Fatalf("expected provisional shortfall 700, got %+v", res)
	}
	qty, value, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read negative stock value: %v", err)
	}
	if qty != -7 || value != -700 {
		t.Fatalf("negative stock = %d/%d, want -7/-700", qty, value)
	}

	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		return e.MarkWasteReturned(ctx, tx, res.ShortfallID, 2)
	})
	qty, value, err = e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read stock after waste marking: %v", err)
	}
	if qty != -7 || value != -700 {
		t.Fatalf("waste marking alone must not change provisional valuation, got %d/%d", qty, value)
	}

	// ورود ۵ عدد: تسویهٔ ۵ واحد (شامل ۲ واحد ضایعات‌خورده)؛ وضعیت partial می‌ماند.
	first := receive(t, db, e, recordEvent(t, db, "purchase.posted:w3", events.EventTypePurchasePosted, "purchase", "w3"), productID, 5, 120)
	if first.SettledQuantity != 5 || first.SettledValue != 600 || first.Adjustment != 100 {
		t.Fatalf("first settlement = %+v, want settled 5 / value 600 / adjustment 100", first)
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM valuation_shortfalls WHERE id = ?`, res.ShortfallID).Scan(&status); err != nil {
		t.Fatalf("read shortfall status: %v", err)
	}
	if status != "partial" {
		t.Fatalf("shortfall status = %s, want partial", status)
	}
	qty, value, err = e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read stock after first settlement: %v", err)
	}
	if qty != -2 || value != -200 {
		t.Fatalf("stock after first settlement = %d/%d, want -2/-200", qty, value)
	}

	// ورود ۲ عددِ باقی‌مانده: تسویهٔ کامل و بازگشت به 0/0.
	second := receive(t, db, e, recordEvent(t, db, "purchase.posted:w4", events.EventTypePurchasePosted, "purchase", "w4"), productID, 2, 130)
	if second.SettledQuantity != 2 || second.SettledValue != 260 || second.Adjustment != 60 {
		t.Fatalf("second settlement = %+v, want settled 2 / value 260 / adjustment 60", second)
	}
	if err := db.QueryRow(`SELECT status FROM valuation_shortfalls WHERE id = ?`, res.ShortfallID).Scan(&status); err != nil {
		t.Fatalf("read shortfall status: %v", err)
	}
	if status != "settled" {
		t.Fatalf("shortfall status = %s, want settled", status)
	}
	qty, value, err = e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read stock after full settlement: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("stock after full settlement = %d/%d, want 0/0", qty, value)
	}

	var actual, provisional, adjustment int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(actual_total),0), COALESCE(SUM(provisional_total),0), COALESCE(SUM(adjustment_amount),0)
		FROM valuation_settlements WHERE shortfall_id = ?`, res.ShortfallID).
		Scan(&actual, &provisional, &adjustment); err != nil {
		t.Fatalf("read settlement ledger: %v", err)
	}
	if actual != 860 || provisional != 700 || adjustment != 160 {
		t.Fatalf("settlement ledger = %d/%d/%d, want 860/700/160", actual, provisional, adjustment)
	}
}

// COST-011: برگشت فروشِ قلمِ دارای کسری باز، کسری همان قلم را در مکان خروج
// تسویه می‌کند (returned) و بهای بازیافتی فقط به اندازهٔ بخش باقی‌ماندهٔ کسری
// به موجودی برمی‌گردد.
func TestCOST011RestoreResolvesOpenShortfallReturn(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RESTORE-SH", "برگشت قلم کسری‌دار", costing.MethodMovingAverage)

	receive(t, db, e, recordEvent(t, db, "purchase.posted:r1", events.EventTypePurchasePosted, "purchase", "r1"), productID, 5, 100)
	saleEvent := recordEvent(t, db, "sale.posted:r2", events.EventTypeSalePosted, "sale", "r2")
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		_, err := e.Issue(ctx, tx, costing.IssueRequest{
			EventID: saleEvent, ProductID: productID, LocationID: costing.LocationMain,
			FinancialDate: testsupport.FinancialDate, Quantity: 8,
			SourceDocumentID: "sale-r2", SourceDocumentType: "sale", SaleItemID: "sale-item-r2",
		})
		return err
	})
	qty, value, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read negative stock value: %v", err)
	}
	if qty != -3 || value != -300 {
		t.Fatalf("negative stock = %d/%d, want -3/-300", qty, value)
	}

	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		return e.Restore(ctx, tx, costing.RestoreRequest{
			EventID: "evt-cost011-restore", ProductID: productID, LocationID: costing.LocationMain,
			SaleItemID: "sale-item-r2", FinancialDate: testsupport.FinancialDate,
			Quantity: 2, Value: 200,
			SourceDocumentID: "sale-return-1", SourceDocumentType: "sale",
		})
	})
	qty, value, err = e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read stock after restore: %v", err)
	}
	if qty != -1 || value != -100 {
		t.Fatalf("stock after restore = %d/%d, want -1/-100", qty, value)
	}
	var status string
	var returned int64
	if err := db.QueryRow(`SELECT status, returned_quantity FROM valuation_shortfalls WHERE sale_item_id = 'sale-item-r2'`).
		Scan(&status, &returned); err != nil {
		t.Fatalf("read shortfall after restore: %v", err)
	}
	if status != "partial" || returned != 2 {
		t.Fatalf("shortfall after restore = %s/%d, want partial/2", status, returned)
	}

	// تسویهٔ واحد باقی‌مانده با ورود خرید.
	settlement := receive(t, db, e, recordEvent(t, db, "purchase.posted:r3", events.EventTypePurchasePosted, "purchase", "r3"), productID, 1, 150)
	if settlement.SettledQuantity != 1 || settlement.SettledValue != 150 || settlement.Adjustment != 50 {
		t.Fatalf("settlement = %+v, want settled 1 / value 150 / adjustment 50", settlement)
	}
	qty, value, err = e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read stock after settlement: %v", err)
	}
	if qty != 0 || value != 0 {
		t.Fatalf("stock after settlement = %d/%d, want 0/0", qty, value)
	}
}

// COST-012: انتقال FIFO سن لایه‌ها را در مقصد حفظ می‌کند و ارزش کل بین
// مکان‌ها بدون نشتی جابه‌جا می‌شود.
func TestCOST012FIFOTransferPreservesLayerAgeAndValue(t *testing.T) {
	db := testsupport.OpenDB(t)
	e := costing.New(db)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-TRANSFER-FIFO", "انتقال FIFO", costing.MethodFIFO)

	firstEvent := recordEvent(t, db, "purchase.posted:t1", events.EventTypePurchasePosted, "purchase", "t1")
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		_, err := e.Receive(ctx, tx, costing.Receipt{
			EventID: firstEvent, ProductID: productID, LocationID: costing.LocationMain,
			FinancialDate: "2026-06-10", Quantity: 3, UnitCost: 100,
			SourceDocumentID: "purchase-t1", SourceDocumentType: "purchase",
		})
		return err
	})
	secondEvent := recordEvent(t, db, "purchase.posted:t2", events.EventTypePurchasePosted, "purchase", "t2")
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		_, err := e.Receive(ctx, tx, costing.Receipt{
			EventID: secondEvent, ProductID: productID, LocationID: costing.LocationMain,
			FinancialDate: testsupport.FinancialDate, Quantity: 3, UnitCost: 200,
			SourceDocumentID: "purchase-t2", SourceDocumentType: "purchase",
		})
		return err
	})

	transferEvent := recordEvent(t, db, "stock.transferred:t3", events.EventTypeStockTransferred, "stock_document", "t3")
	var moved costing.Result
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		var err error
		moved, err = e.Transfer(ctx, tx, costing.TransferRequest{
			EventID: transferEvent, ProductID: productID,
			FromLocationID: costing.LocationMain, ToLocationID: costing.LocationQuarantine,
			FinancialDate: testsupport.FinancialDate, Quantity: 4,
			SourceDocumentID: "transfer-t3", SourceDocumentType: "stock_document",
		})
		return err
	})
	if moved.Amount != 500 {
		t.Fatalf("transferred value = %d, want 500 (300 from layer 1 + 200 from layer 2)", moved.Amount)
	}

	mainQty, mainValue, err := e.LocationStockValue(ctx, productID, costing.LocationMain)
	if err != nil {
		t.Fatalf("read main stock value: %v", err)
	}
	if mainQty != 2 || mainValue != 400 {
		t.Fatalf("main stock after transfer = %d/%d, want 2/400", mainQty, mainValue)
	}
	quarQty, quarValue, err := e.LocationStockValue(ctx, productID, costing.LocationQuarantine)
	if err != nil {
		t.Fatalf("read quarantine stock value: %v", err)
	}
	if quarQty != 4 || quarValue != 500 {
		t.Fatalf("quarantine stock after transfer = %d/%d, want 4/500", quarQty, quarValue)
	}
	totalQty, totalValue, err := e.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("read total stock value: %v", err)
	}
	if totalQty != 6 || totalValue != 900 {
		t.Fatalf("total stock value must be conserved (6/900), got %d/%d", totalQty, totalValue)
	}

	// سن لایه‌ها در مقصد حفظ شده باشد: ۳ عدد از لایهٔ ۱۰ ژوئن و ۱ عدد از ۱۵ ژوئن.
	rows, err := db.Query(`SELECT layer_date, quantity_remaining FROM valuation_layers
		WHERE product_id = ? AND stock_location_id = ? AND quantity_remaining > 0
		ORDER BY layer_date`, productID, costing.LocationQuarantine)
	if err != nil {
		t.Fatalf("read destination layers: %v", err)
	}
	defer rows.Close()
	type destLayer struct {
		date string
		qty  int64
	}
	var dest []destLayer
	for rows.Next() {
		var l destLayer
		if err := rows.Scan(&l.date, &l.qty); err != nil {
			t.Fatalf("scan destination layer: %v", err)
		}
		dest = append(dest, l)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate destination layers: %v", err)
	}
	if len(dest) != 2 || dest[0].date != "2026-06-10" || dest[0].qty != 3 || dest[1].date != testsupport.FinancialDate || dest[1].qty != 1 {
		t.Fatalf("destination layers = %+v, want [{2026-06-10 3} {2026-06-15 1}]", dest)
	}
}
