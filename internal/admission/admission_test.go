package admission

import (
	"math"
	"math/big"
	"testing"

	"github.com/packvium/packvium-go/domain"
)

func refusalOf(t *testing.T, err error) *domain.InvalidRequestError {
	t.Helper()
	refusal, ok := err.(*domain.InvalidRequestError)
	if !ok {
		t.Fatalf("want an *InvalidRequestError, got %v", err)
	}
	return refusal
}

func TestEachCeilingAdmitsItselfAndRefusesOneMore(t *testing.T) {
	one := big.NewInt(1)
	maxLength, maxWeight := int64(1)<<53-1, int64(math.MaxInt64)
	if err := Length(big.NewInt(maxLength), "/l"); err != nil {
		t.Errorf("2^53 - 1 ticks refused: %v", err)
	}
	if refusal := refusalOf(t, Length(new(big.Int).Add(big.NewInt(maxLength), one), "/l")); refusal.Field != "/l" ||
		refusal.Detail != "must be at most 9007199254740991 ticks" {
		t.Errorf("2^53 ticks: %+v", refusal)
	}
	if err := Weight(big.NewInt(maxWeight), "/w"); err != nil {
		t.Errorf("2^63 - 1 ticks refused: %v", err)
	}
	refusalOf(t, Weight(new(big.Int).Add(big.NewInt(maxWeight), one), "/w"))
	if err := TotalWeight(big.NewInt(maxWeight-5), big.NewInt(5)); err != nil {
		t.Errorf("a total of 2^63 - 1 ticks refused: %v", err)
	}
	if refusal := refusalOf(t, TotalWeight(big.NewInt(maxWeight-5), big.NewInt(6))); refusal.Field != "/items" {
		t.Errorf("a total past 2^63 - 1: %+v", refusal)
	}
}

func TestTheUnitsCeilingAdmitsAMillionAndStopsAtTheFirstQuantityPastIt(t *testing.T) {
	if err := TotalItemUnits([]int64{999999, 1}); err != nil {
		t.Errorf("a million units refused: %v", err)
	}
	refusal := refusalOf(t, TotalItemUnits([]int64{600000, 400001, math.MaxInt64}))
	if refusal.Reason != "above_maximum" || refusal.Field != "/items" ||
		refusal.Detail != "must hold at most 1000000 units in all" {
		t.Errorf("a million and one units: %+v", refusal)
	}
}

func TestABoxIsHeldSideBySideThenByWhatItEncloses(t *testing.T) {
	if err := Box([3]int64{10_000_000_000, 10_000_000_000, 10_000_000_000}, "/b"); err != nil {
		t.Errorf("10^30 cubic ticks refused: %v", err)
	}
	if refusal := refusalOf(t, Box([3]int64{10_000_000_000, 10_000_000_000, 10_000_000_001}, "/b")); refusal.Field != "/b" ||
		refusal.Detail != "must enclose at most 10^30 cubic ticks" {
		t.Errorf("past 10^30 cubic ticks: %+v", refusal)
	}
	if refusal := refusalOf(t, Box([3]int64{1, 1 << 53, 1}, "/b")); refusal.Field != "/b/width" {
		t.Errorf("a side past 2^53 - 1: %+v", refusal)
	}
}

func TestTheMoneySumOpensTheDearestContainersFirst(t *testing.T) {
	ceiling := int64(1)<<53 - 1
	quantity := func(value int64) *int64 { return &value }
	money := func(count *int64, cost, landed int64) ContainerMoney {
		return ContainerMoney{Quantity: count, CostMinor: big.NewInt(cost), LandedMinor: big.NewInt(landed)}
	}
	// Three items: one dear box, then the two cheaper ones a quantity of 2 allows.
	atCeiling := []ContainerMoney{money(quantity(2), ceiling/4, 0), money(quantity(1), ceiling-2*(ceiling/4), 0)}
	if err := TotalMoney(big.NewInt(3), atCeiling); err != nil {
		t.Errorf("a sum of 2^53 - 1 refused: %v", err)
	}
	pastCeiling := []ContainerMoney{money(quantity(2), ceiling/4, 0), money(quantity(1), ceiling-2*(ceiling/4)+1, 0)}
	if refusal := refusalOf(t, TotalMoney(big.NewInt(3), pastCeiling)); refusal.Field != "/containers" ||
		refusal.Detail != "must cost at most 9007199254740991 minor units in all across the containers the items can open" {
		t.Errorf("a sum of 2^53: %+v", refusal)
	}
	// Fewer items than containers: only as many open as there are items.
	if err := TotalMoney(big.NewInt(1), []ContainerMoney{money(nil, ceiling, ceiling)}); err != nil {
		t.Errorf("one item in an unlimited type priced at the ceiling refused: %v", err)
	}
	if refusal := refusalOf(t, TotalMoney(big.NewInt(2), []ContainerMoney{money(nil, 1, ceiling)})); refusal.Detail !=
		"must bill at most 9007199254740991 minor units in all across the containers the items can open" {
		t.Errorf("two landed charges at the ceiling: %+v", refusal)
	}
	// Cost is checked first, and a quantity of 2^53 - 1 times a price never wraps.
	both := []ContainerMoney{money(quantity(ceiling), ceiling, ceiling)}
	if refusal := refusalOf(t, TotalMoney(big.NewInt(ceiling), both)); refusal.Detail[:9] != "must cost" {
		t.Errorf("cost and landed both past the ceiling: %+v", refusal)
	}
}

func TestTheTopBracketIsTheDearestPriceOrMinimumWithTheSurchargeRoundedUp(t *testing.T) {
	for _, c := range []struct {
		prices            []int64
		minimum, permille int64
		want              int64
	}{{nil, 500, 10, 0}, {[]int64{100, 300}, 0, 0, 300}, {[]int64{100}, 250, 0, 250}, {[]int64{1000}, 0, 1, 1001},
		{[]int64{999}, 0, 1, 1000}, {[]int64{1001}, 0, 1, 1003}} {
		if got := TopBracketLandedMinor(c.prices, c.minimum, c.permille); got.Cmp(big.NewInt(c.want)) != 0 {
			t.Errorf("%v, minimum %d, %d permille: got %s, want %d", c.prices, c.minimum, c.permille, got, c.want)
		}
	}
}

func TestTheBilledWeightOpensTheDearestContainersFirstOnTheLargestBoxACarrierMeasures(t *testing.T) {
	const millimetre = int64(16000)
	terms := BillingTerms{Divisor: 1, LengthUnit: "mm", WeightUnit: "lb"}
	cube := func(count *int64, sideMM int64) ContainerBilled {
		side := sideMM * millimetre
		return ContainerBilled{Quantity: count, Inner: [3]int64{side, side, side}}
	}
	one, three := int64(1), int64(3)
	if err := TotalBilledWeight(big.NewInt(1), new(big.Int), terms, []ContainerBilled{cube(&one, 1000)}); err != nil {
		t.Errorf("a 1000 mm cube refused: %v", err)
	}
	refusal := refusalOf(t, TotalBilledWeight(big.NewInt(1), new(big.Int), terms, []ContainerBilled{cube(&one, 2000)}))
	if refusal.Reason != "above_maximum" || refusal.Field != "/containers" || refusal.Detail !=
		"must bill at most 9223372036854775807 weight ticks in all across the containers the items can open" {
		t.Errorf("a 2000 mm cube: %+v", refusal)
	}
	refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), terms, []ContainerBilled{cube(&three, 1000)}))
	outer := [3]int64{1400 * millimetre, 1400 * millimetre, 1400 * millimetre}
	widened := cube(&one, 1000)
	widened.Outer = &outer
	refusalOf(t, TotalBilledWeight(big.NewInt(1), new(big.Int), terms, []ContainerBilled{widened}))
	overhanging := cube(&one, 1000)
	overhanging.OverhangLength, overhanging.OverhangWidth = 300*millimetre, 300*millimetre
	refusalOf(t, TotalBilledWeight(big.NewInt(1), new(big.Int), terms, []ContainerBilled{overhanging}))
}

func TestOnlyABillingObjectiveBesideADivisorBillsDimensionalWeight(t *testing.T) {
	divisor := int64(1)
	for objective, want := range map[string]bool{"shipping_cost": true, "lowest_landed_cost": true, "default": false, "": false} {
		if got := BillsDimensionalWeight(objective, &divisor); got != want {
			t.Errorf("%q: got %v", objective, got)
		}
	}
	if BillsDimensionalWeight("shipping_cost", nil) {
		t.Error("a billing objective with no divisor bills nothing")
	}
}
