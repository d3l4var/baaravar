package reporting_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/cash"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

func TestProfitAndLossIncludesCashOverages(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	if _, err := cash.New(db).AdjustBalance(ctx, "cash-main", cash.AdjustRequest{
		ActualBalance: 100, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("record cash overage: %v", err)
	}

	pnl, err := reporting.New(db).ProfitAndLoss(ctx, testsupport.FinancialDate, testsupport.FinancialDate)
	if err != nil {
		t.Fatalf("read profit and loss: %v", err)
	}
	if pnl.CashOverages != 100 || pnl.NetProfit != 100 {
		t.Fatalf("cash overage must increase net profit: overages=%d net=%d", pnl.CashOverages, pnl.NetProfit)
	}
}
