package models

import (
	"math"
	"testing"
)

func TestFormatMinor(t *testing.T) {
	tests := map[int64]string{
		0:             "0.00",
		5:             "0.05",
		99:            "0.99",
		100:           "1.00",
		125050:        "1250.50",
		-5:            "-0.05",
		-125050:       "-1250.50",
		math.MaxInt64: "92233720368547758.07", // A float64 would lose the last digits.
		math.MinInt64: "-92233720368547758.08",
	}
	for amount, want := range tests {
		if got := FormatMinor(amount); got != want {
			t.Errorf("FormatMinor(%d) = %q, want %q", amount, got, want)
		}
	}
}
