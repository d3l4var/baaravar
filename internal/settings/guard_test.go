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

	// رگرسیون: تنظیمات سیستمیِ قابل‌ویرایش محصول همچنان از سرویس قابل تغییرند
	// (تفاوت آگاهانه با قاعدهٔ عام §6 سند مشخصات؛ در توضیح PR ثبت شده است).
	if err := svc.Set(ctx, "ui", "calendar", "gregorian"); err != nil {
		t.Fatalf("ui/calendar must stay editable: %v", err)
	}
	if err := svc.Set(ctx, "general", "shop_name", "فروشگاه آزمون"); err != nil {
		t.Fatalf("general/shop_name must stay editable: %v", err)
	}
	if err := svc.Set(ctx, "backup", "interval_hours", "12"); err != nil {
		t.Fatalf("backup/interval_hours must stay editable: %v", err)
	}
}
