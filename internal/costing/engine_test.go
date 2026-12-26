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
