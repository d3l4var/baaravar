package reconcile_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/d3l4var/baaravar/adapters/database/sqlite"
	"github.com/d3l4var/baaravar/internal/backup"
	"github.com/d3l4var/baaravar/internal/costing"
	"github.com/d3l4var/baaravar/internal/purchasing"
	"github.com/d3l4var/baaravar/internal/reporting"
	"github.com/d3l4var/baaravar/internal/sales"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/stocktransfer"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// financialSnapshot تصویر عددی وضعیت مالی برای مقایسهٔ پیش/پس از بازیابی.
// بازیابی باید پایگاه را «دقیقاً» به حالت لحظهٔ پشتیبان برگرداند؛ هر اختلاف
// یعنی پشتیبان ناقص است یا بازیابی داده‌ای را از دست داده.
type financialSnapshot struct {
	stockValue     int64
	glInventory    int64 // ۱۳۰۱ موجودی کالا
	glRevenue      int64 // ۴۰۰۱ درآمد فروش
	glCOGS         int64 // ۵۰۰۱ بهای تمام‌شدهٔ فروش‌رفته
	glWasteExpense int64 // ۵۴۰۱ هزینهٔ ضایعات/کسری
	postedJournals int
	stockQty       int64
}

func snapshotFinancials(t *testing.T, db *sql.DB) financialSnapshot {
	t.Helper()
	ctx := context.Background()
	var s financialSnapshot

	stock, err := reporting.New(db).StockOnHand(ctx)
	if err != nil {
		t.Fatalf("stock on hand: %v", err)
	}
	for _, row := range stock {
		s.stockValue += row.Value
	}
	s.glInventory = glNetOf(t, db, "1301")
	s.glRevenue = glNetOf(t, db, "4001")
	s.glCOGS = glNetOf(t, db, "5001")
	s.glWasteExpense = glNetOf(t, db, "5401")

	if err := db.QueryRow(
		`SELECT COUNT(*) FROM journal_entries WHERE status = 'posted'`,
	).Scan(&s.postedJournals); err != nil {
		t.Fatalf("count posted journals: %v", err)
	}
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(quantity_balance),0) FROM stock_balances`,
	).Scan(&s.stockQty); err != nil {
		t.Fatalf("sum stock balances: %v", err)
	}
	return s
}

// TestBackupRestorePreservesFinancialInvariants یک پایگاه را با جریان واقعی
// کامل پر می‌کند (خرید با پرداخت جزئی، دو خرید FIFO با لایه‌های متفاوت، فروش
// اعتباری، انتقال مکان، ضایعات)، پشتیبان اتمیک می‌گیرد و با Replace بازیابی
// می‌کند. سپس تأیید می‌شود که:
//   - نااباریانت‌های مالی (AssertInvariants؛ شامل تطبیق ارزش انبار با ۱۳۰۱)
//     روی پایگاه بازیابی‌شده هم برقرارند؛
//   - همهٔ مقادیر مالی مرجع پیش و پس از بازیابی عیناً برابرند؛
//   - پایگاه بازیابی‌شده قابل ادامهٔ کار است (عملیات جدید درست ثبت می‌شود).
func TestBackupRestorePreservesFinancialInvariants(t *testing.T) {
	ctx := context.Background()
	db := testsupport.OpenDB(t)
	dbPath := filepath.Join(t.TempDir(), "baravar-test.db")

	maID := testsupport.CreateProduct(t, db, "SKU-BK-MA", "کالای بکاپ میانگین", costing.MethodMovingAverage)
	fifoID := testsupport.CreateProduct(t, db, "SKU-BK-FIFO", "کالای بکاپ FIFO", costing.MethodFIFO)
	supplierID := testsupport.CreateSupplier(t, db, "تأمین‌کننده بکاپ")
	customerID := testsupport.CreateCustomer(t, db, "مشتری بکاپ")

	purchase, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: maID, Quantity: 5, UnitPrice: 1000}}, PaidTotal: 2000,
	})
	if err != nil {
		t.Fatalf("purchase: %v", err)
	}
	// دو رسید FIFO با بهای متفاوت تا دو لایهٔ ارزش در پایگاه باشد.
	for _, item := range []purchasing.Item{
		{ProductID: fifoID, Quantity: 3, UnitPrice: 100},
		{ProductID: fifoID, Quantity: 2, UnitPrice: 150},
	} {
		if _, err := purchasing.New(db).Post(ctx, purchasing.PurchaseRequest{
			SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
			Items: []purchasing.Item{item},
		}); err != nil {
			t.Fatalf("fifo purchase: %v", err)
		}
	}
	sale, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: maID, Quantity: 2, UnitPrice: 2000}},
	})
	if err != nil {
		t.Fatalf("sale: %v", err)
	}
	if _, err := sales.New(db).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: fifoID, Quantity: 1, UnitPrice: 300}},
	}); err != nil {
		t.Fatalf("fifo sale: %v", err)
	}
	if _, err := stocktransfer.New(db).Transfer(ctx, stocktransfer.Request{
		ProductID: maID, FromLocationID: "loc-main", ToLocationID: "loc-quarantine",
		Quantity: 1, FinancialDate: testsupport.FinancialDate, Reason: "مشکوک به نقص",
	}); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindDamage, ProductID: maID, Quantity: 1,
		FinancialDate: testsupport.FinancialDate, Reason: "ضایعات بسته‌بندی",
	}); err != nil {
		t.Fatalf("damage: %v", err)
	}

	testsupport.AssertInvariants(t, db)

	before := snapshotFinancials(t, db)
	beforeReceivable := rowBalance(t, db, "receivables", sale.SaleID)
	beforePayable := rowBalance(t, db, "payables", purchase.PurchaseID)

	backupDir := filepath.Join(t.TempDir(), "backups")
	info, err := backup.New(db, "test").Create(ctx, backupDir, "backup.db")
	if err != nil {
		t.Fatalf("backup create: %v", err)
	}
	if !info.IntegrityOK {
		t.Fatalf("backup integrity check failed")
	}

	// Replace طبق RUNBOOK اتصال فعال به پایگاه را نمی‌پذیرد؛ اتصال را می‌بندیم.
	if err := db.Close(); err != nil {
		t.Fatalf("close before restore: %v", err)
	}
	restored, err := backup.Replace(info.Path, dbPath)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored.IntegrityOK {
		t.Fatalf("restored image integrity check failed")
	}

	db2, err := sqlite.NewConnector(dbPath).Connect()
	if err != nil {
		t.Fatalf("reopen restored database: %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })

	// نااباریانت‌های مالی روی پایگاه بازیابی‌شده؛ از جمله StockValue == ماندهٔ ۱۳۰۱.
	testsupport.AssertInvariants(t, db2)

	after := snapshotFinancials(t, db2)
	if after != before {
		t.Fatalf("financial snapshot drifted after restore: before=%+v after=%+v", before, after)
	}
	if got := rowBalance(t, db2, "receivables", sale.SaleID); got != beforeReceivable {
		t.Fatalf("receivable after restore = %d, want %d", got, beforeReceivable)
	}
	if got := rowBalance(t, db2, "payables", purchase.PurchaseID); got != beforePayable {
		t.Fatalf("payable after restore = %d, want %d", got, beforePayable)
	}

	// پایگاه بازیابی‌شده باید قابل ادامهٔ کار باشد: خرید و فروش جدید باید درست
	// ثبت شود و نااباریانت‌ها همچنان برقرار بمانند.
	if _, err := purchasing.New(db2).Post(ctx, purchasing.PurchaseRequest{
		SupplierID: supplierID, FinancialDate: testsupport.FinancialDate,
		Items: []purchasing.Item{{ProductID: maID, Quantity: 1, UnitPrice: 1100}},
	}); err != nil {
		t.Fatalf("purchase on restored database: %v", err)
	}
	if _, err := sales.New(db2).Post(ctx, sales.SaleRequest{
		CustomerID: customerID, FinancialDate: testsupport.FinancialDate,
		Items: []sales.Item{{ProductID: maID, Quantity: 1, UnitPrice: 2100}},
	}); err != nil {
		t.Fatalf("sale on restored database: %v", err)
	}
	testsupport.AssertInvariants(t, db2)
}
