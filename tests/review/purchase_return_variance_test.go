package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// برگشت خرید وقتی بهای خروج انبار (میانگین موزون) با نرخ فاکتور اختلاف دارد،
// باید اختلاف را صریح به ۶۰۰۱ «ارزش‌گذاری موقت» بزند تا سند متوازن بماند و
// ترازنامه/سود و زیان عدد واقعی را نشان دهند (یافتهٔ ۰۹ ممیزی).
func TestPurchaseReturnVarianceKeepsBooksBalanced(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-RET-VAR", "کالای اختلاف برگشت", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده اختلاف")

	for _, price := range []int64{2000, 1000} {
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID:    supplierID,
			FinancialDate: testsupport.FinancialDate,
			Items:         []purchasing.Item{{ProductID: productID, Quantity: 1, UnitPrice: price}},
		}); err != nil {
			t.Fatalf("seed purchase @ %d: %v", price, err)
		}
	}
	// میانگین موزون: (۲۰۰۰+۱۰۰۰)/۲ = ۱۵۰۰؛ برگشت قلم ۱۰۰۰ → ۵۰۰ زیان ارزش‌گذاری
	var targetPurchaseID, itemID string
	if err := db.QueryRowContext(ctx,
		`SELECT pi.purchase_id, pi.id FROM purchase_items pi
		   JOIN purchases p ON p.id = pi.purchase_id
		  WHERE pi.product_id = ? AND pi.unit_price = 1000`, productID).
		Scan(&targetPurchaseID, &itemID); err != nil {
		t.Fatalf("load target item: %v", err)
	}
	if _, err := purchasing.New(db).Return(ctx, purchasing.ReturnRequest{
		PurchaseID: targetPurchaseID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.ReturnItem{{PurchaseItemID: itemID, Quantity: 1}},
	}); err != nil {
		t.Fatalf("return target purchase item: %v", err)
	}

	net := func(code string) int64 {
		t.Helper()
		var v int64
		if err := db.QueryRowContext(ctx,
			`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
			   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
			  WHERE jl.account_code = ? AND je.status = 'posted'`, code).Scan(&v); err != nil {
			t.Fatalf("read account %s: %v", code, err)
		}
		return v
	}
	if got := net("6001"); got != 500 {
		t.Fatalf("valuation variance must be a 500 debit on 6001, got %d", got)
	}
	if got := net("1301"); got != 1500 {
		t.Fatalf("inventory after return must stay 1500, got %d", got)
	}
	if got := net("2101"); got != -2000 {
		t.Fatalf("payables after return must be credited 2000 (3000 purchase - 1000 invoice return), got %d", got)
	}

	stock, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("stock on hand: %v", err)
	}
	var stockValue int64
	for _, row := range stock {
		stockValue += row.Value
	}
	if stockValue != net("1301") {
		t.Fatalf("Σ StockValue (%d) must equal 1301 (%d)", stockValue, net("1301"))
	}

	bs, err := reporting.New(db).BalanceSheet(ctx, "")
	if err != nil {
		t.Fatalf("balance sheet: %v", err)
	}
	if !bs.Balanced {
		t.Fatalf("balance sheet must stay balanced after variance: %+v", bs)
	}
	pnl, err := reporting.New(db).ProfitAndLoss(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("pnl: %v", err)
	}
	if pnl.NetProfit != -500 {
		t.Fatalf("net profit must reflect the 500 valuation loss, got %d", pnl.NetProfit)
	}
}
