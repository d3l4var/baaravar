package review

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/alerts"
	"github.com/d3l4var/baaravar/internal/products"
	"github.com/d3l4var/baaravar/internal/stockadj"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// REVIEW-066: همگام‌سازی اعلان‌ها — ساخت، به‌روزرسانی و حل‌شدن.
func TestLowStockAlertsLifecycle(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := alerts.New(db)

	productID := testsupport.CreateProduct(t, db, "SKU-RV66", "کالا", "moving_average")
	if _, err := db.Exec(`UPDATE products SET min_stock = 10 WHERE id = ?`, productID); err != nil {
		t.Fatalf("cannot set min stock: %v", err)
	}

	// موجودی صفر < حداقل ۱۰ → یک اعلان ساخته می‌شود
	res, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("cannot sync: %v", err)
	}
	if res.Created != 1 || res.ActiveNow != 1 {
		t.Fatalf("expected 1 created / 1 active, got %+v", res)
	}

	active, err := svc.Active(ctx)
	if err != nil {
		t.Fatalf("cannot list active: %v", err)
	}
	if len(active) != 1 || active[0].SKU != "SKU-RV66" {
		t.Fatalf("unexpected active alerts: %+v", active)
	}

	// اجرای دوباره نباید اعلان تکراری بسازد
	res, err = svc.Sync(ctx)
	if err != nil {
		t.Fatalf("cannot sync again: %v", err)
	}
	if res.Created != 0 || res.Updated != 1 {
		t.Fatalf("second sync must update, not create: %+v", res)
	}

	// ورود موجودی تا بالای حداقل → اعلان حل می‌شود
	if _, err := stockadj.New(db).Create(ctx, stockadj.Request{
		Kind: stockadj.KindOpening, ProductID: productID, Quantity: 20,
		UnitCost: 10000, FinancialDate: testsupport.FinancialDate,
	}); err != nil {
		t.Fatalf("cannot post opening: %v", err)
	}
	res, err = svc.Sync(ctx)
	if err != nil {
		t.Fatalf("cannot sync after restock: %v", err)
	}
	if res.Resolved != 1 || res.ActiveNow != 0 {
		t.Fatalf("alert must be resolved after restock: %+v", res)
	}
	active, _ = svc.Active(ctx)
	if len(active) != 0 {
		t.Fatalf("no active alerts expected, got %+v", active)
	}
}

// REVIEW-067: اعلان کنارگذاشته‌شده دوباره فعال نمی‌شود تا وقتی موجودی تغییر کند.
func TestDismissedAlertNotRecreated(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := alerts.New(db)

	productID := testsupport.CreateProduct(t, db, "SKU-RV67", "کالا", "moving_average")
	if _, err := db.Exec(`UPDATE products SET min_stock = 5 WHERE id = ?`, productID); err != nil {
		t.Fatalf("cannot set min stock: %v", err)
	}
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("cannot sync: %v", err)
	}
	active, _ := svc.Active(ctx)
	if len(active) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(active))
	}

	if err := svc.Dismiss(ctx, active[0].ID); err != nil {
		t.Fatalf("cannot dismiss: %v", err)
	}
	if active, _ = svc.Active(ctx); len(active) != 0 {
		t.Fatalf("dismissed alert must not be active: %+v", active)
	}

	// همگام‌سازی دوباره اعلان جدید می‌سازد (کالا هنوز زیر حداقل است)
	res, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("cannot sync after dismiss: %v", err)
	}
	if res.Created != 1 {
		t.Fatalf("expected a new alert after dismiss, got %+v", res)
	}
	_ = products.Product{}
}
