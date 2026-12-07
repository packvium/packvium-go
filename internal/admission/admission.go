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

// PalletFrame holds the widened frame a pallet with an overhang limit is packed in to the same
// ceiling as any box: each side, then what they enclose. The sides are exact, so a frame
// past the 64-bit range is refused, never wrapped. O(1).
func PalletFrame(inner [3]*big.Int, overhangX, overhangY *big.Int, where string) error {
	frame := [3]*big.Int{
		new(big.Int).Add(inner[0], new(big.Int).Lsh(overhangX, 1)),
		new(big.Int).Add(inner[1], new(big.Int).Lsh(overhangY, 1)),
		inner[2],
	}
	for axis, side := range sides {
		if err := Length(frame[axis], where+domain.Pointer(side)); err != nil {
			return err
		}
	}
	return Enclosure(frame, where)
}

// CurrencyCode holds a currency to the ISO 4217 shape, three ASCII capitals, with no code
// list: the engines never convert, so a code they do not know is still one they can echo.
// O(1).
func CurrencyCode(value interface{}, field string) error {
	code, ok := value.(string)
	if !ok {
		return domain.NewInvalidRequestError("wrong_type", field, "must be a string")
	}
	valid := len(code) == 3
	for index := 0; valid && index < len(code); index++ {
		valid = code[index] >= 'A' && code[index] <= 'Z'
	}
	if !valid {
		return domain.NewInvalidRequestError("invalid_value", field, "must be three capital letters (ISO 4217)")
	}
	return nil
}

// RateTableCurrency holds a rate table's currency to the request's: a table priced in
// another one would be ranked as though its minor units were the request's. O(1).
func RateTableCurrency(value interface{}, field string, currency *string) error {
	if err := CurrencyCode(value, field); err != nil {
		return err
	}
	if currency == nil {
		return domain.NewInvalidRequestError("missing_field", "/currency",
			"is required when a rate_table declares a currency")
	}
	if value.(string) != *currency {
		return domain.NewInvalidRequestError("not_allowed", field,
			"must equal the request currency "+canonicaljson.Spelling(*currency))
	}
	return nil
}

// TopBracketLanded holds a rate table's dearest bracket, its minimum charge and fuel
// surcharge included, to 2^53 - 1 minor units: the largest amount every engine and every JSON
// reader holds exactly. It is the arithmetic the table bills with, so no bracket it can bill
// passes the ceiling; the product with the surcharge is taken exactly, never in 64 bits. A
// table with no prices is left to the other rules. O(prices).
func TopBracketLanded(prices []int64, minimumCharge, surchargePermille int64, where string) error {
	if len(prices) == 0 {
		return nil
	}
	base := minimumCharge
	for _, price := range prices {
		if price > base {
			base = price
		}
	}
	surcharge := new(big.Int).Mul(big.NewInt(base), big.NewInt(surchargePermille))
	surcharge.Add(surcharge, big.NewInt(999))
	surcharge.Quo(surcharge, big.NewInt(1000))
	landed := surcharge.Add(surcharge, big.NewInt(base))
	if landed.Cmp(MaxLengthTicks) > 0 {
		return domain.NewInvalidRequestError("above_maximum", where, "must price its top bracket at most "+
			MaxLengthTicks.String()+" minor units with the fuel surcharge")
	}
	return nil
}
