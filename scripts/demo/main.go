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
	"github.com/d3l4var/baaravar/internal/core/ids"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/sales"
)

const (
	dbPath        = "data/baravar.db"
	periodID      = "fp-demo-1405"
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

	if _, err := db.Exec(
		`INSERT OR IGNORE INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES (?, 'دوره نمایشی ۱۴۰۵', '2026-01-01', '2026-12-31', 'open', 1, ?)`,
		periodID, now); err != nil {
		fail("ایجاد دوره مالی", err)
	}

	productID := ids.New("prd")
	if _, err := db.Exec(
		`INSERT INTO products (id, sku, name, base_unit_id, cost_method, min_stock, is_active, is_service, created_at, updated_at)
		 VALUES (?, 'SKU-DEMO-1', 'شکر بسته ۹۰۰ گرمی', 'unit-piece', 'moving_average', 5, 1, 0, ?, ?)`,
		productID, now, now); err != nil {
		fail("ایجاد کالا", err)
	}
	if _, err := db.Exec(
		`INSERT INTO product_units (id, product_id, unit_id, is_base, factor_numerator, factor_denominator, is_active, created_at)
		 VALUES (?, ?, 'unit-piece', 1, 1, 1, 1, ?)`, ids.New("pu"), productID, now); err != nil {
		fail("ایجاد واحد کالا", err)
	}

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
