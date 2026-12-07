package algorithm

import (
	"math/big"
	"sort"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/units"
)

// The bounds of the two billed objectives. shipping_cost ranks by summed billed weight and
// lowest_landed_cost by the summed carrier charge, both second after the unpacked count; each
// needs the configuration's dimensional-weight divisor and units as well as the request.

const (
	billedWeightTerm = "billed_weight"
	landedChargeTerm = "landed_charge"
	shippingCost     = "shipping_cost"
)

// Billing is what a carrier can bill one container of a type, at the least. Tare and
// Dimensional are weight ticks: an opened container is billed max(tare + payload,
// dimensional), so max(tare, dimensional) is its floor whatever it carries. Brackets is its
// rate table, each bracket's upper bound in weight ticks with the charge it bills there, the
// minimum charge and fuel surcharge applied; empty where the objective prices nothing.
type Billing struct {
	Tare        int64
	Dimensional *big.Int
	Brackets    []BilledBracket
}

// BilledBracket is one rate-table bracket: the heaviest weight it prices, in ticks, and its
// charge in minor units, nil where the table prices nothing there.
type BilledBracket struct {
	Bound  *big.Int
	Charge *int64
}

func (b Billing) floor() *big.Int {
	tare := big.NewInt(b.Tare)
	if b.Dimensional.Cmp(tare) > 0 {
		return b.Dimensional
	}
	return tare
}

// boundWithheld is a billed objective whose inventory cannot carry, at any price it lists, a
// packing that attains the unpacked-count bound; no answer is compared against a bound then,
// so none is stated.
type boundWithheld struct{ reason string }

func (e *boundWithheld) Error() string { return e.reason }

// isBilled reports whether an objective's own key is what a carrier bills.
func isBilled(objective string) bool {
	return objective == shippingCost || objective == LandedCostObjective
}

// ObjectiveBoundForConfig is ObjectiveBoundFor in the configuration's objective, with what a
// carrier bills read from its dimensional-weight divisor and units, so shipping_cost and
// lowest_landed_cost state a bound too; nil where none is stated, which for a billed
// objective includes a configuration without a divisor and an inventory that cannot carry a
// packing attaining the unpacked-count bound at any price it lists. O(n log n + c b log(c b))
// for b brackets per type.
func ObjectiveBoundForConfig(instances []domain.ItemInstance, containers []*domain.Container,
	cfg *config.PackingConfig) []int64 {
	objective := cfg.Objective()
	if !isBilled(objective) {
		return ObjectiveBoundFor(instances, containers, objective)
	}
	for _, container := range containers {
		if container.MadeToMeasure() != nil {
			return nil
		}
	}
	billings, ok := billingFor(containers, cfg)
	if !ok {
		return nil
	}
	valued, normalisedContainers, floors := normalise(instances, containers)
	return billedBoundFrom(valued, normalisedContainers, floors, objective, billings)
}

// billingFor is each type's Billing. A rigid container is billed on its declared outer size,
// else its declared inner one; a pallet whose load overhangs is billed larger per side, never
// smaller, and dimensional weight only grows with each side, so the declared size is a floor.
// A bag is billed on the package its contents make, which can be smaller than declared, so
// its floor is 0. False without a divisor. O(c b).
func billingFor(containers []*domain.Container, cfg *config.PackingConfig) ([]Billing, bool) {
	divisor := cfg.DimensionalWeightDivisor()
	if divisor == nil {
		return nil, false
	}
	landed := cfg.Objective() == LandedCostObjective
	billings := make([]Billing, len(containers))
	for index, container := range containers {
		dimensional := new(big.Int)
		if !container.IsFlatBag() {
			declared := container.DeclaredInner()
			if outer := container.OuterDimensions(); outer != nil {
				declared = *outer
			}
			exact, err := declared.ExactDimensionalWeight(*divisor, cfg.DimensionalWeightLengthUnit(),
				cfg.DimensionalWeightWeightUnit())
			if err != nil {
				refuse(err)
			}
			dimensional = exact
		}
		billings[index] = Billing{Tare: container.TareWeight().Ticks(), Dimensional: dimensional}
		if landed {
			billings[index].Brackets = bracketsOf(container.RateTable())
		}
	}
	return billings, true
}

// bracketsOf is a rate table as (bound in weight ticks, charge); the charge at a bracket's
// bound is that bracket's charge, since the bound is the heaviest weight it prices.
func bracketsOf(table *domain.RateTable) []BilledBracket {
	if table == nil {
		return nil
	}
	brackets := make([]BilledBracket, 0, len(table.WeightBracketsG()))
	for _, grams := range table.WeightBracketsG() {
		bracket := BilledBracket{Bound: new(big.Int).Mul(big.NewInt(grams), big.NewInt(units.TicksPerG))}
		if charge, priced := table.ChargeMinorOrNone(grams); priced {
			bracket.Charge = &charge
		}
		brackets = append(brackets, bracket)
	}
	return brackets
}

// billedBoundFrom is the bound in a billed objective's score order, nil where a ceiling or
// an unpriceable inventory withholds it.
func billedBoundFrom(instances []ValuedInstance, containers []NormalisedContainer, floors []*big.Int,
	objective string, billings []Billing) []int64 {
	order := objectiveOrders[objective]
	return withheldOnOverflow(func() []int64 {
		vector := boundsFrom(unvalued(instances), containers, floors)
		bound := make([]int64, len(order))
		for index, key := range order {
			if key.term == "" {
				bound[index] = vector[key.position]
				continue
			}
			bound[index] = billedTerm(key.term, instances, containers, billings, vector[0], vector[1])
		}
		return bound
	})
}

// billedTerm is the billed key, conditional on the unpacked and container counts before it:
// it holds for every packing that leaves exactly unpacked instances behind, which opens at
// least opened containers. Each sorts the n weights once, so the bound stays O(n log n) plus
// the per-type work.
func billedTerm(term string, instances []ValuedInstance, containers []NormalisedContainer, billings []Billing,
	unpacked, opened int64) int64 {
	weights := make([]int64, len(instances))
	volumes := make([]*big.Int, len(instances))
	nests := false
	for index, instance := range instances {
		weights[index], volumes[index] = instance.Weight, instance.Volume
		nests = nests || instance.Shrinks
	}
	sort.Slice(weights, func(i, j int) bool { return weights[i] < weights[j] })
	if term == billedWeightTerm {
		return billedWeightBound(weights, billings, containers, unpacked, opened)
	}
	sort.Slice(volumes, func(i, j int) bool { return volumes[i].Cmp(volumes[j]) < 0 })
	return landedChargeBound(weights, volumes, nests, billings, containers, unpacked, opened)
}

// inventoryValue is one type's value with its inventory, nil for unlimited.
type inventoryValue struct {
	value    *big.Int
	quantity *int64
}

// smallestFromInventory is the sum of the count smallest of {value repeated quantity}, or nil
// when the inventory holds fewer. Sorting the types and taking min(quantity, still needed) of
// each is the opening-cost bound's rule, O(c log c), without building the multiset.
func smallestFromInventory(values []inventoryValue, count int64) *big.Int {
	ordered := append([]inventoryValue(nil), values...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].value.Cmp(ordered[j].value) < 0 })
	total, needed := new(big.Int), count
	for _, entry := range ordered {
		if needed == 0 {
			break
		}
		taken := needed
		if entry.quantity != nil && *entry.quantity < needed {
			taken = *entry.quantity
		}
		total.Add(total, new(big.Int).Mul(entry.value, big.NewInt(taken)))
		needed -= taken
	}
	if needed > 0 {
		return nil
	}
	return total
}

// billedWeightBound is shipping_cost's second key, summed billed weight in ticks. A packing
// that leaves exactly unpacked behind opens at least opened containers and carries at least
// the lightest n - unpacked instances. Each opened container is billed max(tare + payload,
// dimensional), at least its floor, and a sum of maxima is at least either sum on its own, so
// the two can be taken over different types. Every term is non-negative, so opening more
// only adds. weights is ascending. O(c log c + n).
func billedWeightBound(weights []int64, billings []Billing, containers []NormalisedContainer,
	unpacked, opened int64) int64 {
	if opened == 0 {
		return 0
	}
	floorValues := make([]inventoryValue, len(billings))
	tareValues := make([]inventoryValue, len(billings))
	for index, billing := range billings {
		floorValues[index] = inventoryValue{billing.floor(), containers[index].Quantity}
		tareValues[index] = inventoryValue{big.NewInt(billing.Tare), containers[index].Quantity}
	}
	floors, tares := smallestFromInventory(floorValues, opened), smallestFromInventory(tareValues, opened)
	if floors == nil || tares == nil {
		refuse(&boundWithheld{"the inventory holds fewer containers than must be opened"})
	}
	carried := tares.Add(tares, sumInt64s(weights[:int64(len(weights))-unpacked]))
	if floors.Cmp(carried) > 0 {
		return guardOutput(floors, "billed weight")
	}
	return guardOutput(carried, "billed weight")
}

// offer is one reachable bracket of one type: its charge, what a container billed in it can
// carry (weight or instances), and the type's inventory.
type offer struct {
	cost, capacity *big.Int
	quantity       *int64
}

// landedChargeBound is lowest_landed_cost's second key, the summed carrier charge in minor
// units. Every opened container is billed in exactly one bracket and pays its charge. A
// container in bracket (bound, charge) weighs at most bound, so it is reachable only when its
// floor is within it, carries at most bound - tare of payload (and its max_payload), and at
// most as many instances as the lightest-first count under that payload, its usable volume
// and max_items. Three relaxations of that assignment hold, and the largest is the bound: the
// cheapest reachable charge per container over opened containers; the least cost covering
// the placed weight; the least cost covering the placed count. Prices need not rise with
// weight, which is why a bracket is chosen rather than read off the floor. A type no bracket
// prices offers nothing. weights and volumes are ascending. O(c b log n + c b log(c b)).
func landedChargeBound(weights []int64, volumes []*big.Int, nests bool, billings []Billing,
	containers []NormalisedContainer, unpacked, opened int64) int64 {
	placed := int64(len(weights)) - unpacked
	if opened == 0 || placed == 0 {
		return 0
	}
	payloadPrefix := prefixSums(bigInts(weights))
	var volumePrefix []*big.Int
	if !nests {
		volumePrefix = prefixSums(volumes)
	}
	var cheapest []inventoryValue
	var byWeight, byItems []offer
	for index, billing := range billings {
		container, floor := containers[index], billing.floor()
		var least *big.Int
		for _, bracket := range billing.Brackets {
			if bracket.Charge == nil || floor.Cmp(bracket.Bound) > 0 {
				continue
			}
			charge := big.NewInt(*bracket.Charge)
			if least == nil || charge.Cmp(least) < 0 {
				least = charge
			}
			carried := new(big.Int).Sub(bracket.Bound, big.NewInt(billing.Tare))
			if container.Payload != nil && big.NewInt(*container.Payload).Cmp(carried) < 0 {
				carried = big.NewInt(*container.Payload)
			}
			count := fitPrefix(payloadPrefix, carried)
			if volumePrefix != nil {
				count = minInt64(count, fitPrefix(volumePrefix, container.Usable))
			}
			if container.MaxItems != nil {
				count = minInt64(count, *container.MaxItems)
			}
			byWeight = append(byWeight, offer{charge, carried, container.Quantity})
			byItems = append(byItems, offer{charge, big.NewInt(count), container.Quantity})
		}
		if least != nil {
			cheapest = append(cheapest, inventoryValue{least, container.Quantity})
		}
	}
	byCount := smallestFromInventory(cheapest, opened)
	weightCover := cover(byWeight, payloadPrefix[placed-1])
	itemCover := cover(byItems, big.NewInt(placed))
	if byCount == nil || weightCover == nil || itemCover == nil {
		refuse(&boundWithheld{"no priceable inventory carries a packing that attains L0"})
	}
	largest := byCount
	for _, term := range []*big.Int{weightCover, itemCover} {
		if term.Cmp(largest) > 0 {
			largest = term
		}
	}
	return guardOutput(largest, "landed charge")
}

func prefixSums(ascending []*big.Int) []*big.Int {
	totals := make([]*big.Int, len(ascending))
	running := new(big.Int)
	for index, value := range ascending {
		running = new(big.Int).Add(running, value)
		totals[index] = running
	}
	return totals
}

// fitPrefix is how many prefix sums are at most capacity, by binary search: O(log n).
func fitPrefix(prefix []*big.Int, capacity *big.Int) int64 {
	return int64(sort.Search(len(prefix), func(index int) bool { return prefix[index].Cmp(capacity) > 0 }))
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// cover is the least cost covering need units from the offers, taken fractionally and
// rounded up, or nil when they cannot cover it. A fractional covering problem with one
// constraint is solved exactly by taking offers in order of cost per unit; only the last is
// taken in part, so the cost is an integer plus one ceiling and no fraction is carried.
// Offers of equal cost per unit give the same total in either order. Each offer is limited by
// its type's whole inventory, which only weakens the bound. O(k log k) for k offers.
func cover(offers []offer, need *big.Int) *big.Int {
	if need.Sign() <= 0 {
		return new(big.Int)
	}
	var ranked []offer
	for _, candidate := range offers {
		if candidate.capacity.Sign() > 0 {
			ranked = append(ranked, candidate)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		left := new(big.Int).Mul(ranked[i].cost, ranked[j].capacity)
		return left.Cmp(new(big.Int).Mul(ranked[j].cost, ranked[i].capacity)) < 0
	})
	total, remaining := new(big.Int), new(big.Int).Set(need)
	for _, candidate := range ranked {
		if candidate.quantity == nil ||
			new(big.Int).Mul(big.NewInt(*candidate.quantity), candidate.capacity).Cmp(remaining) >= 0 {
			share := ceilDivBig(new(big.Int).Mul(candidate.cost, remaining), candidate.capacity)
			return total.Add(total, share)
		}
		quantity := big.NewInt(*candidate.quantity)
		total.Add(total, new(big.Int).Mul(candidate.cost, quantity))
		remaining.Sub(remaining, new(big.Int).Mul(candidate.capacity, quantity))
	}
	return nil
}
