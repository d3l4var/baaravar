// دستور demo — داده نمونه برای آزمون دود (smoke) و نمایش گزارش‌ها
//
// اجرا: go run ./scripts/demo
// روی دیتابیس جاری (data/baravar.db) یک دوره مالی، کالا، تأمین‌کننده و
// چرخه خرید-فروش-خرید می‌سازد تا گزارش‌ها با اعداد واقعی بررسی شوند.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/fiscal"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
)

const (
	dbPath        = "data/baravar.db"
	financialDate = "2026-06-15"
)

func main() {
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		fail("اتصال به دیتابیس", err)
	}
	defer db.Close()

	ctx := context.Background()
	now := time.Now().UTC().UnixMilli()

	// دورهٔ مالی به‌صورت تاریخ‌پذیر تضمین می‌شود: سال شمسیِ همان تاریخِ اسناد
	// نمایشی. INSERT دستی با بازهٔ ثابت به مرز سال شمسی حساس بود — از
	// ۲۰۲۷-۰۱-۰۱ دورهٔ سال جاری (۱۴۰۵) توسط serve/migrate ساخته می‌شد و
	// جدول دوره‌ها دو ردیف می‌شد و آزمون مرورگریِ دوره مالی می‌شکست.
	if _, err := fiscal.EnsureYearPeriod(ctx, db, financialDate); err != nil {
		fail("ایجاد دوره مالی", err)
	}

	p, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU:       "SKU-DEMO-1",
		Name:      "شکر بسته ۹۰۰ گرمی",
		MinStock:  5,
		Barcodes:  []products.BarcodeInput{{Barcode: "6260102345674", Type: "ean13"}},
		SalePrice: 100000,
	})
	if err != nil {
		fail("ایجاد کالا", err)
	}
	productID := p.ID

	supplierID := ids.New("sup")
	if _, err := db.Exec(
		`INSERT INTO contacts (id, name, contact_type, is_active, created_at, updated_at)
		 VALUES (?, 'پخش مواد غذایی نمونه', 'organization', 1, ?, ?)`, supplierID, now, now); err != nil {
		fail("ایجاد تأمین‌کننده", err)
	}
	if _, err := db.Exec(
		`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
		 VALUES (?, ?, 'supplier', 1, ?)`, ids.New("cr"), supplierID, now); err != nil {
		fail("نقش تأمین‌کننده", err)
	}

	pur := purchasing.New(db)
	if _, err := pur.Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: financialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 10, UnitPrice: 80000}},
	}); err != nil {
		fail("خرید اول", err)
	}

	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		FinancialDate: financialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 12, UnitPrice: 100000}},
		PaidTotal:     1200000,
	})
	if err != nil {
		fail("فروش", err)
	}

	if _, err := pur.Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: financialDate,
		Items:         []purchasing.Item{{ProductID: productID, Quantity: 20, UnitPrice: 90000}},
	}); err != nil {
		fail("خرید دوم", err)
	}

	// مشتری نمونه + فروش نسیه + دریافت بخشی از طلب (برای نمایش طرف حساب‌ها)
	customerID := ids.New("cnt")
	if _, err := db.Exec(
		`INSERT INTO contacts (id, name, contact_type, is_active, created_at, updated_at)
		 VALUES (?, 'مشتری نمونه', 'individual', 1, ?, ?)`, customerID, now, now); err != nil {
		fail("ایجاد مشتری", err)
	}
	if _, err := db.Exec(
		`INSERT INTO contact_roles (id, contact_id, role_type, is_primary, assigned_at)
		 VALUES (?, ?, 'customer', 1, ?)`, ids.New("cr"), customerID, now); err != nil {
		fail("نقش مشتری", err)
	}

	creditSale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID:    customerID,
		FinancialDate: financialDate,
		Items:         []sales.Item{{ProductID: productID, Quantity: 2, UnitPrice: 100000}},
	})
	if err != nil {
		fail("فروش نسیه", err)
	}

	var receivableID string
	if err := db.QueryRow(`SELECT id FROM receivables WHERE source_document_id = ?`, creditSale.SaleID).
		Scan(&receivableID); err != nil {
		fail("خواندن مطالبه", err)
	}
	if _, err := cash.New(db).Receive(ctx, cash.Request{
		CashAccountID: "cash-main",
		ContactID:     customerID,
		Amount:        50000,
		FinancialDate: financialDate,
		Description:   "دریافت بخشی از طلب",
		Allocations:   []cash.Allocation{{ReceivableID: receivableID, Amount: 50000}},
	}); err != nil {
		fail("دریافت از مشتری", err)
	}

	// کالای دوم با دو واحد: پایه «گرم» و بسته ۹۰۰ گرمی (برای نمایش انتخاب واحد)
	bulk, err := products.New(db).Create(ctx, products.CreateRequest{
		SKU: "SKU-DEMO-2", Name: "شکر فله", BaseUnitID: "unit-gram",
		CostMethod: "moving_average", MinStock: 1000,
		Barcodes: []products.BarcodeInput{{Barcode: "6260102345681", Type: "ean13"}},
	})
	if err != nil {
		fail("ایجاد کالای فله", err)
	}
	pkgRowID, err := products.New(db).AddUnit(ctx, bulk.ID, "unit-piece", 900, 1, nil, nil)
	if err != nil {
		fail("افزودن واحد بسته", err)
	}
	if err := products.New(db).SetPrice(ctx, bulk.ID, pkgRowID, "sale", 150000, time.Now()); err != nil {
		fail("قیمت بسته", err)
	}
	// قیمت واحد پایه (گرم) هم لازم است تا اسکن بارکد پایه قیمت داشته باشد
	if err := products.New(db).SetPrice(ctx, bulk.ID, bulk.UnitRowID, "sale", 200, time.Now()); err != nil {
		fail("قیمت گرم", err)
	}
	if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID:    supplierID,
		FinancialDate: financialDate,
		Items:         []purchasing.Item{{ProductID: bulk.ID, Quantity: 5000, UnitPrice: 100}},
		PaidTotal:     500000,
	}); err != nil {
		fail("خرید کالای فله", err)
	}

	qty, value, err := costing.New(db).StockValue(ctx, productID)
	if err != nil {
		fail("محاسبه ارزش انبار", err)
	}
	fmt.Println("داده نمایشی ساخته شد:")
	fmt.Printf("  فروش %s — مبلغ %d ریال (بهای تمام‌شده %d ریال)\n", sale.DocumentNo, sale.Total, sale.Cost)
	fmt.Printf("  موجودی: %d عدد — ارزش: %d ریال\n", qty, value)
}

func fail(step string, err error) {
	fmt.Fprintf(os.Stderr, "خطا در %s: %v\n", step, err)
	os.Exit(1)
}
