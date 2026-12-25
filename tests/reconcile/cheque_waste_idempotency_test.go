package reconcile_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func glNetOf(t *testing.T, db *sql.DB, code string) int64 {
	t.Helper()
	var v int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = ? AND je.status = 'posted'`, code).Scan(&v); err != nil {
		t.Fatalf("read GL %s: %v", code, err)
	}
	return v
}

// R16: چرخهٔ کامل چک دریافتی — ثبت و تخصیص به قدیمی‌ترین مطالبه، وصول به
// حساب بانکی، و برگشت با بازگرداندن مطالبه و پیش‌دریافت.
func TestScenarioR16ReceivedChequeLifecycle(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R16", "کالای R16", method)
			customerID := testsupport.CreateCustomer(t, db, "مشتری R16")
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R16")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 6, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			firstSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 3, UnitPrice: 2000}},
			})
			if err != nil {
				t.Fatalf("credit sale: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			// چک دقیقاً به اندازهٔ مطالبه: تخصیص کامل، بدون پیش‌دریافت
			chq, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
				Direction: "received", ContactID: customerID, Amount: 6000,
				DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("create cheque: %v", err)
			}
			if chq.AllocatedAmount != 6000 || chq.UnallocatedAmount != 0 {
				t.Fatalf("cheque allocation = %d/%d, want 6000/0", chq.AllocatedAmount, chq.UnallocatedAmount)
			}
			var balance int64
			if err := db.QueryRow(`SELECT balance FROM receivables WHERE source_document_id = ?`, firstSale.SaleID).Scan(&balance); err != nil {
				t.Fatalf("read receivable: %v", err)
			}
			if balance != 0 {
				t.Fatalf("receivable after cheque allocation = %d, want 0", balance)
			}
			if got := glNetOf(t, db, "1201"); got != 0 {
				t.Fatalf("1201 after full allocation = %d, want 0", got)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := cheques.New(db).Collect(ctx, chq.ID, "bank-main"); err != nil {
				t.Fatalf("collect cheque: %v", err)
			}
			if got := balanceOfAccount(t, db, "bank-main"); got != 6000 {
				t.Fatalf("bank-main after collection = %d, want 6000", got)
			}
			if got := glNetOf(t, db, "1202"); got != 0 {
				t.Fatalf("1202 after collection = %d, want 0", got)
			}
			testsupport.AssertInvariants(t, db)

			// چک دوم با مازاد: مطالبه ۴۰۰۰ و پیش‌دریافت ۱۰۰۰؛ سپس برگشت
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items: []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2000}},
			}); err != nil {
				t.Fatalf("second credit sale: %v", err)
			}
			chq2, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
				Direction: "received", ContactID: customerID, Amount: 5000,
				DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("create second cheque: %v", err)
			}
			if chq2.AllocatedAmount != 4000 || chq2.UnallocatedAmount != 1000 {
				t.Fatalf("second cheque allocation = %d/%d, want 4000/1000", chq2.AllocatedAmount, chq2.UnallocatedAmount)
			}
			if got := glNetOf(t, db, "2300"); got != -1000 {
				t.Fatalf("customer prepayment 2300 = %d, want -1000 (credit)", got)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := cheques.New(db).Bounce(ctx, chq2.ID); err != nil {
				t.Fatalf("bounce cheque: %v", err)
			}
			if got := glNetOf(t, db, "1202"); got != 0 {
				t.Fatalf("1202 after bounce = %d, want 0", got)
			}
			if got := glNetOf(t, db, "2300"); got != 0 {
				t.Fatalf("2300 after bounce = %d, want 0", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R17: چرخهٔ کامل چک پرداختی — تخصیص به بدهی تأمین‌کننده، تسویه از بانک، و
// ثبت مازاد به‌عنوان پیش‌پرداخت نزد تأمین‌کننده.
func TestScenarioR17IssuedChequeLifecycle(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R17", "کالای R17", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R17")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			chq, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
				Direction: "paid", ContactID: supplierID, Amount: 4000,
				DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("create paid cheque: %v", err)
			}
			if chq.AllocatedAmount != 4000 || chq.UnallocatedAmount != 0 {
				t.Fatalf("paid cheque allocation = %d/%d, want 4000/0", chq.AllocatedAmount, chq.UnallocatedAmount)
			}
			if got := glNetOf(t, db, "2101"); got != 0 {
				t.Fatalf("supplier control 2101 after allocation = %d, want 0", got)
			}
			testsupport.AssertInvariants(t, db)

			if _, err := cheques.New(db).Settle(ctx, chq.ID, "bank-main"); err != nil {
				t.Fatalf("settle paid cheque: %v", err)
			}
			if got := balanceOfAccount(t, db, "bank-main"); got != -4000 {
				t.Fatalf("bank-main after settlement = %d, want -4000", got)
			}
			testsupport.AssertInvariants(t, db)

			// خرید دوم + چک با مازاد ۱۰۰۰ → پیش‌پرداخت نزد تأمین‌کننده (۱۴۰۱)
			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 2, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("second purchase: %v", err)
			}
			chq2, err := cheques.New(db).Create(ctx, cheques.CreateRequest{
				Direction: "paid", ContactID: supplierID, Amount: 3000,
				DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("create second paid cheque: %v", err)
			}
			if chq2.AllocatedAmount != 2000 || chq2.UnallocatedAmount != 1000 {
				t.Fatalf("second paid cheque allocation = %d/%d, want 2000/1000", chq2.AllocatedAmount, chq2.UnallocatedAmount)
			}
			if got := glNetOf(t, db, "1401"); got != 1000 {
				t.Fatalf("supplier prepayment 1401 = %d, want 1000 (debit)", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R20: ضایعات/خسارت — مقدار از محل درست خارج می‌شود، دارایی انبار به همان
// ارزش کاهش و به هزینهٔ ۵۴۰۱ منتقل می‌شود.
func TestScenarioR20DamageWriteOff(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R20", "کالای R20", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R20")

			if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items: []purchasing.Item{{ProductID: productID, Quantity: 5, UnitPrice: 1000}},
			}); err != nil {
				t.Fatalf("purchase: %v", err)
			}
			if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
				Kind: stockadj.KindDamage, ProductID: productID, Quantity: 2,
				FinancialDate: testsupport.FinancialDate, Reason: "ضایعات انبار",
			}); err != nil {
				t.Fatalf("damage adjustment: %v", err)
			}
			var stock int64
			if err := db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&stock); err != nil {
				t.Fatalf("read stock: %v", err)
			}
			if stock != 3 {
				t.Fatalf("stock after damage = %d, want 3", stock)
			}
			if got := glNetOf(t, db, "5401"); got != 2000 {
				t.Fatalf("damage expense 5401 = %d, want 2000", got)
			}
			if got := glNetOf(t, db, "1301"); got != 3000 {
				t.Fatalf("inventory 1301 after damage = %d, want 3000", got)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}

// R23: تکرار درخواست‌های فروش و خرید با همان کلید idempotency فقط یک اثر مالی
// و انباری می‌سازد (برگشت‌ها کلید idempotency ندارند؛ فقط فروش/خرید).
func TestScenarioR23IdempotentRetries(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R23", "کالای R23", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R23")
			customerID := testsupport.CreateCustomer(t, db, "مشتری R23")

			buyReq := purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items:          []purchasing.Item{{ProductID: productID, Quantity: 4, UnitPrice: 1000}},
				IdempotencyKey: "purchase.rec.r23",
			}
			first, err := purchasing.New(db).Post(ctx, buyReq)
			if err != nil {
				t.Fatalf("purchase: %v", err)
			}
			second, err := purchasing.New(db).Post(ctx, buyReq)
			if err != nil {
				t.Fatalf("purchase replay: %v", err)
			}
			if first.PurchaseID != second.PurchaseID {
				t.Fatalf("purchase replay returned new id %s (first %s)", second.PurchaseID, first.PurchaseID)
			}
			testsupport.AssertInvariants(t, db)

			sellReq := sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items:          []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2000}},
				IdempotencyKey: "sale.rec.r23",
			}
			firstSale, err := sales.New(db).Post(ctx, sellReq)
			if err != nil {
				t.Fatalf("sale: %v", err)
			}
			secondSale, err := sales.New(db).Post(ctx, sellReq)
			if err != nil {
				t.Fatalf("sale replay: %v", err)
			}
			if firstSale.SaleID != secondSale.SaleID {
				t.Fatalf("sale replay returned new id %s (first %s)", secondSale.SaleID, firstSale.SaleID)
			}
			var stock int64
			if err := db.QueryRow(`SELECT quantity_balance FROM stock_balances WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&stock); err != nil {
				t.Fatalf("read stock: %v", err)
			}
			if stock != 2 {
				t.Fatalf("stock after replayed sale = %d, want 2 (one effect only)", stock)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}
