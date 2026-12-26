// دستور backfill-location-valuation — پرکردن قطعی جدول‌های ارزش‌گذاری مکان‌محور
// (فاز ۱ ADR-005) از روی دادهٔ تاریخی.
//
// اجرا:
//
//	go run ./scripts/backfill-location-valuation --db data/baravar.db
//
// در صورت هر ابهام یا مغایرت با جدول‌های قدیمی، خروجی غیرصفر می‌دهد و هیچ
// تغییری اعمال نمی‌شود.
package main

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/costing"
)

func main() {
	dbPath := "data/baravar.db"
	for i, a := range os.Args[1:] {
		if a == "--db" && i+2 <= len(os.Args[1:]) {
			dbPath = os.Args[1:][i+1]
		}
	}
	db, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		fmt.Fprintln(os.Stderr, "اتصال به دیتابیس:", err)
		os.Exit(1)
	}
	defer db.Close()

	report, err := costing.BackfillLocationValuation(context.Background(), db)
	if err != nil {
		fmt.Fprintln(os.Stderr, "backfill رد شد:", err)
		os.Exit(1)
	}
	fmt.Printf("لایه‌ها: %d | تخصیص‌ها: %d | میانگین موزون: %d | کسری‌ها: %d | تسویه‌ها: %d | معلق: %d | باز ارزش‌یابی: %d\n",
		report.LayersMapped, report.AllocationsMapped, report.AveragesMapped,
		report.ShortfallsMapped, report.SettlementsMapped, report.PendingMapped, report.RevaluationsMapped)
	fmt.Printf("مقدار قدیم: %d | مقدار مکان‌محور: %d\n", report.LegacyValueTotal, report.MappedValueTotal)
	locs := make([]string, 0, len(report.PerLocationValue))
	for loc := range report.PerLocationValue {
		locs = append(locs, loc)
	}
	sort.Strings(locs)
	for _, loc := range locs {
		fmt.Printf("  %s: %d\n", loc, report.PerLocationValue[loc])
	}
}
