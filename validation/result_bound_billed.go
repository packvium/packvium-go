package validation

import (
	"math/big"
	"sort"
)

// The billed key of shipping_cost and lowest_landed_cost, recomputed from the request alone and
// sharing nothing with the engine's bound. Each opened container bills at least
// max(tare, dimensional) -- the dimensional weight of its declared outer size, else its declared
// floor and height, and 0 for a bag, whose billed package can be smaller -- and at least its tare
// plus what it carries. A rate-table bracket is reachable from a floor within it; there a
// container carries at most the bracket's bound less its tare (and its max_payload), so at most
// the lightest-first count under that, its usable volume and max_items. The cheapest reachable
// charge over the L1 containers, the cheapest cover of the placed weight and of the placed count
// each bound the charge; the largest is stated. O(c b t + c b log(c b)) for t runs and b brackets
// per type.

const (
	billedWeightKey  = "billed_weight"
	landedChargeKey  = "landed_charge"
	shippingCostName = "shipping_cost"
)

func isBilledObjective(name string) bool {
	return name == shippingCostName || name == "lowest_landed_cost"
}

// inventoryValue is one container type's value and how many of it exist, nil when unlimited.
type inventoryValue struct{ value, quantity *big.Int }

// coverOffer is one bracket's charge, what it can carry, and how many containers offer it.
type coverOffer struct{ cost, capacity, quantity *big.Int }

// leastOfInventory is the count smallest of {value repeated quantity}, summed; nil if fewer exist.
func leastOfInventory(values []inventoryValue, count *big.Int) *big.Int {
	sorted := append([]inventoryValue(nil), values...)
	sort.SliceStable(sorted, func(left, right int) bool { return sorted[left].value.Cmp(sorted[right].value) < 0 })
	total, left := bi(0), count
	for _, entry := range sorted {
		if left.Sign() <= 0 {
			break
		}
		taken := left
		if entry.quantity != nil {
			taken = minInt(entry.quantity, left)
		}
		total = add(total, mul(entry.value, taken))
		left = sub(left, taken)
	}
	if left.Sign() > 0 {
		return nil
	}
	return total
}

// fractionalCover is the least cost covering need from offers taken fractionally, rounded up;
// greedy by cost per unit is optimal for one covering constraint. Nil when the offers fall short.
func fractionalCover(offers []coverOffer, need *big.Int) *big.Int {
	if need.Sign() <= 0 {
		return bi(0)
	}
	var usable []coverOffer
	for _, offer := range offers {
		if offer.capacity.Sign() > 0 {
			usable = append(usable, offer)
		}
	}
	sort.SliceStable(usable, func(left, right int) bool {
		return new(big.Rat).SetFrac(usable[left].cost, usable[left].capacity).Cmp(
			new(big.Rat).SetFrac(usable[right].cost, usable[right].capacity)) < 0
	})
	remaining, total := new(big.Rat).SetInt(need), new(big.Rat)
	for _, offer := range usable {
		share := new(big.Rat).Quo(remaining, new(big.Rat).SetInt(offer.capacity))
		if offer.quantity != nil {
			if limit := new(big.Rat).SetInt(offer.quantity); limit.Cmp(share) < 0 {
				share = limit
			}
		}
		total.Add(total, new(big.Rat).Mul(share, new(big.Rat).SetInt(offer.cost)))
		remaining.Sub(remaining, new(big.Rat).Mul(share, new(big.Rat).SetInt(offer.capacity)))
		if remaining.Sign() <= 0 {
			return ceilDiv(total.Num(), total.Denom())
		}
	}
	return nil
}

// billedFloor is what one container bills at least when opened: max(tare, dimensional).
func billedFloor(spec *containerSpec, divisor *big.Int, lengthUnit, weightUnit string) *big.Int {
	if spec.flatBag {
		return maxInt(spec.tareWeight, bi(0))
	}
	size := spec.inner
	if spec.outer != nil {
		size = *spec.outer
	} else if spec.deck != nil {
		size = [3]*big.Int{spec.deck[2], spec.deck[3], spec.inner[2]}
	}
	return maxInt(spec.tareWeight, dimensionalWeight(size, divisor, lengthUnit, weightUnit))
}

// usableVolume is the inner volume less the void-fill reserve, in exact ppm arithmetic.
func usableVolume(spec *containerSpec) *big.Int {
	volume, scale := spec.volume(), bi(scoreScale)
	scaled := bi(ratioPPM(spec.voidFillReserveRatio))
	reserved := add(mul(floorQuo(volume, scale), scaled), floorQuo(mul(mod(volume, scale), scaled), scale))
	return sub(volume, reserved)
}

// billedTerm is the billed key, or nil when no priceable inventory carries a packing that leaves
// exactly L0 behind.
func billedTerm(objective string, configuration interface{}, context *checkContext,
	volumes, weights []valueRun, shrinks bool, bound []*big.Int) *big.Int {
	rawDivisor := get(configuration, "dimensional_weight_divisor", nil)
	if rawDivisor == nil {
		return nil
	}
	divisor := pyInt(rawDivisor, "dimensional_weight_divisor")
	lengthUnit := text(get(configuration, "dimensional_weight_length_unit", "in"), "dimensional_weight_length_unit")
	weightUnit := text(get(configuration, "dimensional_weight_weight_unit", "lb"), "dimensional_weight_weight_unit")
	unpacked, opened := bound[0], bound[1]
	placed := sub(runCount(volumes), unpacked)
	var specs []*containerSpec
	var floors []*big.Int
	for _, value := range context.containers.values {
		spec := value.(*containerSpec)
		specs = append(specs, spec)
		floors = append(floors, billedFloor(spec, divisor, lengthUnit, weightUnit))
	}
	if objective == shippingCostName {
		return shippingTerm(specs, floors, weights, opened, placed)
	}
	return landedTerm(specs, floors, volumes, weights, shrinks, opened, placed)
}

func shippingTerm(specs []*containerSpec, floors []*big.Int, weights []valueRun, opened, placed *big.Int) *big.Int {
	if opened.Sign() == 0 {
		return bi(0)
	}
	byFloor := make([]inventoryValue, len(specs))
	byTare := make([]inventoryValue, len(specs))
	for index, spec := range specs {
		byFloor[index] = inventoryValue{floors[index], spec.quantity}
		byTare[index] = inventoryValue{spec.tareWeight, spec.quantity}
	}
	leastFloor, leastTare := leastOfInventory(byFloor, opened), leastOfInventory(byTare, opened)
	if leastFloor == nil || leastTare == nil {
		return nil
	}
	return maxInt(leastFloor, add(leastTare, smallestSum(weights, placed)))
}

func landedTerm(specs []*containerSpec, floors []*big.Int, volumes, weights []valueRun, shrinks bool,
	opened, placed *big.Int) *big.Int {
	if opened.Sign() == 0 || placed.Sign() == 0 {
		return bi(0)
	}
	var cheapest []inventoryValue
	var byWeight, byItems []coverOffer
	for index, spec := range specs {
		charges := bracketOffers(spec, floors[index], volumes, weights, shrinks, &byWeight, &byItems)
		if len(charges) > 0 {
			cheapest = append(cheapest, inventoryValue{smallestOf(charges), spec.quantity})
		}
	}
	terms := []*big.Int{leastOfInventory(cheapest, opened),
		fractionalCover(byWeight, smallestSum(weights, placed)), fractionalCover(byItems, placed)}
	largest := bi(0)
	for _, term := range terms {
		if term == nil {
			return nil
		}
		largest = maxInt(largest, term)
	}
	return largest
}

// bracketOffers appends one container's reachable brackets to both cover lists and returns their
// landed charges.
func bracketOffers(spec *containerSpec, floor *big.Int, volumes, weights []valueRun, shrinks bool,
	byWeight, byItems *[]coverOffer) []*big.Int {
	var brackets, prices []interface{}
	minimum, permille := bi(0), bi(0)
	if table := spec.rateTable; truthy(table) {
		brackets = items(member(table, "weight_brackets_g"), "weight_brackets_g")
		prices = items(member(table, "prices_minor"), "prices_minor")
		minimum = pyInt(field(table, "minimum_charge_minor", bi(0)), "minimum_charge_minor")
		permille = pyInt(field(table, "fuel_surcharge_permille", bi(0)), "fuel_surcharge_permille")
	}
	var charges []*big.Int
	for index := 0; index < len(brackets) && index < len(prices); index++ {
		limit := mul(pyInt(brackets[index], "bracket"), bi(ticksPerGram))
		if floor.Cmp(limit) > 0 {
			continue
		}
		base := maxInt(pyInt(prices[index], "price"), minimum)
		charge := add(base, ceilDiv(mul(base, permille), bi(1000)))
		carried := sub(limit, spec.tareWeight)
		if spec.maxPayload != nil {
			carried = minInt(carried, spec.maxPayload)
		}
		count := fitRuns(weights, carried)
		if !shrinks {
			count = minInt(count, fitRuns(volumes, usableVolume(spec)))
		}
		if spec.maxItems != nil {
			count = minInt(count, spec.maxItems)
		}
		charges = append(charges, charge)
		*byWeight = append(*byWeight, coverOffer{charge, carried, spec.quantity})
		*byItems = append(*byItems, coverOffer{charge, count, spec.quantity})
	}
	return charges
}
