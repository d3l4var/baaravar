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
	PostedJournals       int
	UnbalancedJournals   int
	DraftJournals        int
	ReversedJournals     int
	TrialDebit           int64
	TrialCredit          int64
	CashMismatches       int
	CashLedgerMismatches int
	ReceivableMismatches int
	PayableMismatches    int
	ChequeMismatches     int
	StockQuantityDrift   int
	StockValue           int64
	InventoryGL          int64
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
		     + COALESCE((SELECT SUM(jl.credit - jl.debit)
		                   FROM sales_returns sr
		                   JOIN journal_entries je
		                     ON je.source_document_id = sr.id
		                    AND je.source_document_type = 'sale'
		                    AND je.status IN ('posted', 'reversed')
		                   JOIN journal_lines jl
		                     ON jl.journal_entry_id = je.id AND jl.account_code = '1201'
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
		     + COALESCE((SELECT SUM(jl.debit - jl.credit)
		                   FROM purchase_returns pr
		                   JOIN journal_entries je
		                     ON je.source_document_id = pr.id
		                    AND je.source_document_type = 'purchase'
		                    AND je.status IN ('posted', 'reversed')
		                   JOIN journal_lines jl
		                     ON jl.journal_entry_id = je.id AND jl.account_code = '2101'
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
	if rep.StockValue != rep.InventoryGL {
		t.Fatalf("inventory value Σ=%d must equal GL 1301=%d", rep.StockValue, rep.InventoryGL)
	}
	t.Logf("financial invariants: %+v", rep)
	return rep
}
