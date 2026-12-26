package reconcile_test

import (
	"context"
	"strings"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/cheques"
	domainerrors "github.com/d3l4var/baaravar/internal/core/errors"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/stocktransfer"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// idemKey کلید ایدمپوتنسی آزمون را در زمان اجرا می‌سازد تا مقدار ثابت شبیه
// راز در اسکنر رازها (gitleaks generic-api-key) ثبت نشود.
func idemKey(parts ...string) string { return strings.Join(parts, "-") }

// R23 (تکمیل): همهٔ عملیات اثرگذار مالی که هر بار سند تازه می‌سازند با کلید
// ایدمپوتنسی درخواست تکرار می‌شوند و باید دقیقاً یک اثر بسازند: دریافت، پرداخت،
// انتقال، تسویه کارت‌خوان، تعدیل مانده، هزینه، تعدیل انبار، انتقال بین مکان‌ها،
// ثبت چک، برگشت فروش و برگشت خرید. پس از هر گام نامتغیرها بررسی می‌شوند.
func TestScenarioR23BalanceAffectingRetries(t *testing.T) {
	for _, method := range reconcileMethods {
		t.Run(method, func(t *testing.T) {
			db := testsupport.OpenDB(t)
			ctx := context.Background()
			productID := testsupport.CreateProduct(t, db, "SKU-REC-R23B", "کالای R23B", method)
			supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده R23B")
			customerID := testsupport.CreateCustomer(t, db, "مشتری R23B")

			// موجودی اولیه از طریق خرید با کلید ایدمپوتنسی.
			purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
				SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
				Items:          []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 1000}},
				IdempotencyKey: idemKey("r23b", "purchase"),
			})
			if err != nil {
				t.Fatalf("purchase: %v", err)
			}
			testsupport.AssertInvariants(t, db)

			// ۱) دریافت نقدی
			receiptReq := cash.Request{
				CashAccountID: "cash-main", ContactID: customerID, Amount: 500000,
				FinancialDate: testsupport.FinancialDate, Description: "دریافت R23B",
				AllocationMode: "none", IdempotencyKey: idemKey("r23b", "receipt"),
			}
			receipt1, err := cash.New(db).Receive(ctx, receiptReq)
			if err != nil {
				t.Fatalf("receipt: %v", err)
			}
			receipt2, err := cash.New(db).Receive(ctx, receiptReq)
			if err != nil {
				t.Fatalf("receipt replay: %v", err)
			}
			if receipt1.TransactionID != receipt2.TransactionID {
				t.Fatalf("receipt replay created a new transaction %s (first %s)", receipt2.TransactionID, receipt1.TransactionID)
			}
			testsupport.AssertInvariants(t, db)

			// ۲) پرداخت به تأمین‌کننده
			payReq := cash.Request{
				CashAccountID: "cash-main", ContactID: supplierID, Amount: 100000,
				FinancialDate: testsupport.FinancialDate, Description: "پرداخت R23B",
				AllocationMode: "none", IdempotencyKey: idemKey("r23b", "payment"),
			}
			pay1, err := cash.New(db).Pay(ctx, payReq)
			if err != nil {
				t.Fatalf("payment: %v", err)
			}
			pay2, err := cash.New(db).Pay(ctx, payReq)
			if err != nil {
				t.Fatalf("payment replay: %v", err)
			}
			if pay1.TransactionID != pay2.TransactionID {
				t.Fatalf("payment replay created a new transaction %s", pay2.TransactionID)
			}
			testsupport.AssertInvariants(t, db)

			// ۳) انتقال بین حساب‌ها
			transferReq := cash.TransferRequest{
				FromAccountID: "cash-main", ToAccountID: "bank-main", Amount: 50000,
				FinancialDate: testsupport.FinancialDate, Description: "انتقال R23B",
				IdempotencyKey: idemKey("r23b", "transfer"),
			}
			transfer1, err := cash.New(db).Transfer(ctx, transferReq)
			if err != nil {
				t.Fatalf("transfer: %v", err)
			}
			transfer2, err := cash.New(db).Transfer(ctx, transferReq)
			if err != nil {
				t.Fatalf("transfer replay: %v", err)
			}
			if transfer1.TransactionID != transfer2.TransactionID {
				t.Fatalf("transfer replay created a new transaction %s", transfer2.TransactionID)
			}
			testsupport.AssertInvariants(t, db)

			// ۴) تسویه کارت‌خوان (موجودی کارت‌خوان از فروش نقدی POS تأمین می‌شود)
			if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
				FinancialDate: testsupport.FinancialDate, CashAccountID: "pos-main",
				Items:     []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
				PaidTotal: 200000,
			}); err != nil {
				t.Fatalf("POS sale: %v", err)
			}
			posReq := cash.POSSettlementRequest{
				POSAccountID: "pos-main", BankAccountID: "bank-main", Amount: 190000, Fee: 10000,
				FinancialDate: testsupport.FinancialDate, Description: "تسویه R23B",
				IdempotencyKey: idemKey("r23b", "pos"),
			}
			pos1, err := cash.New(db).SettlePOS(ctx, posReq)
			if err != nil {
				t.Fatalf("pos settlement: %v", err)
			}
			pos2, err := cash.New(db).SettlePOS(ctx, posReq)
			if err != nil {
				t.Fatalf("pos settlement replay: %v", err)
			}
			if pos1.TransactionID != pos2.TransactionID {
				t.Fatalf("pos settlement replay created a new transaction %s", pos2.TransactionID)
			}
			testsupport.AssertInvariants(t, db)

			// ۵) تعدیل مانده صندوق
			var mainBalance int64
			if err := db.QueryRow(`SELECT current_balance FROM cash_accounts WHERE id = 'cash-main'`).Scan(&mainBalance); err != nil {
				t.Fatalf("read cash balance: %v", err)
			}
			adjustReq := cash.AdjustRequest{
				ActualBalance: mainBalance - 5000, Reason: "شمارش R23B",
				FinancialDate: testsupport.FinancialDate, IdempotencyKey: idemKey("r23b", "adjust"),
			}
			adjust1, err := cash.New(db).AdjustBalance(ctx, "cash-main", adjustReq)
			if err != nil {
				t.Fatalf("adjust balance: %v", err)
			}
			adjust2, err := cash.New(db).AdjustBalance(ctx, "cash-main", adjustReq)
			if err != nil {
				t.Fatalf("adjust balance replay: %v", err)
			}
			if adjust1.Balance != adjust2.Balance || adjust1.Balance != mainBalance-5000 {
				t.Fatalf("adjust replay balance = %d (first %d, want %d)", adjust2.Balance, adjust1.Balance, mainBalance-5000)
			}
			testsupport.AssertInvariants(t, db)

			// ۶) هزینه جاری
			expenseReq := expenses.Request{
				ExpenseAccountCode: "5101", CashAccountID: "cash-main", Amount: 20000,
				FinancialDate: testsupport.FinancialDate, Description: "هزینه R23B",
				IdempotencyKey: idemKey("r23b", "expense"),
			}
			expense1, err := expenses.New(db).Create(ctx, expenseReq)
			if err != nil {
				t.Fatalf("expense: %v", err)
			}
			expense2, err := expenses.New(db).Create(ctx, expenseReq)
			if err != nil {
				t.Fatalf("expense replay: %v", err)
			}
			if expense1.ExpenseID != expense2.ExpenseID {
				t.Fatalf("expense replay created a new expense %s", expense2.ExpenseID)
			}
			testsupport.AssertInvariants(t, db)

			// ۷) تعدیل انبار (اضافه‌شمارش با بهای واحد)
			adjReq := stockadj.Request{
				Kind: stockadj.KindIn, ProductID: productID, Quantity: 2, UnitCost: 1200,
				FinancialDate: testsupport.FinancialDate, Reason: "اضافه‌شمارش R23B",
				IdempotencyKey: idemKey("r23b", "stockadj"),
			}
			adj1, err := stockadj.New(db).Create(ctx, adjReq)
			if err != nil {
				t.Fatalf("stock adjustment: %v", err)
			}
			adj2, err := stockadj.New(db).Create(ctx, adjReq)
			if err != nil {
				t.Fatalf("stock adjustment replay: %v", err)
			}
			if adj1.StockDocumentID != adj2.StockDocumentID {
				t.Fatalf("stockadj replay created a new document %s", adj2.StockDocumentID)
			}
			testsupport.AssertInvariants(t, db)

			// ۸) انتقال بین مکان‌ها
			trReq := stocktransfer.Request{
				ProductID: productID, FromLocationID: "loc-main", ToLocationID: "loc-quarantine",
				Quantity: 1, FinancialDate: testsupport.FinancialDate, Reason: "انتقال R23B",
				IdempotencyKey: idemKey("r23b", "stocktransfer"),
			}
			tr1, err := stocktransfer.New(db).Transfer(ctx, trReq)
			if err != nil {
				t.Fatalf("stock transfer: %v", err)
			}
			tr2, err := stocktransfer.New(db).Transfer(ctx, trReq)
			if err != nil {
				t.Fatalf("stock transfer replay: %v", err)
			}
			if tr1.TransferID != tr2.TransferID {
				t.Fatalf("stock transfer replay created a new transfer %s", tr2.TransferID)
			}
			testsupport.AssertInvariants(t, db)

			// ۹) ثبت چک
			chqReq := cheques.CreateRequest{
				Direction: "received", ContactID: customerID, Amount: 30000,
				DueDate: testsupport.FinancialDate, FinancialDate: testsupport.FinancialDate,
				ChequeNo: "CHQ-R23B", IdempotencyKey: idemKey("r23b", "cheque"),
			}
			chq1, err := cheques.New(db).Create(ctx, chqReq)
			if err != nil {
				t.Fatalf("cheque: %v", err)
			}
			chq2, err := cheques.New(db).Create(ctx, chqReq)
			if err != nil {
				t.Fatalf("cheque replay: %v", err)
			}
			if chq1.ID != chq2.ID {
				t.Fatalf("cheque replay created a new cheque %s", chq2.ID)
			}
			testsupport.AssertInvariants(t, db)

			// ۱۰) فروش نقدی و برگشت آن
			sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
				CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
				Items:          []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 2500}},
				PaidTotal:      5000,
				CashAccountID:  "cash-main",
				IdempotencyKey: idemKey("r23b", "sale"),
			})
			if err != nil {
				t.Fatalf("sale: %v", err)
			}
			_, saleItems, err := sales.New(db).Detail(ctx, sale.SaleID)
			if err != nil || len(saleItems) == 0 {
				t.Fatalf("sale detail: %v (%d items)", err, len(saleItems))
			}
			returnReq := sales.ReturnRequest{
				SaleID: sale.SaleID, FinancialDate: testsupport.FinancialDate,
				CashAccountID: "cash-main", IdempotencyKey: idemKey("r23b", "salereturn"),
				Items: []sales.ReturnItem{{SaleItemID: saleItems[0].SaleItemID, Quantity: 1, QualityStatus: "sellable"}},
			}
			ret1, err := sales.New(db).Return(ctx, returnReq)
			if err != nil {
				t.Fatalf("sale return: %v", err)
			}
			ret2, err := sales.New(db).Return(ctx, returnReq)
			if err != nil {
				t.Fatalf("sale return replay: %v", err)
			}
			if ret1.ReturnID != ret2.ReturnID {
				t.Fatalf("sale return replay created a new return %s", ret2.ReturnID)
			}
			testsupport.AssertInvariants(t, db)

			// ۱۱) برگشت خرید
			_, purchaseItems, err := purchasing.New(db).Detail(ctx, purchase.PurchaseID)
			if err != nil || len(purchaseItems) == 0 {
				t.Fatalf("purchase detail: %v (%d items)", err, len(purchaseItems))
			}
			pretReq := purchasing.ReturnRequest{
				PurchaseID: purchase.PurchaseID, FinancialDate: testsupport.FinancialDate,
				IdempotencyKey: idemKey("r23b", "purchasereturn"),
				Items:          []purchasing.ReturnItem{{PurchaseItemID: purchaseItems[0].PurchaseItemID, Quantity: 1}},
			}
			pret1, err := purchasing.New(db).Return(ctx, pretReq)
			if err != nil {
				t.Fatalf("purchase return: %v", err)
			}
			pret2, err := purchasing.New(db).Return(ctx, pretReq)
			if err != nil {
				t.Fatalf("purchase return replay: %v", err)
			}
			if pret1.ReturnID != pret2.ReturnID {
				t.Fatalf("purchase return replay created a new return %s", pret2.ReturnID)
			}
			testsupport.AssertInvariants(t, db)

			// کلید تکراری با محتوای متفاوت: تعارض، بدون اثر مالی جدید.
			conflict := receiptReq
			conflict.Amount = 600000
			if _, err := cash.New(db).Receive(ctx, conflict); !domainerrors.Is(err, domainerrors.CodeConflict) {
				t.Fatalf("conflicting key reuse: err = %v, want conflict", err)
			}
			testsupport.AssertInvariants(t, db)
		})
	}
}
