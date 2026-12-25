// Package accounting_test — سناریوی حیاتی بارآور
//
// سناریوی فروش-منفی-خرید (REPOSITORY_STRUCTURE §5.3):
//
//	۱. موجودی اولیه ۱۰ عدد
//	۲. فروش ۱۲ عدد (موجودی منفی ۲ با ارزش‌گذاری موقت)
//	۳. خرید بعدی ۲۰ عدد (تسویه کسری)
//	۴. تعدیل بهای تمام‌شده
//	۵. بررسی سود فروش و تراز دفتر کل
//
// اگر این سناریو درست اجرا نشود، موتور مالی و انبارداری قابل انتشار نیست.
package accounting_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/accounting"
	"github.com/d3l4var/baaravar/internal/core/events"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/inventory"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

type flow struct {
	db   *sql.DB
	inv  *inventory.Service
	cost *costing.Engine
	acc  *accounting.Engine
}

func newFlow(t *testing.T) *flow {
	db := testsupport.OpenDB(t)
	return &flow{db: db, inv: inventory.New(), cost: costing.New(db), acc: accounting.New(db)}
}

func (f *flow) record(t *testing.T, tx *sql.Tx, key string, et events.EventType, docType, docID string) (string, error) {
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
	return res.EventID, err
}

// purchase یک چرخه خرید کامل را در یک تراکنش اتمیک اجرا می‌کند.
func (f *flow) purchase(t *testing.T, productID, docID string, qty, unitCost int64) costing.Settlement {
	t.Helper()
	var settlement costing.Settlement
	testsupport.WithTx(t, f.db, func(tx *sql.Tx) error {
		ctx := context.Background()
		total := qty * unitCost
		ev, err := f.record(t, tx, "purchase.posted:"+docID, events.EventTypePurchasePosted, "purchase", docID)
		if err != nil {
			return err
		}
		if _, err := f.inv.PostDocument(ctx, tx, inventory.Document{
			EventID: ev, DocumentType: "purchase_receipt", FinancialDate: testsupport.FinancialDate,
			SourceDocumentID: docID, SourceDocumentType: "purchase",
		}, []inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: qty}}); err != nil {
			return err
		}
		settlement, err = f.cost.Receive(ctx, tx, costing.Receipt{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			LocationID: costing.LocationMain,
			Quantity:   qty, UnitCost: unitCost, SourceDocumentID: docID, SourceDocumentType: "purchase",
		})
		if err != nil {
			return err
		}
		if _, err := f.acc.Post(ctx, tx, accounting.PostRequest{
			EventID: ev, EventType: "purchase.posted", FinancialDate: testsupport.FinancialDate,
			Amounts:            accounting.Amounts{Amount: total, Total: total},
			SourceDocumentID:   docID,
			SourceDocumentType: "purchase",
		}); err != nil {
			return err
		}
		if settlement.Adjustment != 0 {
			if _, err := f.acc.Post(ctx, tx, accounting.PostRequest{
				EventID: ev, EventType: "inventory.revalued", FinancialDate: testsupport.FinancialDate,
				Description:        "تعدیل بهای تمام‌شده کسری موجودی",
				Amounts:            accounting.Amounts{Amount: settlement.Adjustment},
				SourceDocumentID:   docID,
				SourceDocumentType: "purchase",
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return settlement
}

// sale یک چرخه فروش کامل را در یک تراکنش اتمیک اجرا می‌کند.
func (f *flow) sale(t *testing.T, productID, docID string, qty, unitPrice int64) costing.Result {
	t.Helper()
	var result costing.Result
	testsupport.WithTx(t, f.db, func(tx *sql.Tx) error {
		ctx := context.Background()
		amount := qty * unitPrice
		ev, err := f.record(t, tx, "sale.posted:"+docID, events.EventTypeSalePosted, "sale", docID)
		if err != nil {
			return err
		}
		if _, err := f.inv.PostDocument(ctx, tx, inventory.Document{
			EventID: ev, DocumentType: "sale_issue", FinancialDate: testsupport.FinancialDate,
			SourceDocumentID: docID, SourceDocumentType: "sale",
		}, []inventory.Line{{ProductID: productID, LocationID: testsupport.LocationID, QuantityDelta: -qty}}); err != nil {
			return err
		}
		result, err = f.cost.Issue(ctx, tx, costing.IssueRequest{
			EventID: ev, ProductID: productID, FinancialDate: testsupport.FinancialDate,
			LocationID: costing.LocationMain,
			Quantity:   qty, SourceDocumentID: docID, SourceDocumentType: "sale",
		})
		if err != nil {
			return err
		}
		if _, err := f.acc.Post(ctx, tx, accounting.PostRequest{
			EventID: ev, EventType: "sale.posted", FinancialDate: testsupport.FinancialDate,
			Amounts:            accounting.Amounts{Subtotal: amount, Total: amount, Amount: amount},
			SourceDocumentID:   docID,
			SourceDocumentType: "sale",
		}); err != nil {
			return err
		}
		if _, err := f.acc.Post(ctx, tx, accounting.PostRequest{
			EventID: ev, EventType: "sale.cost_posted", FinancialDate: testsupport.FinancialDate,
			Description:        "بهای کالای فروش‌رفته",
			Amounts:            accounting.Amounts{Cost: result.Amount},
			SourceDocumentID:   docID,
			SourceDocumentType: "sale",
		}); err != nil {
			return err
		}
		return nil
	})
	return result
}

func TestNegativeInventoryScenario(t *testing.T) {
	f := newFlow(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, f.db, "SKU-CRIT", "کالای سناریو", costing.MethodMovingAverage)

	// ۱) موجودی اولیه: خرید ۱۰ عدد به بهای ۸۰٬۰۰۰ ریال
	f.purchase(t, productID, "P-1405-000001", 10, 80000)

	// ۲) فروش ۱۲ عدد به قیمت ۱۰۰٬۰۰۰ ریال — ۲ عدد کسری
	saleResult := f.sale(t, productID, "S-1405-000001", 12, 100000)
	if saleResult.Amount != 960000 {
		t.Fatalf("expected sale cost 960000 (800000 real + 160000 provisional), got %d", saleResult.Amount)
	}
	if !saleResult.Provisional || saleResult.ProvisionalAmount != 160000 {
		t.Fatalf("expected provisional valuation of 160000, got %+v", saleResult)
	}

	// ۳) خرید بعدی: ۲۰ عدد به بهای ۹۰٬۰۰۰ ریال — کسری تسویه می‌شود
	settlement := f.purchase(t, productID, "P-1405-000002", 20, 90000)
	if settlement.SettledQuantity != 2 {
		t.Fatalf("expected 2 units of shortfall settled, got %d", settlement.SettledQuantity)
	}
	if settlement.Adjustment != 20000 {
		t.Fatalf("expected cost adjustment 20000, got %d", settlement.Adjustment)
	}

	// ۴) موجودی و ارزش انبار
	bal, err := f.inv.Balance(ctx, f.db, productID, testsupport.LocationID)
	if err != nil {
		t.Fatalf("cannot read stock balance: %v", err)
	}
	if bal != 18 {
		t.Fatalf("expected 18 units in stock, got %d", bal)
	}
	qty, value, err := f.cost.StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 18 || value != 1620000 {
		t.Fatalf("expected 18 units worth 1620000, got %d units worth %d", qty, value)
	}

	// ۵) دفتر کل: موجودی کالا باید با ارزش انبار تطبیق داشته باشد
	inventoryAccount, err := f.acc.Balance(ctx, "1301", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read inventory account: %v", err)
	}
	if inventoryAccount != value {
		t.Fatalf("inventory account (%d) must equal stock value (%d)", inventoryAccount, value)
	}

	// ۶) سود فروش: درآمد ۱٬۲۰۰٬۰۰۰ − بهای تمام‌شده ۹۸۰٬۰۰۰ = ۲۲۰٬۰۰۰
	revenue, err := f.acc.Balance(ctx, "4001", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read revenue: %v", err)
	}
	cogs, err := f.acc.Balance(ctx, "5001", testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read COGS: %v", err)
	}
	profit := -revenue - cogs
	if profit != 220000 {
		t.Fatalf("expected profit 220000, got %d (revenue %d, cogs %d)", profit, -revenue, cogs)
	}

	// ۷) تراز دفتر کل
	debit, credit, err := f.acc.TrialBalance(ctx, testsupport.CloseDate)
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	if debit != credit {
		t.Fatalf("trial balance must be equal: debit %d != credit %d", debit, credit)
	}

	// ۸) Projection مانده باید دقیقاً از گردش‌ها بازسازی شود
	testsupport.WithTx(t, f.db, func(tx *sql.Tx) error {
		mismatches, err := f.inv.RebuildBalances(ctx, tx)
		if err != nil {
			return err
		}
		if mismatches != 0 {
			t.Fatalf("expected 0 balance mismatches, got %d", mismatches)
		}
		return nil
	})

	// ۹) هیچ کسری معلقی نباید باقی بماند
	var pending int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM valuation_shortfalls WHERE status IN ('pending', 'partial')`).Scan(&pending); err != nil {
		t.Fatalf("cannot count pending shortfalls: %v", err)
	}
	if pending != 0 {
		t.Fatalf("expected no pending shortfalls, got %d", pending)
	}
}
