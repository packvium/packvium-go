// Package admission holds the size and weight ceilings every engine admits a request under,
// shared by the JSON rules and the rules a request built from objects is held to, so both
// refuse a value past a ceiling with one reason, field and message.
package admission

import (
	"math"
	"math/big"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/canonicaljson"
)

// The ceilings. A length is a tick count every engine holds exactly, JavaScript's Number
// included; a box encloses no more than the bound path can sum; a weight, and every item's
// weight times its quantity plus the heaviest tare, fit a signed 64-bit integer, which is how
// a container's payload is added.
var (
	MaxLengthTicks  = big.NewInt(canonicaljson.MaxExactMagnitude)
	MaxWeightTicks  = big.NewInt(math.MaxInt64)
	maxVolumeTicks3 = new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)
)

var sides = []string{"length", "width", "height"}

// AboveCeiling is the refusal of a measure past its ceiling.
func AboveCeiling(field string, ceiling *big.Int) error {
	return domain.NewInvalidRequestError("above_maximum", field, "must be at most "+ceiling.String()+" ticks")
}

// Length holds a length's ticks to MaxLengthTicks. O(1).
func Length(ticks *big.Int, field string) error {
	if ticks.Cmp(MaxLengthTicks) > 0 {
		return AboveCeiling(field, MaxLengthTicks)
	}
	return nil
}

// Weight holds a weight's ticks to MaxWeightTicks. O(1).
func Weight(ticks *big.Int, field string) error {
	if ticks.Cmp(MaxWeightTicks) > 0 {
		return AboveCeiling(field, MaxWeightTicks)
	}
	return nil
}

// Enclosure holds what a box's sides enclose to 10^30 cubic ticks. O(1).
func Enclosure(ticks [3]*big.Int, where string) error {
	volume := new(big.Int).Mul(ticks[0], ticks[1])
	if volume.Mul(volume, ticks[2]).Cmp(maxVolumeTicks3) > 0 {
		return domain.NewInvalidRequestError("above_maximum", where, "must enclose at most 10^30 cubic ticks")
	}
	return nil
}

// Box holds a box's sides, as the request spells them, to the ceilings: each side, then what
// they enclose. O(1).
func Box(sideTicks [3]int64, where string) error {
	var ticks [3]*big.Int
	for axis, side := range sides {
		ticks[axis] = big.NewInt(sideTicks[axis])
		if err := Length(ticks[axis], where+domain.Pointer(side)); err != nil {
			return err
		}
	}
	return Enclosure(ticks, where)
}

// TotalWeight holds every item's weight times its quantity, plus the heaviest tare, to
// MaxWeightTicks: no container's gross weight can pass it. O(1).
func TotalWeight(items, heaviestTare *big.Int) error {
	if new(big.Int).Add(items, heaviestTare).Cmp(MaxWeightTicks) > 0 {
		return domain.NewInvalidRequestError("above_maximum", "/items",
			"must weigh at most "+MaxWeightTicks.String()+" ticks in all, with the heaviest tare")
	}
	return nil
}
