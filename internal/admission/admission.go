// Package admission holds the size and weight ceilings every engine admits a request under,
// shared by the JSON rules and the rules a request built from objects is held to, so both
// refuse a value past a ceiling with one reason, field and message.
package admission

import (
	"math"
	"math/big"
	"sort"
	"strconv"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/canonicaljson"
	"github.com/packvium/packvium-go/units"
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

// MaxItemUnits caps the request's units in all: every engine solves one instance per unit and
// lists each unpacked one, so the cap sits where every engine can still answer (owner decision,
// 2026-12-16).
const MaxItemUnits = 1000000

// TotalItemUnits holds the items' quantities in all to MaxItemUnits, before any solver makes
// one instance per unit. It stops at the first quantity that passes it, so the running total
// never leaves an int64. O(items).
func TotalItemUnits(quantities []int64) error {
	total := int64(0)
	for _, quantity := range quantities {
		total += quantity
		if total > MaxItemUnits {
			return domain.NewInvalidRequestError("above_maximum", "/items",
				"must hold at most "+strconv.Itoa(MaxItemUnits)+" units in all")
		}
	}
	return nil
}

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

// LargestBoxTare is what the largest box a machine cuts weighs empty: the declared tare plus
// its board at rate ticks per square metre, rounded up. Weight grows with every side, so the
// machine maximum bounds every box it cuts. O(1).
func LargestBoxTare(rate, declaredTare int64, largest [3]int64) *big.Int {
	tare := domain.PerSquareMetre(rate, domain.SurfaceArea(largest))
	return tare.Add(tare, big.NewInt(declaredTare))
}

// TotalWeight holds every item's weight times its quantity, plus the heaviest tare, to
// MaxWeightTicks: no container's gross weight can pass it. A made-to-measure container's tare is
// its largest box's. O(1).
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
	if TopBracketLandedMinor(prices, minimumCharge, surchargePermille).Cmp(MaxLengthTicks) > 0 {
		return domain.NewInvalidRequestError("above_maximum", where, "must price its top bracket at most "+
			MaxLengthTicks.String()+" minor units with the fuel surcharge")
	}
	return nil
}

// TopBracketLandedMinor is the most one container on a rate table can be billed: its dearest
// bracket or its minimum charge, whichever is larger, plus the fuel surcharge rounded up,
// exactly. A table with no prices bills nothing, 0. The surcharge is never negative here: the
// rules refuse a negative one first. O(prices).
func TopBracketLandedMinor(prices []int64, minimumCharge, surchargePermille int64) *big.Int {
	if len(prices) == 0 {
		return new(big.Int)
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
	return surcharge.Add(surcharge, big.NewInt(base))
}

// ContainerMoney is what one container type can add to a packing score's money: how many
// may open (nil for no limit), the dearest box it can be, and the most its rate table can
// bill one of it (0 for no table).
type ContainerMoney struct {
	Quantity    *int64
	CostMinor   *big.Int
	LandedMinor *big.Int
}

// moneyTerm is one of the two sums TotalMoney holds to the ceiling, with the words its
// refusal uses.
type moneyTerm struct {
	of   func(ContainerMoney) *big.Int
	verb string
}

var moneyTerms = []moneyTerm{
	{func(container ContainerMoney) *big.Int { return container.CostMinor }, "must cost"},
	{func(container ContainerMoney) *big.Int { return container.LandedMinor }, "must bill"},
}

// TotalMoney holds the most money the containers itemCount items can open could sum to in a
// packing score to 2^53 - 1 minor units: container cost first, then the landed charge. An
// opened container holds at least one item, so at most itemCount open; the dearest types fill
// that count first, each up to its quantity. The bound reads only the request, so whether a
// request is refused never depends on which packing an engine found. The sums are exact, so
// no quantity overflows them. O(c log c) for c container types.
func TotalMoney(itemCount *big.Int, containers []ContainerMoney) error {
	for _, term := range moneyTerms {
		if mostMoney(itemCount, containers, term.of).Cmp(MaxLengthTicks) > 0 {
			return domain.NewInvalidRequestError("above_maximum", "/containers", term.verb+" at most "+
				MaxLengthTicks.String()+" minor units in all across the containers the items can open")
		}
	}
	return nil
}

// mostMoney opens the dearest container types first, each up to its quantity, until every
// item has a container of its own, and sums what they cost by `money`. O(c log c).
func mostMoney(itemCount *big.Int, containers []ContainerMoney, money func(ContainerMoney) *big.Int) *big.Int {
	dearestFirst := append([]ContainerMoney(nil), containers...)
	sort.SliceStable(dearestFirst, func(left, right int) bool {
		return money(dearestFirst[left]).Cmp(money(dearestFirst[right])) > 0
	})
	remaining, total := new(big.Int).Set(itemCount), new(big.Int)
	for _, container := range dearestFirst {
		if remaining.Sign() <= 0 {
			break
		}
		opened := new(big.Int).Set(remaining)
		if container.Quantity != nil && big.NewInt(*container.Quantity).Cmp(remaining) < 0 {
			opened.SetInt64(*container.Quantity)
		}
		total.Add(total, new(big.Int).Mul(opened, money(container)))
		remaining.Sub(remaining, opened)
	}
	return total
}

// BillingTerms are how a billing objective turns a box into weight: the divisor of its
// dimensional weight, the units that weight is written in, and the limit on the containers a
// packing may open (nil for none).
type BillingTerms struct {
	Divisor       int64
	LengthUnit    string
	WeightUnit    string
	MaxContainers *int64
}

// ContainerBilled is a container type as the billed weight ceiling reads it, all in ticks: how
// many may open (nil for no limit), its inner box, its declared outer box (nil for none), its
// pallet overhang limit (zero without one) and its tare.
type ContainerBilled struct {
	Quantity       *int64
	Inner          [3]int64
	Outer          *[3]int64
	OverhangLength int64
	OverhangWidth  int64
	Tare           int64
}

// BillsDimensionalWeight is whether an objective bills a container at its dimensional weight:
// a shipping or landed cost objective beside a divisor.
func BillsDimensionalWeight(objective string, divisor *int64) bool {
	return divisor != nil && (objective == "shipping_cost" || objective == "lowest_landed_cost")
}

// billed is the most one container of the type can bill: the dimensional weight of the
// largest box a carrier can measure, rounded down as the objective rounds it, plus its tare.
// The product of three sides can pass 64 bits, so it is taken exactly. O(1).
func (container ContainerBilled) billed(terms BillingTerms) *big.Int {
	lengthTicks, _ := units.LengthUnitTicks(terms.LengthUnit)
	weightTicks, _ := units.WeightUnitTicks(terms.WeightUnit)
	box := [3]int64{container.Inner[0] + 2*container.OverhangLength,
		container.Inner[1] + 2*container.OverhangWidth, container.Inner[2]}
	volume := big.NewInt(1)
	for axis, side := range box {
		if container.Outer != nil && container.Outer[axis] > side {
			side = container.Outer[axis]
		}
		volume.Mul(volume, big.NewInt(side))
	}
	volume.Mul(volume, big.NewInt(weightTicks))
	scale := new(big.Int).Exp(big.NewInt(lengthTicks), big.NewInt(3), nil)
	scale.Mul(scale, big.NewInt(terms.Divisor))
	volume.Quo(volume, scale)
	return volume.Add(volume, big.NewInt(container.Tare))
}

// TotalBilledWeight holds the most weight a billing score can sum to MaxWeightTicks: every
// item's weight once, plus what the containers the items can open could bill. An opened
// container holds at least one item, so at most itemCount open, and at most terms.MaxContainers
// when the request sets one; the dearest types fill that count first, each up to its quantity.
// The bound reads only the request, so whether a request is refused never depends on which
// packing an engine found. The sums are exact, so no quantity overflows them. O(c log c) for c
// container types, O(1) extra space for the limit.
func TotalBilledWeight(itemCount, itemWeight *big.Int, terms BillingTerms, containers []ContainerBilled) error {
	type billedType struct {
		quantity *int64
		billed   *big.Int
	}
	types := make([]billedType, len(containers))
	for index, container := range containers {
		types[index] = billedType{container.Quantity, container.billed(terms)}
	}
	sort.SliceStable(types, func(left, right int) bool { return types[left].billed.Cmp(types[right].billed) > 0 })
	remaining, total := new(big.Int).Set(itemCount), new(big.Int).Set(itemWeight)
	if terms.MaxContainers != nil && big.NewInt(*terms.MaxContainers).Cmp(remaining) < 0 {
		remaining.SetInt64(*terms.MaxContainers)
	}
	for _, kind := range types {
		if remaining.Sign() <= 0 {
			break
		}
		opened := new(big.Int).Set(remaining)
		if kind.quantity != nil && big.NewInt(*kind.quantity).Cmp(remaining) < 0 {
			opened.SetInt64(*kind.quantity)
		}
		total.Add(total, new(big.Int).Mul(opened, kind.billed))
		remaining.Sub(remaining, opened)
	}
	if total.Cmp(MaxWeightTicks) > 0 {
		return domain.NewInvalidRequestError("above_maximum", "/containers", "must bill at most "+
			MaxWeightTicks.String()+" weight ticks in all across the containers the items can open")
	}
	return nil
}
