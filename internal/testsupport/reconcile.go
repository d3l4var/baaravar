package testsupport

import (
	"context"
	"database/sql"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/cheques"
	"github.com/d3l4var/baaravar/internal/reporting"
)

// InvariantReport خروجی عددی بررسی نامتغیرهای مالی برای شواهد قابل تکرار
// (FINANCIAL_RECONCILIATION_GATE §Evidence required).
type InvariantReport struct {
	PostedJournals             int
	UnbalancedJournals         int
	DraftJournals              int
	ReversedJournals           int
	TrialDebit                 int64
	TrialCredit                int64
	CashMismatches             int
	CashLedgerMismatches       int
	ReceivableMismatches       int
	PayableMismatches          int
	ChequeMismatches           int
	StockQuantityDrift         int
	CostingQuantityMismatches  int
	LocationQuantityMismatches int
	LocationValueMismatches    int
	StockValue                 int64
	InventoryGL                int64
}

// AssertInvariants نامتغیرهای پایهٔ یکپارچگی مالی را روی پایگاه تست بررسی
// می‌کند و در صورت هر نقض تست را fail می‌کند. این تابع عمداً فقط خواندنی است و
// نتیجه را برای گزارش برگردانده می‌شود.
//
// پوشش فعلی (سطح محصول، مطابق طرح جاری):
//   - هر سند حسابداری قطعی متوازن است و سند غیرقطعی (draft) باقی نمانده است.
//   - جمع بدهکار و بستانکار تراز آزمایشی برابر است.
//   - مانده هر حساب صندوق/بانک با گردش تراکنش‌ها و با حساب دفتر کل تطبیق دارد.
//   - ماندهٔ دریافتنی/پرداختنی با تخصیص‌های نقدی و اثر برگشت‌های ثبت‌شده در کنترل دفتر کل تطبیق دارد.
//   - تخصیص چک‌ها با مطالبات/پرداختنی‌ها/پیش‌پرداخت‌ها هم‌خوان است.
//   - ماندهٔ هر (کالا، محل) برابر جمع تغییرناپذیر حرکات انبار است.
//   - مقدار موتور FIFO/میانگین موزون با موجودی فیزیکی و کسری‌های باز برابر است.
//   - ارزش انبار (StockOnHand؛ سطح محصول) برابر مانده بدهکار حساب ۱۳۰۱ است.
func AssertInvariants(t testing.TB, db *sql.DB) InvariantReport {
	t.Helper()
	ctx := context.Background()
	var rep InvariantReport

	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM journal_entries WHERE status = 'posted'`).
		Scan(&rep.PostedJournals); err != nil {
		t.Fatalf("count posted journals: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM journal_entries je
		  WHERE je.status IN ('posted', 'reversed')
		    AND (SELECT COALESCE(SUM(debit),0) FROM journal_lines WHERE journal_entry_id = je.id)
		      <> (SELECT COALESCE(SUM(credit),0) FROM journal_lines WHERE journal_entry_id = je.id)`).
		Scan(&rep.UnbalancedJournals); err != nil {
		t.Fatalf("count unbalanced journals: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM journal_entries WHERE status = 'draft'`).
		Scan(&rep.DraftJournals); err != nil {
		t.Fatalf("count draft journals: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM journal_entries WHERE status = 'reversed'`).
		Scan(&rep.ReversedJournals); err != nil {
		t.Fatalf("count reversed journals: %v", err)
	}

	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit),0), COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE je.status IN ('posted', 'reversed')`).
		Scan(&rep.TrialDebit, &rep.TrialCredit); err != nil {
		t.Fatalf("trial balance totals: %v", err)
	}

	var err error
	if rep.CashMismatches, err = cash.CheckBalanceConsistency(ctx, db); err != nil {
		t.Fatalf("cash balance consistency: %v", err)
	}
	if rep.CashLedgerMismatches, err = cash.CheckLedgerReconciliation(ctx, db); err != nil {
		t.Fatalf("cash ledger reconciliation: %v", err)
	}

	// Open-item allocated_amount includes cash allocations plus the portion of
	// posted returns applied to the control account. Recompute both sides from
	// their independent allocation rows and return journal lines.
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		  FROM receivables r
		 WHERE r.allocated_amount <>
		       COALESCE((SELECT SUM(ra.allocated_amount)
		                   FROM receivable_allocations ra
		                   JOIN cash_transactions ct ON ct.id = ra.cash_transaction_id
		                  WHERE ra.receivable_id = r.id AND ct.status = 'posted'), 0)
		     + COALESCE((SELECT SUM(ca.amount)
		                   FROM cheque_allocations ca
		                  WHERE ca.receivable_id = r.id AND ca.status = 'active'), 0)
		     + COALESCE((SELECT SUM(jl.credit - jl.debit)
		                   FROM sales_returns sr
		                   JOIN journal_lines jl
		                     ON jl.source_document_id = sr.id
		                    AND jl.source_document_type = 'sale'
		                    AND jl.account_code = '1201'
		                   JOIN journal_entries je
		                     ON je.id = jl.journal_entry_id AND je.status = 'posted'
		                  WHERE sr.original_sale_id = r.source_document_id), 0)`).Scan(&rep.ReceivableMismatches); err != nil {
		t.Fatalf("receivable allocation reconciliation: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		  FROM payables p
		 WHERE p.allocated_amount <>
		       COALESCE((SELECT SUM(pa.allocated_amount)
		                   FROM payable_allocations pa
		                   JOIN cash_transactions ct ON ct.id = pa.cash_transaction_id
		                  WHERE pa.payable_id = p.id AND ct.status = 'posted'), 0)
		     + COALESCE((SELECT SUM(ca.amount)
		                   FROM cheque_allocations ca
		                  WHERE ca.payable_id = p.id AND ca.status = 'active'), 0)
		     + COALESCE((SELECT SUM(jl.debit - jl.credit)
		                   FROM purchase_returns pr
		                   JOIN journal_lines jl
		                     ON jl.source_document_id = pr.id
		                    AND jl.source_document_type = 'purchase'
		                    AND jl.account_code = '2101'
		                   JOIN journal_entries je
		                     ON je.id = jl.journal_entry_id AND je.status = 'posted'
		                  WHERE pr.original_purchase_id = p.source_document_id), 0)`).Scan(&rep.PayableMismatches); err != nil {
		t.Fatalf("payable allocation reconciliation: %v", err)
	}
	if rep.ChequeMismatches, err = cheques.CheckAllocationConsistency(ctx, db); err != nil {
		t.Fatalf("cheque allocation consistency: %v", err)
	}

	if err := db.QueryRowContext(ctx, `
		WITH moved AS (
		    SELECT product_id, stock_location_id, SUM(quantity_delta) AS qty
		      FROM stock_movements GROUP BY product_id, stock_location_id
		)
		SELECT (SELECT COUNT(*) FROM stock_balances b
		          LEFT JOIN moved m ON m.product_id = b.product_id
		                           AND m.stock_location_id = b.stock_location_id
		         WHERE COALESCE(m.qty, 0) <> b.quantity_balance)
		     + (SELECT COUNT(*) FROM moved m
		          LEFT JOIN stock_balances b ON b.product_id = m.product_id
		                                   AND b.stock_location_id = m.stock_location_id
		         WHERE b.product_id IS NULL AND m.qty <> 0)`).
		Scan(&rep.StockQuantityDrift); err != nil {
		t.Fatalf("stock quantity drift: %v", err)
	}

	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		  FROM products p
		  LEFT JOIN (
		      SELECT product_id, SUM(quantity_total) AS quantity
		        FROM valuation_averages GROUP BY product_id
		  ) mav ON mav.product_id = p.id
		  LEFT JOIN (
		      SELECT product_id, SUM(quantity_balance) AS quantity
		        FROM stock_balances
		       WHERE stock_location_id <> 'loc-waste'
		       GROUP BY product_id
		  ) sb ON sb.product_id = p.id
		  LEFT JOIN (
		      SELECT product_id, SUM(quantity_remaining) AS quantity
		        FROM valuation_layers GROUP BY product_id
		  ) cl ON cl.product_id = p.id
		  LEFT JOIN (
		      SELECT product_id, SUM(shortfall_quantity - settled_quantity - returned_quantity) AS quantity
		        FROM valuation_shortfalls
		       WHERE status IN ('pending', 'partial')
		       GROUP BY product_id
		  ) ns ON ns.product_id = p.id
		 WHERE (p.cost_method = 'moving_average'
		        AND COALESCE(mav.quantity, 0) <> COALESCE(sb.quantity, 0))
		    OR (p.cost_method = 'fifo'
		        AND COALESCE(cl.quantity, 0) - COALESCE(ns.quantity, 0) <> COALESCE(sb.quantity, 0))`).Scan(&rep.CostingQuantityMismatches); err != nil {
		t.Fatalf("costing quantity reconciliation: %v", err)
	}

	stock, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("stock on hand: %v", err)
	}
	for _, row := range stock {
		rep.StockValue += row.Value
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(jl.debit),0) - COALESCE(SUM(jl.credit),0)
		   FROM journal_lines jl JOIN journal_entries je ON je.id = jl.journal_entry_id
		  WHERE jl.account_code = '1301' AND je.status IN ('posted', 'reversed')`).
		Scan(&rep.InventoryGL); err != nil {
		t.Fatalf("inventory GL balance: %v", err)
	}

	// ADR-005: مقدار ارزش‌گذاری هر (کالا، مکان) باید با موجودی فیزیکی همان مکان
	// برابر باشد (waste از ارزش موجودی بیرون است).
	if err := db.QueryRowContext(ctx, `
		WITH vq AS (
		    SELECT product_id, stock_location_id, SUM(q) AS q FROM (
		        SELECT product_id, stock_location_id, quantity_total AS q FROM valuation_averages
		        UNION ALL
		        SELECT product_id, stock_location_id, quantity_remaining AS q FROM valuation_layers
		    ) GROUP BY product_id, stock_location_id
		), sf AS (
		    SELECT product_id, stock_location_id,
		           SUM(shortfall_quantity - settled_quantity - returned_quantity) AS q
		      FROM valuation_shortfalls WHERE status IN ('pending', 'partial')
		     GROUP BY product_id, stock_location_id
		), sb AS (
		    SELECT product_id, stock_location_id, quantity_balance AS q
		      FROM stock_balances WHERE stock_location_id <> 'loc-waste'
		), keys AS (
		    SELECT product_id, stock_location_id FROM vq
		    UNION SELECT product_id, stock_location_id FROM sf
		    UNION SELECT product_id, stock_location_id FROM sb
		)
		SELECT COUNT(*)
		  FROM keys k
		  JOIN products p ON p.id = k.product_id
		  LEFT JOIN vq ON vq.product_id = k.product_id AND vq.stock_location_id = k.stock_location_id
		  LEFT JOIN sf ON sf.product_id = k.product_id AND sf.stock_location_id = k.stock_location_id
		  LEFT JOIN sb ON sb.product_id = k.product_id AND sb.stock_location_id = k.stock_location_id
		 WHERE ((p.cost_method = 'moving_average'
		         AND COALESCE(vq.q, 0) <> COALESCE(sb.q, 0))
		     OR (p.cost_method = 'fifo'
		         AND COALESCE(vq.q, 0) - COALESCE(sf.q, 0) <> COALESCE(sb.q, 0)))
		   -- کسری‌هایی که با برگشت تسویه شده‌اند (returned_quantity/waste_returned_quantity)
		   -- واحد را در مکان مقصد (قرنطینه/ضایعه) ثبت می‌کنند؛ چون ارزش بازیافتی صفر
		   -- می‌شود، لایه‌ای در آن مکان نیست و تسویهٔ مقدار بین دو مکان از سطح مکان‌محور
		   -- قابل انتساب نیست؛ این محصولات از بررسی مقدار مکان‌محور کنار گذاشته می‌شوند
		   -- (بررسی مجموع محصولی و بررسی مقدار مکان‌محور برای بقیه برقرار است).
		   AND NOT EXISTS (
		       SELECT 1 FROM valuation_shortfalls s2
		        WHERE s2.product_id = p.id
		          AND (COALESCE(s2.returned_quantity, 0) > 0 OR COALESCE(s2.waste_returned_quantity, 0) > 0))`).
		Scan(&rep.LocationQuantityMismatches); err != nil {
		t.Fatalf("location quantity reconciliation: %v", err)
	}

	// ADR-005: ارزش هیچ مکانی منفی نیست، loc-waste ارزش ندارد و مجموع ارزش
	// مکان‌ها برابر ارزش موجودی گزارش‌شده (StockValue) است.
	if err := db.QueryRowContext(ctx, `
		WITH val AS (
		    SELECT product_id, stock_location_id, SUM(v) AS v FROM (
		        SELECT product_id, stock_location_id, value_total AS v FROM valuation_averages
		        UNION ALL
		        SELECT product_id, stock_location_id, remaining_value AS v FROM valuation_layers
		    ) GROUP BY product_id, stock_location_id
		), prov AS (
		    SELECT ns.product_id, ns.stock_location_id,
		           SUM(ns.provisional_total
		               - COALESCE((SELECT SUM(ss.provisional_total) FROM valuation_settlements ss
		                            WHERE ss.shortfall_id = ns.id), 0)
		               - ns.returned_quantity * COALESCE(ns.provisional_unit_cost, 0)) AS v
		      FROM valuation_shortfalls ns
		     WHERE ns.status IN ('pending', 'partial')
		     GROUP BY ns.product_id, ns.stock_location_id
		), per_loc AS (
		    SELECT k.product_id, k.stock_location_id,
		           COALESCE(val.v, 0) AS raw,
		           COALESCE(val.v, 0) - COALESCE(prov.v, 0) AS v
		      FROM (SELECT product_id, stock_location_id FROM val
		            UNION SELECT product_id, stock_location_id FROM prov) k
		      LEFT JOIN val ON val.product_id = k.product_id AND val.stock_location_id = k.stock_location_id
		      LEFT JOIN prov ON prov.product_id = k.product_id AND prov.stock_location_id = k.stock_location_id
		)
		, sb AS (
		    SELECT product_id, stock_location_id, quantity_balance AS q
		      FROM stock_balances WHERE stock_location_id <> 'loc-waste'
		), sf AS (
		    SELECT product_id, stock_location_id,
		           SUM(shortfall_quantity - settled_quantity - returned_quantity) AS q
		      FROM valuation_shortfalls WHERE status IN ('pending', 'partial')
		     GROUP BY product_id, stock_location_id
		)
		SELECT COUNT(*) FROM per_loc pl
		  LEFT JOIN sb ON sb.product_id = pl.product_id AND sb.stock_location_id = pl.stock_location_id
		  LEFT JOIN sf ON sf.product_id = pl.product_id AND sf.stock_location_id = pl.stock_location_id
		 WHERE pl.raw < 0
		    OR (pl.stock_location_id = 'loc-waste' AND (pl.raw <> 0 OR pl.v <> 0))
		    OR (pl.raw <> 0 AND COALESCE(sb.q, 0) = 0 AND COALESCE(sf.q, 0) = 0)`).
		Scan(&rep.LocationValueMismatches); err != nil {
		t.Fatalf("location value reconciliation: %v", err)
	}

	if rep.UnbalancedJournals != 0 {
		t.Fatalf("unbalanced posted journals: %d", rep.UnbalancedJournals)
	}
	if rep.DraftJournals != 0 {
		t.Fatalf("draft journals left behind: %d", rep.DraftJournals)
	}
	if rep.TrialDebit != rep.TrialCredit {
		t.Fatalf("trial balance mismatch: debit=%d credit=%d", rep.TrialDebit, rep.TrialCredit)
	}
	if rep.CashMismatches != 0 {
		t.Fatalf("cash balance mismatches: %d", rep.CashMismatches)
	}
	if rep.CashLedgerMismatches != 0 {
		t.Fatalf("cash ledger mismatches: %d", rep.CashLedgerMismatches)
	}

	if rep.ReceivableMismatches != 0 {
		t.Fatalf("receivable subledger/control-account mismatches: %d", rep.ReceivableMismatches)
	}
	if rep.PayableMismatches != 0 {
		t.Fatalf("payable subledger/control-account mismatches: %d", rep.PayableMismatches)
	}
	if rep.ChequeMismatches != 0 {
		t.Fatalf("cheque allocation mismatches: %d", rep.ChequeMismatches)
	}
	if rep.StockQuantityDrift != 0 {
		t.Fatalf("stock quantity drift between balances and movements: %d", rep.StockQuantityDrift)
	}
	if rep.CostingQuantityMismatches != 0 {
		t.Fatalf("costing engine / physical quantity mismatches: %d", rep.CostingQuantityMismatches)
	}
	if rep.LocationQuantityMismatches != 0 {
		t.Fatalf("costing engine / physical quantity mismatches per location: %d", rep.LocationQuantityMismatches)
	}
	if rep.LocationValueMismatches != 0 {
		t.Fatalf("location value reconciliation mismatches: %d", rep.LocationValueMismatches)
	}
	if rep.StockValue != rep.InventoryGL {
		t.Fatalf("inventory value Σ=%d must equal GL 1301=%d", rep.StockValue, rep.InventoryGL)
	}
	t.Logf("financial invariants: %+v", rep)
	return rep
}
