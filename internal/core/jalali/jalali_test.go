package jalali

import (
	"fmt"
	"testing"
	"time"
)

// همان تاریخ‌های مرجع آزمون رابط کاربری (check:jalali) تا دو پیاده‌سازی
// هم‌خوان بمانند.
func TestFromGregorianReferenceDates(t *testing.T) {
	cases := []struct {
		iso         string
		year, month int
		day         int
	}{
		{"2026-12-03", 1405, 9, 12},
		{"2026-03-21", 1405, 1, 1},
		{"2025-03-21", 1404, 1, 1},
		{"2024-03-20", 1403, 1, 1},
		{"2000-01-01", 1378, 10, 11},
		{"2026-03-20", 1404, 12, 29},
	}
	for _, c := range cases {
		y, m, d, err := FromGregorian(c.iso)
		if err != nil {
			t.Fatalf("%s: %v", c.iso, err)
		}
		if y != c.year || m != c.month || d != c.day {
			t.Fatalf("%s → %d/%d/%d، انتظار %d/%d/%d", c.iso, y, m, d, c.year, c.month, c.day)
		}
	}
}

func TestLastDayOfYear(t *testing.T) {
	cases := []struct {
		year    int
		want    int
		wantEnd string
	}{
		{1403, 30, "2025-03-20"}, // leap year
		{1404, 29, "2026-03-20"}, // common year
	}
	for _, tc := range cases {
		got, err := LastDayOfYear(tc.year)
		if err != nil {
			t.Fatalf("LastDayOfYear(%d): %v", tc.year, err)
		}
		if got != tc.want {
			t.Fatalf("LastDayOfYear(%d) = %d, want %d", tc.year, got, tc.want)
		}
		end, err := ToGregorian(tc.year, 12, got)
		if err != nil {
			t.Fatalf("ToGregorian(%d/12/%d): %v", tc.year, got, err)
		}
		if end != tc.wantEnd {
			t.Fatalf("year %d end = %s, want %s", tc.year, end, tc.wantEnd)
		}
	}
}

func TestRoundTrip1200Days(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 1200; i++ {
		d := start.AddDate(0, 0, i)
		iso := d.Format("2006-01-02")
		y, m, dd, err := FromGregorian(iso)
		if err != nil {
			t.Fatalf("%s: %v", iso, err)
		}
		back, err := ToGregorian(y, m, dd)
		if err != nil {
			t.Fatalf("%s: %v", iso, err)
		}
		if back != iso {
			t.Fatalf("round-trip %s → %d/%d/%d → %s", iso, y, m, dd, back)
		}
	}
}

func TestMonthKeyAndLabel(t *testing.T) {
	key, err := MonthKey("2026-12-03")
	if err != nil || key != "1405/09" {
		t.Fatalf("MonthKey = %q (%v)", key, err)
	}
	label, err := MonthLabel("2026-12-03")
	if err != nil || label != "آذر 1405" {
		t.Fatalf("MonthLabel = %q (%v)", label, err)
	}
}

func TestInvalidInput(t *testing.T) {
	if _, _, _, err := FromGregorian("not-a-date"); err == nil {
		t.Fatal("invalid date must fail")
	}
	if _, err := ToGregorian(1405, 13, 1); err == nil {
		t.Fatal("invalid month must fail")
	}
	if _, err := ToGregorian(9999, 1, 1); err == nil {
		t.Fatal("out-of-range year must fail")
	}
	_ = fmt.Sprint()
}
