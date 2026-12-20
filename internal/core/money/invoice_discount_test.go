package money

import (
	"reflect"
	"testing"
)

func TestAllocateProportionallyUsesCumulativeRounding(t *testing.T) {
	got, err := AllocateProportionally(100, []int64{100, 100, 100})
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{33, 33, 34}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("allocation = %v, want %v", got, want)
	}
}

func TestAllocateProportionallyRejectsInvalidInputs(t *testing.T) {
	tests := []struct {
		name    string
		total   int64
		weights []int64
	}{
		{name: "negative total", total: -1, weights: []int64{1}},
		{name: "negative weight", total: 1, weights: []int64{1, -1}},
		{name: "zero weight", total: 1, weights: []int64{0, 0}},
		{name: "discount exceeds base", total: 3, weights: []int64{1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := AllocateProportionally(tt.total, tt.weights); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestAllocateProportionallyHandlesZeroTotal(t *testing.T) {
	got, err := AllocateProportionally(0, []int64{0, 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []int64{0, 0, 0}) {
		t.Fatalf("allocation = %v, want zeros", got)
	}
}

func TestAdjustExplicitTax(t *testing.T) {
	got, err := AdjustExplicitTax(100, 300, 100, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != 66 {
		t.Fatalf("adjusted tax = %d, want 66", got)
	}

	unchanged, err := AdjustExplicitTax(100, 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged != 100 {
		t.Fatalf("zero discount must preserve explicit tax: %d", unchanged)
	}
	adjustedZeroBase, err := AdjustExplicitTax(100, 0, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if adjustedZeroBase != 0 {
		t.Fatalf("zero-net line on a discounted invoice must have zero tax, got %d", adjustedZeroBase)
	}
}
