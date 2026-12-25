package settings_test

import (
	"context"
	"testing"

	"github.com/d3l4var/baaravar/internal/settings"
	"github.com/d3l4var/baaravar/internal/testsupport"
)

// پورت P0-0056: واحد نمایش مبالغ (ui/currency_display) یک تنظیم سیستمی
// قابل‌ویرایشِ فهرست‌شده است؛ فقط rial/toman پذیرفته می‌شود و تنظیمات سیستمی
// محافظت‌شدهٔ دیگر (مثل general/currency) همچنان قفل می‌مانند.
func TestCurrencyDisplaySettingEditableAndValidated(t *testing.T) {
	db := testsupport.OpenDB(t)
	ctx := context.Background()
	svc := settings.New(db)

	if err := svc.Set(ctx, "ui", "currency_display", "toman"); err != nil {
		t.Fatalf("set currency_display=toman: %v", err)
	}
	var stored string
	if err := db.QueryRow(`SELECT value FROM settings WHERE category = 'ui' AND key = 'currency_display'`).Scan(&stored); err != nil {
		t.Fatalf("read setting: %v", err)
	}
	if stored != "toman" {
		t.Fatalf("stored value = %q, want toman", stored)
	}
	if err := svc.Set(ctx, "ui", "currency_display", "rial"); err != nil {
		t.Fatalf("set currency_display=rial: %v", err)
	}
	if err := svc.Set(ctx, "ui", "currency_display", "dollar"); err == nil {
		t.Fatal("invalid currency_display value must be rejected")
	}
	// یک کلید سیستمی محافظت‌شده نباید با این استثنا باز شود.
	if err := svc.Set(ctx, "general", "currency", "USD"); err == nil {
		t.Fatal("general/currency must remain protected")
	}
}
