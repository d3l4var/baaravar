package settings_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/identity"
	"github.com/d3l4var/baaravar/internal/settings"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// T5 (بخش سرویس): سرویس تنظیمات تغییر/حذف شناسهٔ نصب را رد می‌کند، آن را از
// فهرست عمومی حذف می‌کند، ولی سایر تنظیمات سیستمیِ قابل‌ویرایش (مانند
// ui/calendar و backup/*) مثل قبل کار می‌کنند.
func TestSettingsServiceGuardForInstallationID(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()

	res, err := identity.New(db).Bootstrap(ctx)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	svc := settings.New(db)

	// تلاش برای تغییر شناسه از مسیر سرویس باید رد شود.
	if err := svc.Set(ctx, "general", "installation_id", "11111111-1111-4111-8111-111111111111"); err == nil {
		t.Fatal("settings service must reject identity update")
	}
	var stored string
	if err := db.QueryRow(
		`SELECT value FROM settings WHERE category = 'general' AND key = 'installation_id'`).Scan(&stored); err != nil {
		t.Fatalf("cannot read identity: %v", err)
	}
	if stored != res.ID {
		t.Fatalf("identity value changed by service Set: %q -> %q", res.ID, stored)
	}

	// فهرست عمومی نباید ردیف شناسه را برگرداند.
	items, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("list settings: %v", err)
	}
	for _, it := range items {
		if it.Category == "general" && it.Key == "installation_id" {
			t.Fatal("identity row must be excluded from generic settings list")
		}
	}
	if len(items) == 0 {
		t.Fatal("expected seeded settings in list")
	}

	// استثناهای مصوب §6 (فهرست صریح UI/backup) همچنان قابل تغییرند.
	if err := svc.Set(ctx, "ui", "calendar", "gregorian"); err != nil {
		t.Fatalf("ui/calendar must stay editable: %v", err)
	}
	if err := svc.Set(ctx, "general", "shop_name", "فروشگاه آزمون"); err != nil {
		t.Fatalf("general/shop_name must stay editable: %v", err)
	}
	if err := svc.Set(ctx, "backup", "interval_hours", "12"); err != nil {
		t.Fatalf("backup/interval_hours must stay editable: %v", err)
	}
	if err := svc.Set(ctx, "ui", "language", "en"); err != nil {
		t.Fatalf("ui/language must stay editable: %v", err)
	}

	// قاعدهٔ عام §6: هر ردیف سیستمی خارج از فهرست استثناها باید رد شود.
	// general/currency در seed سیستمی است و نباید قابل تغییر باشد.
	if err := svc.Set(ctx, "general", "currency", "USD"); err == nil {
		t.Fatal("system key outside the exception list must be rejected (general/currency)")
	}
	var cur string
	if err := db.QueryRow(`SELECT value FROM settings WHERE category='general' AND key='currency'`).Scan(&cur); err != nil {
		t.Fatalf("read currency: %v", err)
	}
	if cur != "RIAL" {
		t.Fatalf("protected system key changed: %q", cur)
	}
	// کلید سیستمی ناشناختهٔ آینده پیش‌فرض محافظت‌شده است.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO settings (id, category, key, value, value_type, description, is_system, created_at, updated_at)
		 VALUES ('set-future', 'general', 'future_flag', 'x', 'text', 'آزمون', 1, 1, 1)`); err != nil {
		t.Fatalf("seed future system key: %v", err)
	}
	if err := svc.Set(ctx, "general", "future_flag", "y"); err == nil {
		t.Fatal("unknown system key must be protected by the generic rule")
	}
}
