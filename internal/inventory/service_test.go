package inventory_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/inventory"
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

func post(t *testing.T, db *sql.DB, svc *inventory.Service, doc inventory.Document, lines []inventory.Line) []inventory.Result {
	t.Helper()
	var results []inventory.Result
	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		r, err := svc.PostDocument(context.Background(), tx, doc, lines)
		results = r
		return err
	})
	return results
}

// INV-001: ورود کالا موجودی را افزایش می‌دهد.
func TestINV001ReceiveIncreasesStock(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := inventory.New()
	productID := testsupport.CreateProduct(t, db, "SKU-1", "شکر", "moving_average")
	eventID := recordEvent(t, db, "purchase.posted:p1", events.EventTypePurchasePosted, "purchase", "p1")

	res := post(t, db, svc, inventory.Document{
		EventID: eventID, DocumentType: "purchase_receipt",
		FinancialDate: testsupport.FinancialDate, OccurredAt: time.Now().UTC().UnixMilli(),
		SourceDocumentID: "p1", SourceDocumentType: "purchase",
	}, []inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: 10}})

	if len(res) != 1 || res[0].QuantityAfter != 10 || res[0].IsNegative {
		t.Fatalf("expected balance 10 non-negative, got %+v", res)
	}
	bal, err := svc.Balance(context.Background(), db, productID, testsupport.LocationID)
	if err != nil {
		t.Fatalf("cannot read balance: %v", err)
	}
	if bal != 10 {
		t.Fatalf("expected 10, got %d", bal)
	}
}

// INV-002: خروج کالا موجودی را کاهش می‌دهد.
func TestINV002IssueDecreasesStock(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := inventory.New()
	productID := testsupport.CreateProduct(t, db, "SKU-2", "برنج", "moving_average")

	inEv := recordEvent(t, db, "purchase.posted:p2", events.EventTypePurchasePosted, "purchase", "p2")
	post(t, db, svc, inventory.Document{EventID: inEv, DocumentType: "purchase_receipt", FinancialDate: testsupport.FinancialDate},
		[]inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: 10}})

	outEv := recordEvent(t, db, "sale.posted:s2", events.EventTypeSalePosted, "sale", "s2")
	res := post(t, db, svc, inventory.Document{EventID: outEv, DocumentType: "sale_issue", FinancialDate: testsupport.FinancialDate},
		[]inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: -4}})

	if res[0].QuantityAfter != 6 {
		t.Fatalf("expected 6, got %d", res[0].QuantityAfter)
	}
}

// INV-003: موجودی منفی مجاز است اما با علامت‌گذاری صریح؛
// Projection مانده باید از گردش‌ها قابل بازسازی باشد.
func TestINV003NegativeStockIsAllowedAndTraceable(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := inventory.New()
	productID := testsupport.CreateProduct(t, db, "SKU-3", "روغن", "moving_average")

	inEv := recordEvent(t, db, "purchase.posted:p3", events.EventTypePurchasePosted, "purchase", "p3")
	post(t, db, svc, inventory.Document{EventID: inEv, DocumentType: "purchase_receipt", FinancialDate: testsupport.FinancialDate},
		[]inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: 10}})

	outEv := recordEvent(t, db, "sale.posted:s3", events.EventTypeSalePosted, "sale", "s3")
	res := post(t, db, svc, inventory.Document{EventID: outEv, DocumentType: "sale_issue", FinancialDate: testsupport.FinancialDate},
		[]inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: -12}})

	if res[0].QuantityAfter != -2 || !res[0].IsNegative {
		t.Fatalf("expected negative balance -2, got %+v", res)
	}

	testsupport.WithTx(t, db, func(tx *sql.Tx) error {
		mismatches, err := svc.RebuildBalances(context.Background(), tx)
		if err != nil {
			return err
		}
		if mismatches != 0 {
			t.Fatalf("expected 0 mismatches between movements and balances, got %d", mismatches)
		}
		return nil
	})
}

// گردش موجودی تغییرناپذیر است.
func TestStockMovementsAreImmutable(t *testing.T) {
	db := testsupport.OpenDB(t)
	svc := inventory.New()
	productID := testsupport.CreateProduct(t, db, "SKU-4", "چای", "moving_average")
	ev := recordEvent(t, db, "purchase.posted:p4", events.EventTypePurchasePosted, "purchase", "p4")
	post(t, db, svc, inventory.Document{EventID: ev, DocumentType: "purchase_receipt", FinancialDate: testsupport.FinancialDate},
		[]inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: 5}})

	if _, err := db.Exec(`UPDATE stock_movements SET quantity_delta = 999`); err == nil {
		t.Fatal("expected trigger to block update of stock movements")
	}
	if _, err := db.Exec(`DELETE FROM stock_movements`); err == nil {
		t.Fatal("expected trigger to block delete of stock movements")
	}
}
