package domain

import (
	"math"
	"math/big"
	"testing"
)

// The exact areas past 2^53 and 2^64 against math/big, the arithmetic they stand in for.
func TestAreaRatioIsTheCorrectlyRoundedQuotient(t *testing.T) {
	const side = int64(1)<<53 - 1
	cases := []struct{ numerator, denominator Area }{
		{AreaOf(3, 1), AreaOf(7, 1)},
		{AreaOf(side, 3), AreaOf(side, 7)},
		{AreaOf(side, side), AreaOf(side, side).Add(AreaOf(side, 1))},
		{AreaOf(side-1, side), AreaOf(side, side)},
	}
	for _, entry := range cases {
		want, _ := new(big.Rat).SetFrac(entry.numerator.Big(), entry.denominator.Big()).Float64()
		if got := entry.numerator.Ratio(entry.denominator); got != want {
			t.Errorf("%s / %s: got %v, want %v", entry.numerator, entry.denominator, got, want)
		}
	}
}

func TestAreaScaledIsTheFloorOfTheExactProduct(t *testing.T) {
	const side = int64(1)<<53 - 1
	for _, area := range []Area{AreaOf(0, 1), AreaOf(999_999, 1), AreaOf(side, side), AreaOf(side, 12345)} {
		for _, numerator := range []int64{0, 1, 333_333, 500_000, 999_999, 1_000_000} {
			want := new(big.Int).Mul(area.Big(), big.NewInt(numerator))
			want.Quo(want, big.NewInt(1_000_000))
			if got := area.Scaled(numerator, 1_000_000).Big(); got.Cmp(want) != 0 {
				t.Errorf("%s x %d / 10^6: got %s, want %s", area, numerator, got, want)
			}
		}
	}
}

func TestAreaSaturatesOnlyPastInt64(t *testing.T) {
	const side = int64(1)<<53 - 1
	if got := AreaOf(1<<31, 1<<31).Saturated(); got != 1<<62 {
		t.Errorf("2^62 saturated to %d", got)
	}
	if got := AreaOf(side, side).Saturated(); got != math.MaxInt64 {
		t.Errorf("(2^53 - 1)^2 saturated to %d", got)
	}
	if got := AreaOf(-side, side).Saturated(); got != math.MinInt64 {
		t.Errorf("-(2^53 - 1)^2 saturated to %d", got)
	}
	if value, fits := AreaOf(side, side).Int64(); fits {
		t.Errorf("(2^53 - 1)^2 claims to fit an int64 as %d", value)
	}
}
