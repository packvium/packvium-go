package domain

import (
	"math"
	"math/big"

	"github.com/packvium/packvium-go/internal/wide"
)

// Area is an exact area in square ticks. A request's sides are at most 2^53 - 1 ticks, so an
// area, and the contact areas under one box, which never add up past its base, stay far
// inside 128 bits: Area holds them without allocating, where an int64 would overflow past a
// few kilometres. The zero value is zero.
type Area struct{ value wide.Int128 }

// AreaOf is length x width, exactly.
func AreaOf(length, width int64) Area { return Area{wide.Mul(length, width)} }

// Add is a + b.
func (a Area) Add(b Area) Area { return Area{a.value.Add(b.value)} }

// Twice is 2a.
func (a Area) Twice() Area { return Area{a.value.Add(a.value)} }

// Sign is -1, 0 or +1.
func (a Area) Sign() int { return a.value.Sign() }

// Cmp is -1, 0 or +1 as a is less than, equal to or greater than b.
func (a Area) Cmp(b Area) int { return a.value.Cmp(b.value) }

// Big is the area as an arbitrary-precision integer.
func (a Area) Big() *big.Int { return a.value.Big() }

// String is the area in decimal.
func (a Area) String() string { return a.Big().String() }

// Int64 is the area and true when it fits an int64.
func (a Area) Int64() (int64, bool) { return a.value.Int64() }

// Saturated is the area clamped to the int64 range: the value of an int64 field kept for
// callers that read areas before they could pass 64 bits.
func (a Area) Saturated() int64 {
	if value, fits := a.Int64(); fits {
		return value
	}
	if a.Sign() < 0 {
		return math.MinInt64
	}
	return math.MaxInt64
}

// maxExactFloat is the largest integer below which every integer is a float64.
const maxExactFloat = 1 << 53

// Ratio is a / of, the float64 nearest the exact quotient, as a division of two integers
// rounds it once: both are exact floats below 2^53, so one division rounds once; past it the
// quotient is rounded from the exact rational. of must be positive. O(1) below 2^53.
func (a Area) Ratio(of Area) float64 {
	numerator, numeratorFits := a.Int64()
	denominator, denominatorFits := of.Int64()
	if numeratorFits && denominatorFits && numerator < maxExactFloat && numerator > -maxExactFloat &&
		denominator < maxExactFloat {
		return float64(numerator) / float64(denominator)
	}
	quotient, _ := new(big.Rat).SetFrac(a.Big(), of.Big()).Float64()
	return quotient
}

// Scaled is floor(a x numerator / denominator) for a non-negative area and 0 <= numerator <=
// denominator, without a product past 128 bits: a support ratio carried in fixed point
// applied to a base. O(1), no allocation.
func (a Area) Scaled(numerator, denominator int64) Area {
	quotient := a.value.QuoSmall(uint64(denominator))
	remainder := a.value.Sub(quotient.Mul64(denominator))
	return Area{quotient.Mul64(numerator).Add(remainder.Mul64(numerator).QuoSmall(uint64(denominator)))}
}
