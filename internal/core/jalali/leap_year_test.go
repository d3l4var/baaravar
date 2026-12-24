package jalali

import "testing"

func TestIsLeapYearAndEsfand30Conversion(t *testing.T) {
	if !IsLeapYear(1408) {
		t.Fatal("1408 must be a Jalali leap year")
	}
	if IsLeapYear(1407) {
		t.Fatal("1407 must not be a Jalali leap year")
	}
	got, err := ToGregorian(1408, 12, 30)
	if err != nil {
		t.Fatalf("convert 30 Esfand 1408: %v", err)
	}
	if got != "2030-03-20" {
		t.Fatalf("30 Esfand 1408 = %s, want 2030-03-20", got)
	}
	if _, err := ToGregorian(1407, 12, 30); err == nil {
		t.Fatal("30 Esfand must be rejected in non-leap year 1407")
	}
}
