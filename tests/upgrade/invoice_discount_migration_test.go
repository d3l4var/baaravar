package upgrade_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestMigration0051InvoiceDiscountDefaultsPreserveLegacyDrafts(t *testing.T) {
	fullDir := migrationsDir(t)
	names := migrationFiles(t, fullDir)
	if len(names) < 51 {
		t.Fatalf("expected migration 0051, found %d migration files", len(names))
	}
	legacyDir := copyMigrations(t, fullDir, names, 50)
	db, err := sqlite.NewConnector(filepath.Join(t.TempDir(), "legacy-50.db")).Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := sqlite.NewMigrator(db, legacyDir).Up(); err != nil {
		t.Fatalf("cannot create migration-50 database: %v", err)
	}

	now := time.Now().UTC().UnixMilli()
	if _, err := db.Exec(
		`INSERT INTO fiscal_periods (id, name, start_date, end_date, status, is_current, created_at)
		 VALUES ('fp-invoice-discount', 'دوره تست', '2026-01-01', '2026-12-31', 'open', 1, ?)`,
		now,
	); err != nil {
		t.Fatalf("cannot seed fiscal period: %v", err)
	}
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده قدیمی")
	productID := testsupport.CreateProduct(t, db, "SKU-OLD-INV", "کالای قدیمی", costing.MethodMovingAverage)
	var unitID string
	if err := db.QueryRow(
		`SELECT id FROM product_units WHERE product_id = ? AND is_base = 1`, productID,
	).Scan(&unitID); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(
		`INSERT INTO sales
		 (id, document_no, customer_id, financial_date, fiscal_period_id, subtotal, discount_total,
		  tax_total, total, paid_total, due_total, document_status, payment_status, revenue_status,
		  created_at, updated_at)
		 VALUES ('sale-old-inv', 'S-OLD', NULL, '2026-06-01', 'fp-invoice-discount',
		         1000, 100, 123, 1023, 0, 1023, 'draft', 'unpaid', 'pending', ?, ?)`,
		now, now,
	); err != nil {
		t.Fatalf("cannot seed legacy sale: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO sale_items
		 (id, sale_id, line_order, product_id, product_unit_id, product_name_snapshot,
		  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
		  line_discount, line_tax, line_total, cost_status, returned_quantity, created_at)
		 VALUES ('sale-item-old-inv', 'sale-old-inv', 1, ?, ?, 'کالای قدیمی', 'SKU-OLD-INV',
		         'عدد', 1, 1, 1000, 100, 123, 1023, 'pending', 0, ?)`,
		productID, unitID, now,
	); err != nil {
		t.Fatalf("cannot seed legacy sale item: %v", err)
	}

	if _, err := db.Exec(
		`INSERT INTO purchases
		 (id, document_no, supplier_id, financial_date, receipt_date, fiscal_period_id,
		  subtotal, discount_total, tax_deductible, tax_nondeductible, landed_cost_total,
		  total, paid_total, due_total, invoice_status, receipt_status, payment_status,
		  created_at, updated_at)
		 VALUES ('purchase-old-inv', 'P-OLD', ?, '2026-06-01', NULL, 'fp-invoice-discount',
		         1000, 100, 123, 0, 0, 1023, 0, 1023, 'draft', 'pending', 'unpaid', ?, ?)`,
		supplierID, now, now,
	); err != nil {
		t.Fatalf("cannot seed legacy purchase: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO purchase_items
		 (id, purchase_id, line_order, product_id, product_unit_id, product_name_snapshot,
		  product_sku_snapshot, unit_name_snapshot, quantity, quantity_base, unit_price,
		  line_discount, line_tax, line_total, landed_cost_allocated, received_quantity,
		  returned_quantity, created_at)
		 VALUES ('purchase-item-old-inv', 'purchase-old-inv', 1, ?, ?, 'کالای قدیمی',
		         'SKU-OLD-INV', 'عدد', 1, 1, 1000, 100, 123, 1023, 0, 0, 0, ?)`,
		productID, unitID, now,
	); err != nil {
		t.Fatalf("cannot seed legacy purchase item: %v", err)
	}

	if _, err := db.Exec(
		`INSERT INTO business_events
		 (id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		  fiscal_period_id, idempotency_key, content_hash, status, created_at)
		 VALUES ('ev-sale-return-old', 'sale.reversed', 'sale-return-old', 'sale', ?,
		         '2026-06-02', 'fp-invoice-discount', 'idem-sale-return-old',
		         'hash-sale-return-old', 'posted', ?)`,
		now, now,
	); err != nil {
		t.Fatalf("cannot seed legacy sale return event: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO business_events
		 (id, event_type, source_document_id, source_document_type, occurred_at, financial_date,
		  fiscal_period_id, idempotency_key, content_hash, status, created_at)
		 VALUES ('ev-purchase-return-old', 'purchase.returned', 'purchase-return-old', 'purchase',
		         ?, '2026-06-02', 'fp-invoice-discount', 'idem-purchase-return-old',
		         'hash-purchase-return-old', 'posted', ?)`,
		now, now,
	); err != nil {
		t.Fatalf("cannot seed legacy purchase return event: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO sales_returns
		 (id, business_event_id, original_sale_id, document_no, financial_date, fiscal_period_id,
		  return_total, document_status, created_at)
		 VALUES ('sale-return-old', 'ev-sale-return-old', 'sale-old-inv', 'SR-OLD',
		         '2026-06-02', 'fp-invoice-discount', 1023, 'posted', ?)`,
		now,
	); err != nil {
		t.Fatalf("cannot seed legacy sale return: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO sales_return_items
		 (id, sales_return_id, original_sale_item_id, product_id, return_quantity, return_amount,
		  quality_status, destination_location_id, recovered_cost, created_at)
		 VALUES ('sale-return-item-old', 'sale-return-old', 'sale-item-old-inv', ?, 1, 1023,
		         'sellable', 'loc-main', 800, ?)`,
		productID, now,
	); err != nil {
		t.Fatalf("cannot seed legacy sale return item: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO purchase_returns
		 (id, business_event_id, original_purchase_id, document_no, financial_date, fiscal_period_id,
		  return_total, document_status, created_at)
		 VALUES ('purchase-return-old', 'ev-purchase-return-old', 'purchase-old-inv', 'PR-OLD',
		         '2026-06-02', 'fp-invoice-discount', 1023, 'posted', ?)`,
		now,
	); err != nil {
		t.Fatalf("cannot seed legacy purchase return: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO purchase_return_items
		 (id, purchase_return_id, original_purchase_item_id, product_id, return_quantity, return_amount, created_at)
		 VALUES ('purchase-return-item-old', 'purchase-return-old', 'purchase-item-old-inv', ?, 1, 1023, ?)`,
		productID, now,
	); err != nil {
		t.Fatalf("cannot seed legacy purchase return item: %v", err)
	}

	if err := sqlite.NewMigrator(db, fullDir).Up(); err != nil {
		t.Fatalf("migration 0051 failed: %v", err)
	}

	var saleInvoiceDiscount, saleDiscount, saleTax, saleAllocated, saleTaxInput, saleTaxRate int64
	if err := db.QueryRow(
		`SELECT s.invoice_discount_total, s.discount_total, si.line_tax,
		        si.invoice_discount_allocated, si.tax_input, si.tax_rate_bp
		   FROM sales s JOIN sale_items si ON si.sale_id = s.id
		  WHERE s.id = 'sale-old-inv'`,
	).Scan(&saleInvoiceDiscount, &saleDiscount, &saleTax, &saleAllocated, &saleTaxInput, &saleTaxRate); err != nil {
		t.Fatal(err)
	}
	if saleInvoiceDiscount != 0 || saleDiscount != 100 || saleTax != 123 ||
		saleAllocated != 0 || saleTaxInput != 123 || saleTaxRate != 0 {
		t.Fatalf("legacy sale changed or migration defaults wrong: invoice=%d discount=%d tax=%d allocated=%d tax_input=%d tax_rate=%d",
			saleInvoiceDiscount, saleDiscount, saleTax, saleAllocated, saleTaxInput, saleTaxRate)
	}

	var purchaseInvoiceDiscount, purchaseDiscount, purchaseTax, purchaseAllocated, purchaseTaxInput, purchaseTaxRate int64
	if err := db.QueryRow(
		`SELECT p.invoice_discount_total, p.discount_total, pi.line_tax,
		        pi.invoice_discount_allocated, pi.tax_input, pi.tax_rate_bp
		   FROM purchases p JOIN purchase_items pi ON pi.purchase_id = p.id
		  WHERE p.id = 'purchase-old-inv'`,
	).Scan(&purchaseInvoiceDiscount, &purchaseDiscount, &purchaseTax, &purchaseAllocated, &purchaseTaxInput, &purchaseTaxRate); err != nil {
		t.Fatal(err)
	}
	if purchaseInvoiceDiscount != 0 || purchaseDiscount != 100 || purchaseTax != 123 ||
		purchaseAllocated != 0 || purchaseTaxInput != 123 || purchaseTaxRate != 0 {
		t.Fatalf("legacy purchase changed or migration defaults wrong: invoice=%d discount=%d tax=%d allocated=%d tax_input=%d tax_rate=%d",
			purchaseInvoiceDiscount, purchaseDiscount, purchaseTax, purchaseAllocated, purchaseTaxInput, purchaseTaxRate)
	}

	var saleReturnTax, purchaseReturnTax int64
	if err := db.QueryRow(
		`SELECT return_tax FROM sales_return_items WHERE id = 'sale-return-item-old'`,
	).Scan(&saleReturnTax); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(
		`SELECT return_tax FROM purchase_return_items WHERE id = 'purchase-return-item-old'`,
	).Scan(&purchaseReturnTax); err != nil {
		t.Fatal(err)
	}
	if saleReturnTax != 123 || purchaseReturnTax != 123 {
		t.Fatalf("legacy return tax backfill = sales:%d purchases:%d, want 123/123",
			saleReturnTax, purchaseReturnTax)
	}
}
