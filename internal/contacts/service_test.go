package contacts_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/contacts"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestListFiltersByRole(t *testing.T) {
	db := testsupport.OpenDB(t)
	customerID := testsupport.CreateCustomer(t, db, "مشتری الف")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده ب")

	svc := contacts.New(db)
	customers, err := svc.List(context.Background(), "customer")
	if err != nil {
		t.Fatalf("cannot list customers: %v", err)
	}
	if len(customers) != 1 || customers[0].ID != customerID {
		t.Fatalf("expected only the customer, got %+v", customers)
	}
	if len(customers[0].Roles) != 1 || customers[0].Roles[0] != "customer" {
		t.Fatalf("expected customer role, got %+v", customers[0].Roles)
	}

	suppliers, err := svc.List(context.Background(), "supplier")
	if err != nil {
		t.Fatalf("cannot list suppliers: %v", err)
	}
	if len(suppliers) != 1 || suppliers[0].ID != supplierID {
		t.Fatalf("expected only the supplier, got %+v", suppliers)
	}

	all, err := svc.List(context.Background(), "")
	if err != nil {
		t.Fatalf("cannot list all: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 contacts, got %d", len(all))
	}
}

func TestBalanceReflectsReceivableAndPayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-CT1", "کالا", costing.MethodMovingAverage)
	customerID := testsupport.CreateCustomer(t, db, "مشتری")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده")

	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 50000}},
	}); err != nil {
		t.Fatalf("cannot purchase: %v", err)
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: testsupport.FinancialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
	})
	if err != nil {
		t.Fatalf("cannot sell: %v", err)
	}

	svc := contacts.New(db)
	bal, err := svc.GetBalance(ctx, customerID)
	if err != nil {
		t.Fatalf("cannot read balance: %v", err)
	}
	if bal.Receivable != 200000 || bal.Net != 200000 || !bal.HasFinancial {
		t.Fatalf("unexpected balance after credit sale: %+v", bal)
	}

	var receivableID string
	if err := db.QueryRow(`SELECT id FROM receivables WHERE source_document_id = ?`, sale.SaleID).Scan(&receivableID); err != nil {
		t.Fatalf("cannot read receivable: %v", err)
	}
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main", ContactID: customerID, Amount: 80000,
		FinancialDate: testsupport.FinancialDate,
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 80000}},
	}); err != nil {
		t.Fatalf("cannot receive: %v", err)
	}

	bal, err = svc.GetBalance(ctx, customerID)
	if err != nil {
		t.Fatalf("cannot read balance: %v", err)
	}
	if bal.Receivable != 120000 {
		t.Fatalf("expected remaining receivable 120000, got %d", bal.Receivable)
	}

	// تأمین‌کننده: خرید نسیه → بدهی
	supplierBal, err := svc.GetBalance(ctx, supplierID)
	if err != nil {
		t.Fatalf("cannot read supplier balance: %v", err)
	}
	if supplierBal.Payable != 500000 || supplierBal.Net != -500000 {
		t.Fatalf("unexpected supplier balance: %+v", supplierBal)
	}
}


func TestBalanceRecognizesCustomerCreditAndSupplierPrepayment(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	customerID := testsupport.CreateCustomer(t, db, "مشتری پیش‌پرداخت")
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده پیش‌پرداخت")

	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     customerID,
		Amount:        250000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot record customer prepayment: %v", err)
	}
	if _, err := cash.New(db).Pay(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     supplierID,
		Amount:        175000,
		FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot record supplier prepayment: %v", err)
	}

	svc := contacts.New(db)
	customer, err := svc.GetBalance(ctx, customerID)
	if err != nil {
		t.Fatalf("cannot read customer balance: %v", err)
	}
	if customer.Credit != 250000 || customer.Net != 250000 || !customer.HasFinancial {
		t.Fatalf("customer credit must count as financial history: %+v", customer)
	}
	supplier, err := svc.GetBalance(ctx, supplierID)
	if err != nil {
		t.Fatalf("cannot read supplier balance: %v", err)
	}
	if supplier.Prepaid != 175000 || supplier.Net != -175000 || !supplier.HasFinancial {
		t.Fatalf("supplier prepayment must count as financial history: %+v", supplier)
	}
}
