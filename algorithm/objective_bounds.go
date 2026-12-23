package algorithm

import (
	"math"
	"math/big"
	"sort"

	"github.com/packvium/packvium-go/constraint"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/ints"
)

// Lower bounds on the objective vector, held byte-identical to the reference on the shared
// corpus. Every volume, weight sum, capacity and selected cost is a *big.Int: a one-metre
// cube is 4.1e21 cubic ticks. O(n log n + c log c) time and O(n + c) space for n instances and
// c container types.

var maxBoundSum, _ = new(big.Int).SetString("1000000000000000000000000000000", 10)
var maxBoundValue = big.NewInt(9007199254740991)

// MaxBoundSum is a copy of the portable ceiling for bound-path sums. Changes to
// this copy have no effect on packing or bound computation.
var MaxBoundSum = new(big.Int).Set(maxBoundSum)

// MaxBoundValue is a copy of the largest portable result integer. Changes to
// this copy have no effect on packing or bound computation.
var MaxBoundValue = new(big.Int).Set(maxBoundValue)

var (
	boundOne     = big.NewInt(1)
	boundLongMax = big.NewInt(math.MaxInt64)
)

// NormalisedInstance is one instance as the formulas consume it.
type NormalisedInstance struct {
	Volume  *big.Int
	Weight  int64
	Shrinks bool
}

// ValuedInstance is a NormalisedInstance with its declared value, 0 when it declares none;
// only maximum_value's own term reads the value.
type ValuedInstance struct {
	NormalisedInstance
	Value int64
}

// NormalisedContainer is one container type as the formulas consume it; nil is undeclared.
type NormalisedContainer struct {
	Usable    *big.Int
	Inner     *big.Int
	BaseArea  int64
	Height    int64
	Payload   *int64
	MaxItems  *int64
	Quantity  *int64
	CostMinor int64
}

func guardSum(total *big.Int, quantity string) *big.Int {
	if total.Cmp(maxBoundSum) > 0 {
		refuse(&BoundOverflowError{quantity + " sums past the " + maxBoundSum.String() +
			" ceiling the bound path declares; refusing rather than returning a number no engine can agree on"})
	}
	return total
}

func guardOutput(value *big.Int, quantity string) int64 {
	if value.Cmp(maxBoundValue) > 0 {
		refuse(&BoundOverflowError{quantity + " bound is " + value.String() + ", above the " + maxBoundValue.String() +
			" exact portable result ceiling"})
	}
	return value.Int64()
}

// boundKey is where an objective reads one of its bounds: a position in
// ComputeObjectiveBounds' default-order vector, or, when term is set, the one key only that
// objective ranks by.
type boundKey struct {
	position int
	term     string
}

func positions(indexes ...int) []boundKey {
	keys := make([]boundKey, len(indexes))
	for index, position := range indexes {
		keys[index] = boundKey{position: position}
	}
	return keys
}

func withTerm(at int, term string, keys []boundKey) []boundKey {
	return append(append(append([]boundKey(nil), keys[:at]...), boundKey{term: term}), keys[at:]...)
}

// objectiveOrders are the objectives a bound is stated for, and where each reads its bounds.
// lowest_cost scores cost ahead of the container count, and the permuted vector is still a
// bound; maximum_value, open_dimension_height and maximum_volume each add one term for the
// key only they rank by, and shipping_cost and lowest_landed_cost one each for what a carrier
// bills, read from the configuration's dimensional-weight divisor (ObjectiveBoundForConfig).
var objectiveOrders = map[string][]boundKey{
	"default":               positions(0, 1, 2, 3, 4),
	"lowest_cost":           positions(0, 2, 1, 3, 4),
	"maximum_value":         withTerm(1, valueForgone, positions(0, 1, 2, 3)),
	"open_dimension_height": withTerm(1, achievedHeight, positions(0, 1, 2, 3)),
	"maximum_volume":        withTerm(0, unpackedVolumePPM, positions(0, 1, 2, 3)),
	shippingCost:            withTerm(1, billedWeightTerm, positions(0, 1, 3, 4)),
	LandedCostObjective:     withTerm(1, landedChargeTerm, positions(0, 1, 3, 4)),
}

// isGeometricTieBreak reports whether position of a covered objective's score only ranks
// packings of equal count and cost: unused volume or stack height.
func isGeometricTieBreak(objective string, position int) bool {
	key := objectiveOrders[objective][position]
	return key.term == "" && (key.position == 3 || key.position == 4)
}

const (
	valueForgone      = "value_forgone"
	achievedHeight    = "achieved_height"
	unpackedVolumePPM = "unpacked_volume_ppm"
)

// ObjectiveBoundFor is the request's bound in objective's own score order, or nil where none
// is stated: an objective with no bound, a billed objective, whose bound needs the
// configuration (ObjectiveBoundForConfig), a request with a made_to_measure container (the
// unused-volume key would read the machine maximum while the score reads the fabricated box),
// or a request past a declared ceiling, the predicate's or the objective's own term's. The
// last withholds the bound and nothing else; the pack is still answered. instances are every
// instance the request declares, fixed placements included. A function of the request alone,
// so it never depends on the solver that won or the clock: O(c) to refuse,
// O(n log n + c log c) to compute.
func ObjectiveBoundFor(instances []domain.ItemInstance, containers []*domain.Container, objective string) []int64 {
	if _, stated := objectiveOrders[objective]; !stated {
		return nil
	}
	for _, container := range containers {
		if container.MadeToMeasure() != nil {
			return nil
		}
	}
	valued, normalisedContainers, floors := normalise(instances, containers)
	return objectiveBoundFrom(valued, normalisedContainers, floors, objective)
}

// ObjectiveBoundFromNormalised is ObjectiveBoundFor from the numbers the formulas consume, the
// shape the shared corpus records: nil for an objective with no bound or where a ceiling
// withholds it.
func ObjectiveBoundFromNormalised(instances []ValuedInstance, containers []NormalisedContainer,
	objective string) []int64 {
	return objectiveBoundFrom(instances, containers, floorsOf(containers), objective)
}

func objectiveBoundFrom(instances []ValuedInstance, containers []NormalisedContainer, floors []*big.Int,
	objective string) []int64 {
	order, stated := objectiveOrders[objective]
	// A billed objective needs what a carrier bills, which the request alone does not say.
	if !stated || isBilled(objective) {
		return nil
	}
	return withheldOnOverflow(func() []int64 {
		vector := boundsFrom(unvalued(instances), containers, floors)
		bound := make([]int64, len(order))
		for index, key := range order {
			if key.term == "" {
				bound[index] = vector[key.position]
				continue
			}
			bound[index] = objectiveTerm(key.term, instances, containers, floors, vector[0])
		}
		return bound
	})
}

// objectiveTerm is the bound on the one key an objective ranks by and the default does not.
// Each is conditional on the keys before it, as boundsFrom's are: the value and height terms
// hold for every packing that leaves exactly unpacked instances behind, and the volume term
// leads its objective and holds for every packing. Each sorts at most one list of n values,
// so the request bound stays O(n log n + c log c).
func objectiveTerm(term string, instances []ValuedInstance, containers []NormalisedContainer, floors []*big.Int,
	unpacked int64) int64 {
	if term == valueForgone {
		return valueForgoneBound(instances, unpacked)
	}
	volumes := make([]*big.Int, len(instances))
	nests := false
	for index, instance := range instances {
		volumes[index] = instance.Volume
		nests = nests || instance.Shrinks
	}
	if term == achievedHeight {
		return achievedHeightBound(volumes, nests, unpacked, floors)
	}
	return unpackedVolumeBound(volumes, nests, containers)
}

// valueForgoneBound is maximum_value's second key: whichever unpacked instances are left
// behind, their value is at least that of the unpacked least valuable. Values are
// non-negative, so the running sum only grows, and it is refused as soon as it passes the
// portable ceiling.
func valueForgoneBound(instances []ValuedInstance, unpacked int64) int64 {
	values := make([]int64, len(instances))
	for index, instance := range instances {
		values[index] = instance.Value
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	total := new(big.Int)
	for index := int64(0); index < unpacked && index < int64(len(values)); index++ {
		guardOutput(total.Add(total, big.NewInt(values[index])), "value forgone")
	}
	return total.Int64()
}

// achievedHeightBound is open_dimension_height's second key, the summed tops in ticks. A
// container holding volume v on floor A stands at least v / A tall, because its placements
// are disjoint boxes inside A x top. Summed over the opened containers that is at least the
// placed volume over the widest floor, and the score is an integer. The placed volume is at
// least everything but the unpacked largest. An instance that occupies less than its box
// breaks the disjoint-boxes step, so the term is dropped.
func achievedHeightBound(volumes []*big.Int, nests bool, unpacked int64, floors []*big.Int) int64 {
	var widest *big.Int
	for _, floor := range floors {
		if floor.Sign() > 0 && (widest == nil || floor.Cmp(widest) > 0) {
			widest = floor
		}
	}
	if nests || unpacked >= int64(len(volumes)) || widest == nil {
		return 0
	}
	sort.Slice(volumes, func(i, j int) bool { return volumes[i].Cmp(volumes[j]) > 0 })
	return guardOutput(ceilDivBig(sumBig(volumes[unpacked:]), widest), "achieved height")
}

// unpackedVolumeBound is maximum_volume's first key: the volume no inventory can hold, as the
// score's own rounded-up share of the requested volume. The packed volume is at most the
// summed usable capacity, so at least the rest is left behind whatever the geometry does.
// Unlimited inventory holds everything, and an instance that occupies less than its box stops
// nominal volumes summing, so both give 0.
func unpackedVolumeBound(volumes []*big.Int, nests bool, containers []NormalisedContainer) int64 {
	requested := sumBig(volumes)
	capacity := guardFinite(volumeCapacity(containers))
	if nests || requested.Sign() == 0 || capacity == nil {
		return 0
	}
	left := new(big.Int).Sub(requested, capacity)
	if left.Sign() < 0 {
		left.SetInt64(0)
	}
	return ceilDivBig(left.Mul(left, scorePPM), requested).Int64()
}

// withheldOnOverflow is compute's bound, nil where a ceiling declines or a billed
// objective's inventory has no priceable answer to bound.
func withheldOnOverflow(compute func() []int64) (vector []int64) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if refusal, ok := recovered.(Refusal); ok {
				switch refusal.Err.(type) {
				case *BoundOverflowError, *boundWithheld:
					vector = nil
					return
				}
			}
			panic(recovered)
		}
	}()
	return compute()
}

// BoundStatement is what one result states against its request's bound: the prefix of the
// bound through the first position the score misses (all of it when none is missed), and on
// that position the gap.
type BoundStatement struct {
	LowerBound []int64
	// Gap is nil when the score attains every position: the attained case carries no gap at
	// all rather than a zero one.
	Gap *BoundGap
}

// BoundGap is the first position the score misses and by how much. The relative gap is
// AbsoluteGap / Bound, unreduced, and stated only for a positive Bound.
type BoundGap struct {
	Key         int
	AbsoluteGap int64
	Bound       int64
}

// StatementOf is the statement a result with score makes against bound, given in the
// result's own score order, or nil where none is made: a score below its bound refutes the
// bound, and a gap past the portable result ceiling cannot be carried exactly. At most five
// comparisons, O(1).
func StatementOf(score, bound []int64) *BoundStatement {
	for index, least := range bound {
		if index >= len(score) {
			break
		}
		achieved := score[index]
		if achieved < least {
			return nil
		}
		if achieved > least {
			absolute := achieved - least
			if absolute > maxBoundValue.Int64() {
				return nil
			}
			return &BoundStatement{append([]int64(nil), bound[:index+1]...), &BoundGap{index, absolute, least}}
		}
	}
	return &BoundStatement{append([]int64(nil), bound...), nil}
}

// ComputeObjectiveBounds is every bound for one request, in the default objective's key
// order. instances are every quantity-expanded instance the request declares, free and fixed
// alike; a request past the refusal predicate panics with a Refusal carrying a
// *BoundOverflowError (ObjectiveBoundFor withholds the bound instead).
func ComputeObjectiveBounds(instances []domain.ItemInstance, containers []*domain.Container) []int64 {
	valued, normalisedContainers, floors := normalise(instances, containers)
	return boundsFrom(unvalued(valued), normalisedContainers, floors)
}

func unvalued(instances []ValuedInstance) []NormalisedInstance {
	plain := make([]NormalisedInstance, len(instances))
	for index, instance := range instances {
		plain[index] = instance.NormalisedInstance
	}
	return plain
}

// normalise is the request as the formulas consume it, with each container's floor area
// exactly beside its int64 BaseArea. O(n + c).
func normalise(instances []domain.ItemInstance, containers []*domain.Container) ([]ValuedInstance,
	[]NormalisedContainer, []*big.Int) {
	normalisedInstances := make([]ValuedInstance, len(instances))
	for index, instance := range instances {
		item := instance.Item()
		value := int64(0)
		if declared := item.Value(); declared != nil {
			value = *declared
		}
		normalisedInstances[index] = ValuedInstance{NormalisedInstance{item.Dimensions().Volume(), item.Weight().Ticks(),
			OccupiesLessThanItsBox(item)}, value}
	}
	normalisedContainers := make([]NormalisedContainer, len(containers))
	floors := make([]*big.Int, len(containers))
	for index, container := range containers {
		inner := container.InnerDimensions()
		var payload *int64
		if limit := container.MaxPayload(); limit != nil {
			ticks := limit.Ticks()
			payload = &ticks
		}
		floor := inner.ExactBaseArea()
		normalisedContainers[index] = NormalisedContainer{constraint.UsableVolume(container), inner.Volume(),
			floor.Saturated(), inner.Height().Ticks(), payload, container.MaxItems(), container.Quantity(),
			container.CostMinor()}
		floors[index] = floor.Big()
	}
	return normalisedInstances, normalisedContainers, floors
}

// BoundsFromNormalised is the same bounds from the numbers the formulas consume, the shape the
// shared corpus records.
func BoundsFromNormalised(instances []NormalisedInstance, containers []NormalisedContainer) []int64 {
	return boundsFrom(instances, containers, floorsOf(containers))
}

func floorsOf(containers []NormalisedContainer) []*big.Int {
	floors := make([]*big.Int, len(containers))
	for index, container := range containers {
		floors[index] = big.NewInt(container.BaseArea)
	}
	return floors
}

// boundsFrom is BoundsFromNormalised with each container's floor area given exactly, beside
// the int64 BaseArea a kilometre-scale floor would pass.
func boundsFrom(instances []NormalisedInstance, containers []NormalisedContainer, floors []*big.Int) []int64 {
	volumes := make([]*big.Int, len(instances))
	weights := make([]int64, len(instances))
	shrinks := false
	for index, instance := range instances {
		volumes[index], weights[index] = instance.Volume, instance.Weight
		shrinks = shrinks || instance.Shrinks
	}
	sort.Slice(volumes, func(i, j int) bool { return volumes[i].Cmp(volumes[j]) < 0 })
	sort.Slice(weights, func(i, j int) bool { return weights[i] < weights[j] })
	count := int64(len(instances))
	// The one refusal predicate, on the way in: the two instance sums and every finite
	// capacity total. Every later product is bounded by these times PPM, so guarding them here
	// makes the rest safe by derivation. No total an unlimited type makes unbounded, and no sum
	// the formulas never form, is guarded, so the order the types are listed in never decides
	// whether a request is answered.
	guardSum(sumBig(volumes), "instance volume")
	guardSum(sumInt64s(weights), "instance weight")
	capacities := resourceCapacities{
		volume:  guardFinite(volumeCapacity(containers)),
		payload: guardFinite(nativeCapacity(containers, func(container NormalisedContainer) *int64 { return container.Payload })),
		slots:   guardFinite(nativeCapacity(containers, func(container NormalisedContainer) *int64 { return container.MaxItems })),
	}
	unpacked := unpackedBound(volumes, weights, shrinks, count, capacities)
	placed := count - unpacked
	opened := containerBound(volumes, weights, shrinks, placed, containers)
	cost := costBound(containers, opened)
	unused := unusedVolumeBound(volumes, shrinks, placed, containers, opened)
	height := stackHeightBound(volumes, shrinks, placed, containers, floors, opened)
	return []int64{
		guardOutput(big.NewInt(unpacked), "unpacked count"),
		guardOutput(big.NewInt(opened), "container count"),
		guardOutput(cost, "opening cost"),
		guardOutput(unused, "unused volume"),
		guardOutput(height, "stack height"),
	}
}

// OccupiesLessThanItsBox reports whether an item can take up less room than its declared
// box: a nested item sinks into the one below, a hull leaves part of its box free, a
// compressible item gives up height under load. Each breaks the argument that nominal volumes
// sum to something a solution must carry.
func OccupiesLessThanItsBox(item *domain.Item) bool {
	if item.NestingHeight() != nil {
		return true
	}
	return item.ShapeType() == domain.ConvexHull || item.ShapeType() == domain.Compressible
}

// resourceCapacities are the three additive resources the request declares, each nil when
// unbounded.
type resourceCapacities struct {
	volume, payload, slots *big.Int
}

// guardFinite refuses a finite capacity total past the ceiling; an unbounded one is not a sum.
func guardFinite(total *big.Int) *big.Int {
	if total == nil {
		return nil
	}
	return guardSum(total, "container capacity")
}

// unpackedBound is L0: remove the geometry and ask what the declared resources alone forbid.
func unpackedBound(volumes []*big.Int, weights []int64, shrinks bool, count int64, capacities resourceCapacities) int64 {
	placeable := count
	if !shrinks {
		placeable = ints.Min(placeable, fit(volumes, capacities.volume))
	}
	placeable = ints.Min(placeable, fit(bigInts(weights), capacities.payload))
	if slots := capacities.slots; slots != nil {
		if slots.Cmp(big.NewInt(count)) >= 0 {
			placeable = ints.Min(placeable, count)
		} else {
			placeable = ints.Min(placeable, slots.Int64())
		}
	}
	return count - placeable
}

// containerBound is L1: grant every container the largest capacity available, which can only
// understate how many are needed.
func containerBound(volumes []*big.Int, weights []int64, shrinks bool, placed int64, containers []NormalisedContainer) int64 {
	if placed <= 0 || len(containers) == 0 {
		return 0
	}
	bound := int64(1)
	if !shrinks {
		largest := new(big.Int)
		for _, container := range containers {
			if container.Usable.Cmp(largest) > 0 {
				largest = container.Usable
			}
		}
		if largest.Sign() > 0 {
			bound = ints.Max(bound, saturate(ceilDivBig(sumBig(volumes[:placed]), largest)))
		}
	}
	if payload := finiteMax(containers, func(container NormalisedContainer) *int64 { return container.Payload }); payload != nil && *payload > 0 {
		bound = ints.Max(bound, saturate(ceilDivBig(sumInt64s(weights[:placed]), big.NewInt(*payload))))
	}
	if slots := finiteMax(containers, func(container NormalisedContainer) *int64 { return container.MaxItems }); slots != nil && *slots > 0 {
		// (placed - 1) / slots + 1 is the ceiling without an intermediate that overflows for a
		// slot limit near the top of the range.
		bound = ints.Max(bound, (placed-1) / *slots + 1)
	}
	return bound
}

// costBound is L2: at least L1 containers open, each costing at least the cheapest the
// inventory still holds. Taking the cheapest types first with their multiplicity selects the
// same multiset as materialising every copy, in O(c log c).
func costBound(containers []NormalisedContainer, opened int64) *big.Int {
	if opened <= 0 {
		return new(big.Int)
	}
	cheapestFirst := append([]NormalisedContainer(nil), containers...)
	sort.SliceStable(cheapestFirst, func(i, j int) bool { return cheapestFirst[i].CostMinor < cheapestFirst[j].CostMinor })
	remaining := opened
	selected := new(big.Int)
	for _, container := range cheapestFirst {
		if remaining == 0 {
			break
		}
		repeat := opened
		if container.Quantity != nil {
			repeat = ints.Min(*container.Quantity, opened)
		}
		take := ints.Min(repeat, remaining)
		selected.Add(selected, new(big.Int).Mul(big.NewInt(container.CostMinor), big.NewInt(take)))
		remaining -= take
	}
	return guardSum(selected, "opening cost")
}

// unusedVolumeBound is L3: the fill is largest when every container is the smallest available
// and holds the greatest volume that could be placed at all.
func unusedVolumeBound(volumes []*big.Int, shrinks bool, placed int64, containers []NormalisedContainer, opened int64) *big.Int {
	if shrinks || opened <= 0 || len(containers) == 0 {
		return new(big.Int)
	}
	smallest := containers[0].Inner
	for _, container := range containers[1:] {
		if container.Inner.Cmp(smallest) < 0 {
			smallest = container.Inner
		}
	}
	if smallest.Sign() <= 0 {
		return new(big.Int)
	}
	largestPlaced := new(big.Int)
	if placed > 0 {
		largestPlaced = sumBig(volumes[int64(len(volumes))-placed:])
	}
	filled := ceilDivBig(new(big.Int).Mul(largestPlaced, scorePPM), smallest)
	bigOpened := big.NewInt(opened)
	maximum := new(big.Int).Mul(bigOpened, scorePPM)
	maximum.Sub(maximum, new(big.Int).Sub(bigOpened, boundOne))
	if filled.Cmp(maximum) >= 0 {
		return new(big.Int)
	}
	return maximum.Sub(maximum, filled)
}

// stackHeightBound is L4: the volume that must be placed stands at least as tall as itself
// spread across the widest floor available, in the tallest container available. The L1 - 1
// correction is the exact worst-case gap between a sum of floors and the floor of a sum.
func stackHeightBound(volumes []*big.Int, shrinks bool, placed int64, containers []NormalisedContainer, floors []*big.Int,
	opened int64) *big.Int {
	if shrinks || opened <= 0 || len(containers) == 0 {
		return new(big.Int)
	}
	widest, tallest := floors[0], int64(math.MinInt64)
	for index, container := range containers {
		if floors[index].Cmp(widest) > 0 {
			widest = floors[index]
		}
		tallest = ints.Max(tallest, container.Height)
	}
	if widest.Sign() <= 0 || tallest <= 0 {
		return new(big.Int)
	}
	required := new(big.Int)
	if placed > 0 {
		if total := sumBig(volumes[:placed]); total.Sign() > 0 {
			required = ceilDivBig(total, widest)
		}
	}
	ratio := new(big.Int).Mul(required, scorePPM)
	ratio.Quo(ratio, big.NewInt(tallest))
	correction := big.NewInt(opened - 1)
	if ratio.Cmp(correction) <= 0 {
		return new(big.Int)
	}
	return ratio.Sub(ratio, correction)
}

// volumeCapacity is the sum of usable * quantity, or nil for an unbounded total. A container
// with no usable volume adds nothing however many there are.
func volumeCapacity(containers []NormalisedContainer) *big.Int {
	total := new(big.Int)
	for _, container := range containers {
		if container.Quantity == nil {
			if container.Usable.Sign() > 0 {
				return nil
			}
			continue
		}
		total.Add(total, new(big.Int).Mul(container.Usable, big.NewInt(*container.Quantity)))
	}
	return total
}

// nativeCapacity is the sum of limit * quantity, or nil when any limit or inventory is
// undeclared.
func nativeCapacity(containers []NormalisedContainer, limit func(NormalisedContainer) *int64) *big.Int {
	total := new(big.Int)
	for _, container := range containers {
		value := limit(container)
		if value == nil {
			return nil
		}
		if container.Quantity == nil {
			if *value > 0 {
				return nil
			}
			continue
		}
		total.Add(total, new(big.Int).Mul(big.NewInt(*value), big.NewInt(*container.Quantity)))
	}
	return total
}

// fit is the largest n such that the n smallest values sum to at most capacity; nil capacity
// is unbounded.
func fit(ascending []*big.Int, capacity *big.Int) int64 {
	if capacity == nil {
		return int64(len(ascending))
	}
	used := new(big.Int)
	for taken, value := range ascending {
		used.Add(used, value)
		if used.Cmp(capacity) > 0 {
			return int64(taken)
		}
	}
	return int64(len(ascending))
}

// finiteMax is the largest declared limit, or nil if any type declares none: one unlimited
// type makes every term conditioned on the maximum vacuous.
func finiteMax(containers []NormalisedContainer, limit func(NormalisedContainer) *int64) *int64 {
	var best *int64
	for _, container := range containers {
		value := limit(container)
		if value == nil {
			return nil
		}
		if best == nil || *value > *best {
			copied := *value
			best = &copied
		}
	}
	return best
}

// ceilDivBig is the ceiling of a non-negative quotient; zero stays zero.
func ceilDivBig(numerator, denominator *big.Int) *big.Int {
	if numerator.Sign() == 0 {
		return new(big.Int)
	}
	result := new(big.Int).Sub(numerator, boundOne)
	result.Add(result, denominator)
	return result.Quo(result, denominator)
}

// saturate clamps at int64's maximum, which the output guard then refuses with the same
// message every engine gives.
func saturate(value *big.Int) int64 {
	if value.Cmp(boundLongMax) > 0 {
		return math.MaxInt64
	}
	return value.Int64()
}

func sumBig(values []*big.Int) *big.Int {
	total := new(big.Int)
	for _, value := range values {
		total.Add(total, value)
	}
	return total
}

func sumInt64s(values []int64) *big.Int {
	total := new(big.Int)
	for _, value := range values {
		total.Add(total, big.NewInt(value))
	}
	return total
}

func bigInts(values []int64) []*big.Int {
	out := make([]*big.Int, len(values))
	for index, value := range values {
		out[index] = big.NewInt(value)
	}
	return out
}
