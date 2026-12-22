package sales_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestSaleInvoiceDiscountAllocationAndTaxReconciliation(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	for _, kv := range [][2]string{{"enabled", "1"}, {"rate_bp", "900"}} {
		if _, err := db.Exec(
			`INSERT INTO settings (id, category, key, value, created_at, updated_at)
			 VALUES (?, 'tax', ?, ?, 1, 1)
			 ON CONFLICT(category, key) DO UPDATE SET value = excluded.value`,
			"invoice-tax-"+kv[0], kv[0], kv[1],
		); err != nil {
			t.Fatalf("cannot configure tax: %v", err)
		}
	}
	products := []string{
		testsupport.CreateProduct(t, db, "SKU-INV-D1", "کالای یک", costing.MethodMovingAverage),
		testsupport.CreateProduct(t, db, "SKU-INV-D2", "کالای دو", costing.MethodMovingAverage),
		testsupport.CreateProduct(t, db, "SKU-INV-D3", "کالای سه", costing.MethodMovingAverage),
	}
	for i, productID := range products {
		seedStock(t, db, productID, 2, 80000, "INV-DISC-SEED-"+string(rune('1'+i)))
	}

	svc := sales.New(db)
	res, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate:        testsupport.FinancialDate,
		InvoiceDiscountTotal: 100,
		Items: []sales.Item{
			{ProductID: products[0], Quantity: 1, UnitPrice: 100000},
			{ProductID: products[1], Quantity: 1, UnitPrice: 100000},
			{ProductID: products[2], Quantity: 1, UnitPrice: 100000},
		},
		PaidTotal: 326890,
	})
	if err != nil {
		t.Fatalf("sale with invoice discount failed: %v", err)
	}
	if res.Total != 326890 {
		t.Fatalf("sale total = %d, want 326890", res.Total)
	}

	var invoiceDiscount, discountTotal int64
	if err := db.QueryRow(
		`SELECT invoice_discount_total, discount_total FROM sales WHERE id = ?`, res.SaleID,
	).Scan(&invoiceDiscount, &discountTotal); err != nil {
		t.Fatal(err)
	}
	if invoiceDiscount != 100 || discountTotal != 100 {
		t.Fatalf("header discounts = %d/%d, want 100/100", invoiceDiscount, discountTotal)
	}

	rows, err := db.Query(
		`SELECT invoice_discount_allocated, line_tax, line_total
		   FROM sale_items WHERE sale_id = ? ORDER BY line_order`, res.SaleID,
	)
	if err != nil {
		t.Fatal(err)
	}
	wantShares := []int64{33, 33, 34}
	var taxSum, lineTotalSum int64
	for i := range wantShares {
		var share, lineTax, lineTotal int64
		if !rows.Next() {
			rows.Close()
			t.Fatalf("missing sale item %d", i)
		}
		if err := rows.Scan(&share, &lineTax, &lineTotal); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if share != wantShares[i] {
			rows.Close()
			t.Fatalf("allocation[%d] = %d, want %d", i, share, wantShares[i])
		}
		taxSum += lineTax
		lineTotalSum += lineTotal
	}
	if rows.Next() {
		rows.Close()
		t.Fatal("unexpected extra sale item")
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if taxSum != 26990 || lineTotalSum != 326890 {
		t.Fatalf("tax/line total = %d/%d, want 26990/326890", taxSum, lineTotalSum)
	}

	if got := balanceOf(t, db, "4102"); got != 100 {
		t.Fatalf("invoice discount account 4102 = %d, want debit 100", got)
	}
	if got := balanceOf(t, db, "2200"); got != -26990 {
		t.Fatalf("output tax account 2200 = %d, want credit 26990", got)
	}
	if got := balanceOf(t, db, "1101"); got != 326890 {
		t.Fatalf("cash account 1101 = %d, want 326890", got)
	}
	if got := balanceOf(t, db, "1201"); got != 0 {
		t.Fatalf("receivables account 1201 = %d, want 0", got)
	}

	rep := reporting.New(db)
	byProduct, err := rep.SalesByProduct(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatal(err)
	}
	var reportRevenue, reportGross int64
	for _, line := range byProduct {
		reportRevenue += line.Revenue
		reportGross += line.GrossProfit
	}
	if reportRevenue != 299900 || reportGross != 59900 {
		t.Fatalf("product report revenue/gross = %d/%d, want 299900/59900", reportRevenue, reportGross)
	}
	pnl, err := rep.ProfitAndLoss(ctx, testsupport.OpenDate, testsupport.CloseDate)
	if err != nil {
		t.Fatal(err)
	}
	// در صورت سود و زیان، Revenue ناخالص است و تخفیف فروش در SalesDiscounts
	// جدا می‌آید؛ درآمد خالص قابل مقایسه با گزارش کالا NetRevenue است.
	if pnl.NetRevenue != reportRevenue || pnl.GrossProfit != reportGross {
		t.Fatalf("P&L net revenue/gross = %d/%d, product report = %d/%d (gross=%d discounts=%d)",
			pnl.NetRevenue, pnl.GrossProfit, reportRevenue, reportGross, pnl.Revenue, pnl.SalesDiscounts)
	}
}

func TestSaleInvoiceDiscountAdjustsExplicitTaxAndReturnsUseStoredTax(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	productID := testsupport.CreateProduct(t, db, "SKU-INV-EXPLICIT", "کالای مالیات صریح", costing.MethodMovingAverage)
	seedStock(t, db, productID, 10, 1000, "INV-EXPLICIT-SEED")
	svc := sales.New(db)
	res, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate:        testsupport.FinancialDate,
		InvoiceDiscountTotal: 3000,
		Items: []sales.Item{
			{ProductID: productID, Quantity: 3, UnitPrice: 100000, Tax: 10001},
		},
		PaidTotal: 306900,
	})
	if err != nil {
		t.Fatalf("explicit-tax sale failed: %v", err)
	}
	var lineNet, allocated, lineTax, lineTotal int64
	if err := db.QueryRow(
		`SELECT quantity*unit_price-line_discount, invoice_discount_allocated, line_tax, line_total
		   FROM sale_items WHERE sale_id = ?`, res.SaleID,
	).Scan(&lineNet, &allocated, &lineTax, &lineTotal); err != nil {
		t.Fatal(err)
	}
	if lineNet != 300000 || allocated != 3000 || lineTax != 9900 || lineTotal != 306900 {
		t.Fatalf("explicit-tax line = net:%d allocated:%d tax:%d total:%d",
			lineNet, allocated, lineTax, lineTotal)
	}

	var saleItemID string
	if err := db.QueryRow(
		`SELECT id FROM sale_items WHERE sale_id = ?`, res.SaleID,
	).Scan(&saleItemID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		_, err := svc.Return(ctx, sales.ReturnRequest{
			SaleID:         res.SaleID,
			FinancialDate:  testsupport.FinancialDate,
			IdempotencyKey: "invoice-discount-return-" + string(rune('a'+i)),
			Items: []sales.ReturnItem{
				{SaleItemID: saleItemID, Quantity: 1, QualityStatus: "sellable"},
			},
		})
		if err != nil {
			t.Fatalf("partial return %d failed: %v", i+1, err)
		}
	}
	var returnedTax, returnedAmount int64
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(return_tax), 0), COALESCE(SUM(return_amount), 0)
		   FROM sales_return_items WHERE original_sale_item_id = ?`, saleItemID,
	).Scan(&returnedTax, &returnedAmount); err != nil {
		t.Fatal(err)
	}
	if returnedTax != 9900 || returnedAmount != 306900 {
		t.Fatalf("partial returns reversed tax/amount %d/%d, want 9900/306900",
			returnedTax, returnedAmount)
	}

	zeroNet, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{
			{ProductID: productID, Quantity: 1, UnitPrice: 100000, LineDiscount: 100000, Tax: 77},
		},
		PaidTotal: 77,
	})
	if err != nil {
		t.Fatalf("zero-net explicit-tax sale failed: %v", err)
	}
	if err := db.QueryRow(
		`SELECT line_tax, line_total FROM sale_items WHERE sale_id = ?`, zeroNet.SaleID,
	).Scan(&lineTax, &lineTotal); err != nil {
		t.Fatal(err)
	}
	if lineTax != 77 || lineTotal != 77 {
		t.Fatalf("explicit tax with zero net and no invoice discount = %d/%d, want 77/77",
			lineTax, lineTotal)
	}

	withInvoiceDiscount, err := svc.Post(ctx, sales.SaleRequest{
		FinancialDate:        testsupport.FinancialDate,
		InvoiceDiscountTotal: 100,
		Items: []sales.Item{
			{ProductID: productID, Quantity: 1, UnitPrice: 100000, LineDiscount: 100000, Tax: 77},
			{ProductID: productID, Quantity: 1, UnitPrice: 100000},
		},
		PaidTotal: 99900,
	})
	if err != nil {
		t.Fatalf("discounted invoice with zero-net explicit-tax line failed: %v", err)
	}
	var zeroLineTax, zeroLineAllocation int64
	if err := db.QueryRow(
		`SELECT line_tax, invoice_discount_allocated FROM sale_items
			 WHERE sale_id = ? ORDER BY line_order LIMIT 1`, withInvoiceDiscount.SaleID,
	).Scan(&zeroLineTax, &zeroLineAllocation); err != nil {
		t.Fatal(err)
	}
	if zeroLineTax != 0 || zeroLineAllocation != 0 {
		t.Fatalf("zero-net line on discounted invoice tax/allocation = %d/%d, want 0/0",
			zeroLineTax, zeroLineAllocation)
	}
}
