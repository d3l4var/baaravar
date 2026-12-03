package quantity_test

import (
	"testing"

	"github.com/d3l4var/baaravar/internal/core/quantity"
)

func TestQuantityAddRequiresSameScale(t *testing.T) {
	a := quantity.NewFromInt(5)
	b := quantity.NewScaled(2500, 1000) // ۲٫۵
	if _, err := a.Add(b); err == nil {
		t.Fatal("expected scale mismatch error")
	}
}

func TestQuantityScaledArithmetic(t *testing.T) {
	a := quantity.NewScaled(1500, 1000) // ۱٫۵
	b := quantity.NewScaled(2500, 1000) // ۲٫۵
	sum, err := a.Add(b)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sum.Value != 4000 || sum.Scale != 1000 {
		t.Fatalf("expected 4000/1000, got %d/%d", sum.Value, sum.Scale)
	}
	if sum.AsFloat() != 4 {
		t.Fatalf("expected 4.0, got %v", sum.AsFloat())
	}
	diff, err := b.Sub(a)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if diff.Value != 1000 {
		t.Fatalf("expected 1000, got %d", diff.Value)
	}
}

func TestQuantityConvertToBase(t *testing.T) {
	// ۳ کارتن ۲۴ عددی → ۷۲ عدد
	cartons := quantity.NewFromInt(3)
	base, err := cartons.ConvertToBase(24, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if base.Value != 72 {
		t.Fatalf("expected 72, got %d", base.Value)
	}
	if _, err := cartons.ConvertToBase(1, 0); err == nil {
		t.Fatal("expected error for zero denominator")
	}
	if _, err := cartons.ConvertToBase(-1, 2); err == nil {
		t.Fatal("expected error for negative factor")
	}
}

func TestQuantityCompareAndNegate(t *testing.T) {
	a := quantity.NewFromInt(10)
	b := quantity.NewFromInt(4)
	cmp, err := a.Compare(b)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cmp != 1 {
		t.Fatalf("expected 1, got %d", cmp)
	}
	zero, err := b.Sub(quantity.NewFromInt(4))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !zero.IsZero() {
		t.Fatal("expected zero quantity")
	}
	if !a.Negate().IsNegative() {
		t.Fatal("expected negative quantity")
	}
}
