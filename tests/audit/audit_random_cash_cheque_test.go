package audit_test

import (
	"context"
	"math/rand"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/expenses"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// AUDIT-017: fixed-seed randomized sequence over the cash / bank / cheque /
// expense subledgers on top of credit sales and purchases. After EVERY step
// all core invariants must hold (ledger balanced, stock value == 1301,
// receivables/payables/cheques == ledger accounts, cash projections == ledger,
// contact credit/prepayment == ledger, balance sheet balanced).
func TestRandomizedCashChequeSubledgerInvariants(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	productID := testsupport.CreateProduct(t, db, "SKU-AUD-CASH", "کالای نقدی", costing.MethodMovingAverage)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده نقدی")
	customerID := testsupport.CreateCustomer(t, db, "مشتری نقدی")
	cashSvc := cash.New(db)
	bank, err := cashSvc.CreateAccount(ctx, cash.AccountRequest{Name: "بانک آزمون", AccountType: "bank"})
	if err != nil {
		t.Fatalf("cannot create bank account: %v", err)
	}

	// Stock and an open receivable/payable to exercise allocations.
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 100, UnitPrice: 10000}},
	}); err != nil {
		t.Fatalf("seed purchase failed: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 20, UnitPrice: 20000}},
	}); err != nil {
		t.Fatalf("seed sale failed: %v", err)
	}

	type openCheque struct {
		id        string
		direction string
	}
	var openCheques []openCheque
	chequeSvc := cheques.New(db)
	expenseSvc := expenses.New(db)
	saleSvc := sales.New(db)

	rng := rand.New(rand.NewSource(20261221))
	for step := 0; step < 25; step++ {
		amount := int64(rng.Intn(20)+1) * 5000
		switch rng.Intn(8) {
		case 0: // customer receipt, allocated to an open receivable if any
			req := cash.Request{
				IdempotencyKey: "audit-cash-rcv-" + itoa(step),
				CashAccountID:  "cash-main",
				ContactID:      customerID,
				Amount:         amount,
				FinancialDate:  testsupport.FinancialDate,
				Description:    "دریافت آزمون",
			}
			var recvID string
			var balance int64
			err := db.QueryRow(`SELECT id, balance FROM receivables
				WHERE contact_id = ? AND status IN ('open','partial') ORDER BY created_at LIMIT 1`,
				customerID).Scan(&recvID, &balance)
			if err == nil && balance > 0 {
				alloc := amount
				if alloc > balance {
					alloc = balance
				}
				req.Allocations = []cash.Allocation{{ReceivableID: recvID, Amount: alloc}}
			}
			if _, err := cashSvc.Receive(ctx, req); err != nil {
				t.Fatalf("step %d receipt failed: %v", step, err)
			}
		case 1: // supplier payment from bank (overdraft allowed), allocated to an open payable
			req := cash.Request{
				IdempotencyKey: "audit-cash-pay-" + itoa(step),
				CashAccountID:  bank.ID,
				ContactID:      supplierID,
				Amount:         amount,
				FinancialDate:  testsupport.FinancialDate,
				Description:    "پرداخت آزمون",
			}
			var payID string
			var balance int64
			err := db.QueryRow(`SELECT id, balance FROM payables
				WHERE contact_id = ? AND status IN ('open','partial') ORDER BY created_at LIMIT 1`,
				supplierID).Scan(&payID, &balance)
			if err == nil && balance > 0 {
				alloc := amount
				if alloc > balance {
					alloc = balance
				}
				req.Allocations = []cash.Allocation{{PayableID: payID, Amount: alloc}}
			}
			if _, err := cashSvc.Pay(ctx, req); err != nil {
				t.Fatalf("step %d payment failed: %v", step, err)
			}
		case 2: // expense from bank account
			if _, err := expenseSvc.Create(ctx, expenses.Request{
				IdempotencyKey:     "audit-cash-exp-" + itoa(step),
				ExpenseAccountCode: "5101",
				CashAccountID:      bank.ID,
				Amount:             amount,
				FinancialDate:      testsupport.FinancialDate,
				Description:        "هزینه آزمون",
			}); err != nil {
				t.Fatalf("step %d expense failed: %v", step, err)
			}
		case 3: // new received cheque
			c, err := chequeSvc.Create(ctx, cheques.CreateRequest{
				IdempotencyKey: "audit-cash-chqr-" + itoa(step),
				Direction:      "received",
				ContactID:      customerID,
				Amount:         amount,
				DueDate:        "2026-07-15",
				FinancialDate:  testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("step %d received cheque failed: %v", step, err)
			}
			openCheques = append(openCheques, openCheque{id: c.ID, direction: "received"})
		case 4: // new paid cheque
			c, err := chequeSvc.Create(ctx, cheques.CreateRequest{
				IdempotencyKey: "audit-cash-chqp-" + itoa(step),
				Direction:      "paid",
				ContactID:      supplierID,
				Amount:         amount,
				DueDate:        "2026-07-16",
				FinancialDate:  testsupport.FinancialDate,
			})
			if err != nil {
				t.Fatalf("step %d paid cheque failed: %v", step, err)
			}
			openCheques = append(openCheques, openCheque{id: c.ID, direction: "paid"})
		case 5: // transition an open cheque
			if len(openCheques) == 0 {
				break
			}
			idx := rng.Intn(len(openCheques))
			chq := openCheques[idx]
			openCheques = append(openCheques[:idx], openCheques[idx+1:]...)
			key := "audit-cash-chqt-" + itoa(step)
			switch {
			case chq.direction == "received" && rng.Intn(2) == 0:
				if _, err := chequeSvc.CollectOn(ctx, chq.id, testsupport.FinancialDate, key); err != nil {
					t.Fatalf("step %d cheque collect failed: %v", step, err)
				}
			case chq.direction == "received":
				if _, err := chequeSvc.BounceOn(ctx, chq.id, testsupport.FinancialDate, key); err != nil {
					t.Fatalf("step %d cheque bounce failed: %v", step, err)
				}
			default:
				if _, err := chequeSvc.SettleOn(ctx, chq.id, testsupport.FinancialDate, key); err != nil {
					t.Fatalf("step %d cheque settle failed: %v", step, err)
				}
			}
		case 6: // small sale with invoice discount (cash or credit)
			qty := int64(rng.Intn(3) + 1)
			req := sales.SaleRequest{
				FinancialDate:        testsupport.FinancialDate,
				InvoiceDiscountTotal: int64(rng.Intn(3)) * 500,
				Items: []sales.Item{{
					ProductID: productID, Quantity: qty, UnitPrice: 25000,
				}},
			}
			if rng.Intn(2) == 0 {
				req.CustomerID = customerID
			} else {
				req.PaidTotal = qty*25000 - req.InvoiceDiscountTotal
			}
			if _, err := saleSvc.Post(ctx, req); err != nil {
				t.Fatalf("step %d sale failed: %v", step, err)
			}
		case 7: // stock adjustment in/out
			qty := int64(rng.Intn(3) + 1)
			kind := stockadj.KindIn
			if rng.Intn(2) == 0 {
				var stock int64
				if err := db.QueryRow(`SELECT COALESCE(quantity_balance, 0) FROM stock_balances
					WHERE product_id = ? AND stock_location_id = 'loc-main'`, productID).Scan(&stock); err != nil {
					t.Fatal(err)
				}
				if stock < qty {
					break
				}
				kind = stockadj.KindOut
			}
			if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
				IdempotencyKey: "audit-cash-adj-" + itoa(step),
				Kind:           kind,
				ProductID:      productID,
				Quantity:       qty,
				UnitCost:       12000,
				FinancialDate:  testsupport.FinancialDate,
				Reason:         "تعدیل آزمون",
			}); err != nil {
				t.Fatalf("step %d stock adjustment failed: %v", step, err)
			}
		}

		assertCoreInvariants(t, db)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
