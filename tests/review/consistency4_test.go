// Package review — آزمون‌های بازبینی (دور چهارم): همزمانی، ویرایش پیش‌نویس،
// محدوده برگشت، و صحت گزارش‌ها پس از بستن دوره.
package review_test

import (
	"context"
	"sync"
	"testing"

	"github.com/d3l4var/baaravar/internal/closing"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-015: ثبت همزمان چند فروش نباید شماره تکراری یا خطای قفل بدهد.
func TestConcurrentSalesGetUniqueDocumentNumbers(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV15", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 100, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := sales.New(db).Post(ctx, sales.SaleRequest{
				FinancialDate: testsupport.FinancialDate,
				Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
				PaidTotal:     20000,
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent sale failed: %v", err)
		}
	}

	var total, distinct int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT document_no) FROM sales`).Scan(&total, &distinct); err != nil {
		t.Fatalf("cannot count sales: %v", err)
	}
	if total != workers || distinct != workers {
		t.Fatalf("expected %d unique sales, got %d rows / %d distinct", workers, total, distinct)
	}

	// دفتر کل باید متوازن بماند
	assertLedgerBalanced(t, reporting.New(db))
}

// REVIEW-016: ویرایش پیش‌نویس (افزودن/حذف قلم) باید جمع‌ها را درست نگه دارد.
func TestDraftItemEditingUpdatesTotals(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	p1 := testsupport.CreateProduct(t, db, "SKU-RV16A", "کالا الف", costing.MethodMovingAverage)
	p2 := testsupport.CreateProduct(t, db, "SKU-RV16B", "کالا ب", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{
			{ProductID: p1, Quantity: 10, UnitPrice: 10000},
			{ProductID: p2, Quantity: 10, UnitPrice: 20000},
		},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	customerID := testsupport.CreateCustomer(t, db, "مشتری آزمون")
	svc := sales.New(db)
	draftID, documentNo, err := svc.CreateDraft(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: p1, Quantity: 2, UnitPrice: 30000}},
		PaidTotal:     0,
	})
	if err != nil {
		t.Fatalf("cannot create draft: %v", err)
	}
	if draftID == "" || documentNo == "" {
		t.Fatalf("draft must have id and document number, got %q / %q", draftID, documentNo)
	}
	var draftTotal int64
	if err := db.QueryRow(`SELECT total FROM sales WHERE id = ?`, draftID).Scan(&draftTotal); err != nil {
		t.Fatalf("cannot read draft total: %v", err)
	}
	if draftTotal != 60000 {
		t.Fatalf("expected draft total 60000, got %d", draftTotal)
	}

	if err := svc.AddItem(ctx, draftID, sales.Item{ProductID: p2, Quantity: 1, UnitPrice: 50000}); err != nil {
		t.Fatalf("cannot add item: %v", err)
	}
	var addedItemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ? AND product_id = ?`,
		draftID, p2).Scan(&addedItemID); err != nil {
		t.Fatalf("cannot read added item: %v", err)
	}
	if err := svc.RemoveItem(ctx, draftID, addedItemID); err != nil {
		t.Fatalf("cannot remove item: %v", err)
	}

	res, err := svc.PostDraft(ctx, draftID, "")
	if err != nil {
		t.Fatalf("cannot post draft: %v", err)
	}
	if res.Total != 60000 {
		t.Fatalf("expected posted total 60000 after add/remove, got %d", res.Total)
	}
}

// REVIEW-017: برگشت بیش از مقدار فروش‌رفته باید رد شود.
func TestReturnExceedingSoldQuantityRejected(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV17", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}

	svc := sales.New(db)
	sale, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 30000}},
		PaidTotal:     90000,
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	var itemID string
	if err := db.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, sale.SaleID).Scan(&itemID); err != nil {
		t.Fatalf("cannot read sale item: %v", err)
	}

	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 5, QualityStatus: "sellable"}},
	}); err == nil {
		t.Fatal("expected error when returning more than sold")
	}

	// برگشت معتبر: ۲ عدد
	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err != nil {
		t.Fatalf("valid return failed: %v", err)
	}

	// برگشت دوباره ۲ عدد دیگر باید رد شود (جمع > فروش‌رفته)
	if _, err := svc.Return(ctx, sales.ReturnRequest{
		SaleID:        sale.SaleID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.ReturnItem{{SaleItemID: itemID, Quantity: 2, QualityStatus: "sellable"}},
	}); err == nil {
		t.Fatal("expected error when cumulative returns exceed sold quantity")
	}
}

// REVIEW-018: بستن دوره سند اختتامیه می‌زند، سود را به حساب سود انباشته
// منتقل می‌کند، تراز متوازن می‌ماند و گزارش سود و زیان دوره را دست‌نخورده
// نشان می‌دهد (اسناد اختتامیه عمداً از گزارش سود و زیان حذف می‌شوند).
func TestClosingZeroesProfitAndLoss(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV18", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 25000}},
		PaidTotal:     50000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	rep := reporting.New(db)
	before, err := rep.ProfitAndLoss(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot read pnl: %v", err)
	}
	if before.GrossProfit != 30000 {
		t.Fatalf("expected gross profit 30000 before closing, got %d", before.GrossProfit)
	}

	closeRes, err := closing.New(db).Close(ctx, testsupport.PeriodID, "بستن پایان دوره", "review-test")
	if err != nil {
		t.Fatalf("cannot close period: %v", err)
	}
	if closeRes.NetProfit != 30000 {
		t.Fatalf("expected closing net profit 30000, got %d", closeRes.NetProfit)
	}
	if closeRes.EntryID == "" {
		t.Fatal("closing entry must be posted")
	}

	// سود به حساب سود و زیان انباشته (۳۰۰۲) منتقل شده است
	var retained int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(credit), 0) - COALESCE(SUM(debit), 0)
	                         FROM journal_lines WHERE account_code = '3002'`).Scan(&retained); err != nil {
		t.Fatalf("cannot read retained earnings: %v", err)
	}
	if retained != 30000 {
		t.Fatalf("expected retained earnings 30000, got %d", retained)
	}

	// گزارش سود و زیان دوره پس از بستن هم نتیجه واقعی را نشان می‌دهد
	after, err := rep.ProfitAndLoss(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot read pnl after closing: %v", err)
	}
	if after.GrossProfit != 30000 {
		t.Fatalf("P&L must keep showing period result 30000 after closing, got %+v", after)
	}

	assertLedgerBalanced(t, rep)
}

// assertLedgerBalanced توازن دفتر کل را بررسی می‌کند.
func assertLedgerBalanced(t *testing.T, rep *reporting.Service) {
	t.Helper()
	rows, err := rep.TrialBalance(context.Background(), "9999-12-31")
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	var debit, credit int64
	for _, r := range rows {
		debit += r.Debit
		credit += r.Credit
	}
	if debit != credit {
		t.Fatalf("ledger unbalanced: debit %d vs credit %d", debit, credit)
	}
}

// REVIEW-019: بازه خالی در گزارش‌ها باید «کل زمان» باشد، نه صفر بی‌صدا.
func TestEmptyReportRangeMeansAllTime(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RV19", "کالا", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 20000}},
		PaidTotal:     20000,
	}); err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	rep := reporting.New(db)
	empty, err := rep.ProfitAndLoss(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot read pnl: %v", err)
	}
	explicit, err := rep.ProfitAndLoss(ctx, "0000-01-01", "9999-12-31")
	if err != nil {
		t.Fatalf("cannot read pnl: %v", err)
	}
	if empty.Revenue != explicit.Revenue || empty.Revenue != 20000 {
		t.Fatalf("empty range must equal all-time range: empty=%d explicit=%d", empty.Revenue, explicit.Revenue)
	}

	tb, err := rep.TrialBalance(ctx, "")
	if err != nil {
		t.Fatalf("cannot read trial balance: %v", err)
	}
	if len(tb) == 0 {
		t.Fatal("trial balance with empty asOf must not be empty")
	}

	daily, err := rep.DailySales(ctx, "", "")
	if err != nil {
		t.Fatalf("cannot read daily sales: %v", err)
	}
	if len(daily) == 0 {
		t.Fatal("daily sales with empty range must not be empty")
	}
}
