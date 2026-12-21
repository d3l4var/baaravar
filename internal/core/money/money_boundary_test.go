package money

import (
	"math"
	"testing"
)

func TestCheckedArithmeticBoundaries(t *testing.T) {
	if _, err := MulInt64(math.MaxInt64, 2); err == nil {
		t.Fatal("expected positive multiplication overflow")
	}
	if _, err := MulInt64(math.MinInt64, -1); err == nil {
		t.Fatal("expected MinInt64 multiplication overflow")
	}
	if got, err := MulInt64(math.MinInt64, 1); err != nil || got != math.MinInt64 {
		t.Fatalf("MinInt64 multiplied by one should be representable: got=%d err=%v", got, err)
	}
	if _, err := Money(0).Sub(Money(math.MinInt64)); err == nil {
		t.Fatal("expected subtraction overflow")
	}
	if got, err := Money(-1).Sub(Money(math.MinInt64)); err != nil || int64(got) != math.MaxInt64 {
		t.Fatalf("-1 - MinInt64 should equal MaxInt64: got=%d err=%v", got, err)
	}
	if _, err := Money(math.MinInt64).AbsChecked(); err == nil {
		t.Fatal("expected absolute-value overflow for MinInt64")
	}
	if _, err := FromTomanChecked(math.MaxInt64); err == nil {
		t.Fatal("expected toman-to-rial conversion overflow")
	}
	if got, err := FromTomanChecked(123); err != nil || got != 1230 {
		t.Fatalf("expected 123 toman = 1230 rial: got=%d err=%v", got, err)
	}
	if got, err := FromTomanChecked(math.MaxInt64 / 10); err != nil || int64(got) != (math.MaxInt64/10)*10 {
		t.Fatalf("MaxInt64/10 toman must be representable: got=%d err=%v", got, err)
	}
	if _, err := FromTomanChecked(math.MaxInt64/10 + 1); err == nil {
		t.Fatal("expected overflow just above MaxInt64/10 toman")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("FromToman must panic instead of silently overflowing")
		}
	}()
	_ = FromToman(math.MaxInt64)
}
