package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-100: پرداخت بیش از مبلغ فاکتور، بدهی قبلی مشتری را تسویه می‌کند
// (مازاد به قدیمی‌ترین مطالبه تخصیص می‌یابد) و بدون مشتری رد می‌شود.
func TestSaleSettlesPriorDebt(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customer := testsupport.CreateCustomer(t, db, "مشتری بدهکار")

	productID := testsupport.CreateProduct(t, db, "SKU-DEBT-1", "کالای نسیه", "moving_average")
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		ProductID: productID, Kind: stockadj.KindOpening,
		Quantity: 20, UnitCost: 10000, Reason: "موجودی اولیه",
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot seed stock: %v", err)
	}

	salesSvc := sales.New(db)

	// فروش نسیه اول: ۱۰۰٬۰۰۰ بدهی
	first, err := salesSvc.Post(ctx, sales.SaleRequest{
		CustomerID:    customer,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 10, UnitPrice: 10000}},
		PaidTotal:     0,
	})
	if err != nil {
		t.Fatalf("cannot post credit sale: %v", err)
	}
	if first.Due != 100000 {
		t.Fatalf("first sale due must be 100000, got %d", first.Due)
	}

	// فروش دوم نقدی ۵۰٬۰۰۰ با دریافت ۱۵۰٬۰۰۰ → ۱۰۰٬۰۰۰ تسویه بدهی قبلی
	second, err := salesSvc.Post(ctx, sales.SaleRequest{
		CustomerID:    customer,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 5, UnitPrice: 10000}},
		PaidTotal:     150000,
	})
	if err != nil {
		t.Fatalf("cannot post sale with prior-debt settlement: %v", err)
	}
	if second.Total != 50000 {
		t.Fatalf("second sale total must be 50000, got %d", second.Total)
	}
	if second.Due != 0 {
		t.Fatalf("second sale due must be 0, got %d", second.Due)
	}

	// مطالبه اول باید تسویه شده باشد
	var balance int64
	var status string
	if err := db.QueryRow(
		`SELECT balance, status FROM receivables WHERE source_document_id = ?`, first.SaleID).
		Scan(&balance, &status); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	if balance != 0 || status != "settled" {
		t.Fatalf("prior receivable must be settled, got balance=%d status=%s", balance, status)
	}

	// ۱۲۰۱ خالص باید صفر باشد (فقط تسویه، بدون بدهی جدید)
	var receivableNet int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1201' AND je.status='posted'`).Scan(&receivableNet); err != nil {
		t.Fatalf("cannot read 1201: %v", err)
	}
	if receivableNet != 0 {
		t.Fatalf("receivable account must be zero after settlement, got %d", receivableNet)
	}

	// صندوق باید کل ۱۵۰٬۰۰۰ را نشان دهد
	var cash int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1101' AND je.status='posted'`).Scan(&cash); err != nil {
		t.Fatalf("cannot read cash: %v", err)
	}
	if cash != 150000 {
		t.Fatalf("cash must be 150000, got %d", cash)
	}

	// پرداخت بیش از مبلغ بدون مشتری رد می‌شود
	if _, err := salesSvc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 1, UnitPrice: 10000}},
		PaidTotal:     20000,
	}); err == nil {
		t.Fatal("overpayment without customer must be rejected")
	}
}

// REVIEW-101: مازاد دریافتی بیشتر از مجموع بدهی، به پیش‌دریافت مشتری می‌رود
// و صندوق کل مبلغ را نگه می‌دارد.
func TestSaleOverpaymentBecomesPrepayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customer := testsupport.CreateCustomer(t, db, "مشتری پیش‌پرداخت")
	productID := testsupport.CreateProduct(t, db, "SKU-DEBT-2", "کالای دوم", "moving_average")
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		ProductID: productID, Kind: stockadj.KindOpening,
		Quantity: 10, UnitCost: 5000, Reason: "موجودی اولیه",
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot seed stock: %v", err)
	}

	svc := sales.New(db)
	// بدون بدهی قبلی: فروش ۱۰٬۰۰۰ با دریافت ۳۰٬۰۰۰
	if _, err := svc.Post(ctx, sales.SaleRequest{
		CustomerID:    customer,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 5000}},
		PaidTotal:     30000,
	}); err != nil {
		t.Fatalf("cannot post overpaid sale: %v", err)
	}

	var cash int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='1101' AND je.status='posted'`).Scan(&cash); err != nil {
		t.Fatalf("cannot read cash: %v", err)
	}
	if cash != 30000 {
		t.Fatalf("cash must keep the full 30000, got %d", cash)
	}
	// ۲۳۰۰ (بستانکاری مشتری) باید ۲۰٬۰۰۰ بستانکار باشد
	var credit int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(jl.debit),0)-COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id=jl.journal_entry_id
		  WHERE jl.account_code='2300' AND je.status='posted'`).Scan(&credit); err != nil {
		t.Fatalf("cannot read 2300: %v", err)
	}
	if credit != -20000 {
		t.Fatalf("customer credit must be -20000, got %d", credit)
	}
}
