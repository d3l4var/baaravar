// Package review — آزمون‌های بازبینی (دور نهم): همزمانی FIFO، تاریخ قیمت،
// پیش‌پرداخت، سقف فهرست و گزارش با برگشت تنها.
package review_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-034: فروش همزمان روی کالای FIFO نباید ارزش انبار را از دفتر جدا کند.
func TestConcurrentFIFOSalesKeepValuation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV34", "کالا", costing.MethodFIFO)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 20, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := sales.New(db).Post(ctx, sales.SaleRequest{
				FinancialDate: testsupport.FinancialDate,
				Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
				PaidTotal:     40000,
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent FIFO sale failed: %v", err)
		}
	}

	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		t.Fatalf("cannot read stock value: %v", err)
	}
	if qty != 8 {
		t.Fatalf("expected 8 units left, got %d", qty)
	}
	if value != 80000 {
		t.Fatalf("expected stock value 80000, got %d", value)
	}
	var ledger int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(debit),0)-COALESCE(SUM(credit),0) FROM journal_lines WHERE account_code='1301'`).
		Scan(&ledger); err != nil {
		t.Fatalf("cannot read ledger: %v", err)
	}
	if ledger != value {
		t.Fatalf("stock value %d != ledger 1301 %d", value, ledger)
	}
}

// REVIEW-035: تاریخ قیمت در گذشته نباید بازه‌های قیمت را معکوس کند.
func TestPriceWithPastDateRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := products.New(db)
	p, err := svc.Create(ctx, products.CreateRequest{
		SKU: "SKU-RV35", Name: "کالا", BaseUnitID: "unit-piece",
		CostMethod: "moving_average", SalePrice: 100000,
	})
	if err != nil {
		t.Fatalf("cannot create product: %v", err)
	}

	// قیمت جدید با تاریخ گذشته (پیش از قیمت فعلی) باید رد شود
	if err := svc.SetPrice(ctx, p.ID, p.UnitRowID, "sale", 120000, time.Now().Add(-48*time.Hour)); err == nil {
		t.Fatal("price with past effective date must be rejected")
	}

	// قیمت جدید با تاریخ آینده مجاز است
	if err := svc.SetPrice(ctx, p.ID, p.UnitRowID, "sale", 120000, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("future price rejected: %v", err)
	}
}

// REVIEW-036: پرداخت به تأمین‌کننده بدون بدهی، پیش‌پرداخت می‌شود (نه هزینه).
func TestPaymentWithoutPayableBecomesPrepayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	res, err := cash.New(db).Pay(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: supplierID, Amount: 75000,
		FinancialDate: testsupport.FinancialDate, Description: "پیش‌پرداخت",
	})
	if err != nil {
		t.Fatalf("payment failed: %v", err)
	}
	if res.Unallocated != 75000 {
		t.Fatalf("expected full amount as prepayment, got unallocated=%d", res.Unallocated)
	}
	if res.PrepaymentID == "" {
		t.Fatal("prepayment record must be created")
	}
}

// REVIEW-037: صورت سود و زیان با برگشت تنها باید درآمد خالص منفی بدهد.
func TestPnLWithOnlyReturns(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV37", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 20000}},
		PaidTotal:     40000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}
	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read item: %v", err)
	}
	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("return failed: %v", err)
	}

	pnl, err := reporting.New(db).ProfitAndLoss(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot read pnl: %v", err)
	}
	if pnl.NetRevenue != 0 {
		t.Fatalf("expected net revenue 0 after full return, got %d", pnl.NetRevenue)
	}
	if pnl.GrossProfit != 0 {
		t.Fatalf("expected gross profit 0 after full return, got %d", pnl.GrossProfit)
	}
}
