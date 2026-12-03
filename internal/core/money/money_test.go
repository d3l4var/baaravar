package money_test

import (
	"math"
	"testing"

	"github.com/d3l4var/baaravar/internal/core/money"
)

func TestMoneyAddSub(t *testing.T) {
	a := money.New(1500)
	b := money.New(500)
	sum, err := a.Add(b)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sum.Rial() != 2000 {
		t.Fatalf("expected 2000, got %d", sum.Rial())
	}
	diff, err := a.Sub(b)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if diff.Rial() != 1000 {
		t.Fatalf("expected 1000, got %d", diff.Rial())
	}
}

func TestMoneyOverflowIsRejected(t *testing.T) {
	max := money.New(math.MaxInt64)
	if _, err := max.Add(money.New(1)); err == nil {
		t.Fatal("expected overflow error on add")
	}
	if _, err := max.Mul(2); err == nil {
		t.Fatal("expected overflow error on mul")
	}
	min := money.New(math.MinInt64)
	if _, err := min.Sub(money.New(1)); err == nil {
		t.Fatal("expected underflow error on sub")
	}
}

func TestMoneyTomanConversion(t *testing.T) {
	if got := money.FromToman(1200).Rial(); got != 12000 {
		t.Fatalf("expected 12000 rial, got %d", got)
	}
	if got := money.New(12000).ToToman(); got != 1200 {
		t.Fatalf("expected 1200 toman, got %d", got)
	}
}

func TestMulDivIsExactAndOverflowSafe(t *testing.T) {
	// ۱٬۷۰۰٬۰۰۰ × ۱۲ ÷ ۲۰ = ۱٬۰۲۰٬۰۰۰
	if got := money.MulDiv(1700000, 12, 20); got != 1020000 {
		t.Fatalf("expected 1020000, got %d", got)
	}
	// ضرب دو عدد بزرگ نباید سرریز کند
	if got := money.MulDiv(1<<62, 4, 4); got != 1<<62 {
		t.Fatalf("expected %d, got %d", int64(1<<62), got)
	}
	if got := money.MulDiv(10, 10, 0); got != 0 {
		t.Fatalf("division by zero must yield 0, got %d", got)
	}
}

func TestMulInt64Overflow(t *testing.T) {
	if v, err := money.MulInt64(3, 100000); err != nil || v != 300000 {
		t.Fatalf("expected 300000, got %d (%v)", v, err)
	}
	if _, err := money.MulInt64(4_000_000_000, 4_000_000_000); err == nil {
		t.Fatal("expected overflow error")
	}
	if v, err := money.MulInt64(0, 1<<62); err != nil || v != 0 {
		t.Fatalf("expected 0, got %d (%v)", v, err)
	}
}

func TestAddInt64Overflow(t *testing.T) {
	if v, err := money.AddInt64(1000, 2000); err != nil || v != 3000 {
		t.Fatalf("expected 3000, got %d (%v)", v, err)
	}
	if _, err := money.AddInt64(math.MaxInt64, 1); err == nil {
		t.Fatal("expected overflow error on add")
	}
	if _, err := money.AddInt64(math.MinInt64, -1); err == nil {
		t.Fatal("expected underflow error on add")
	}
}
