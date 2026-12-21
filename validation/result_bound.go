package validation

import (
	"math/big"
	"sort"
)

// The optimality bound and gap, recomputed from the request: optimality.lower_bound is the
// recomputed prefix, the gap agrees with it and the score, no score falls below it, and
// optimal and proven_optimal are claimed only by attainment. This is the validator's own copy
// of the formulas and of their one refusal predicate, sharing nothing with the engine's bound,
// which is what it checks. O(t log t + c log c) for t item types and c container types, O(t + c)
// memory, once per result.

// boundKey is one position of a stated bound: an index into (L0, L1, L2, L3, L4), or, when term
// is set, the one key only that objective ranks by.
type boundKey struct {
	position int
	term     string
}

func keys(positions ...interface{}) []boundKey {
	order := make([]boundKey, len(positions))
	for index, position := range positions {
		switch typed := position.(type) {
		case int:
			order[index] = boundKey{position: typed}
		case string:
			order[index] = boundKey{term: typed}
		}
	}
	return order
}

// boundOrders is where each covered objective reads its bound in its own score order; any other
// objective has no bound.
var boundOrders = map[string][]boundKey{
	"default":               keys(0, 1, 2, 3, 4),
	"lowest_cost":           keys(0, 2, 1, 3, 4),
	"maximum_value":         keys(0, "value_forgone", 1, 2, 3),
	"open_dimension_height": keys(0, "achieved_height", 1, 2, 3),
	"maximum_volume":        keys("unpacked_volume_ppm", 0, 1, 2, 3),
	shippingCostName:        keys(0, billedWeightKey, 1, 3, 4),
	"lowest_landed_cost":    keys(0, landedChargeKey, 1, 3, 4),
}

// The one refusal predicate's two ceilings.
var (
	maxBoundSum, _ = new(big.Int).SetString("1000000000000000000000000000000", 10)
	maxBoundValue  = bi(9007199254740991)
)

var gapFields = []string{"gap_key", "absolute_gap", "relative_gap"}

// valueRun is one value and how many instances carry it. Runs are formed per item type rather
// than per instance, so a quantity of a million costs one entry.
type valueRun struct{ value, count *big.Int }

// boundContainer is one container type as the bound reads it, nil wherever the request sets
// no limit.
type boundContainer struct {
	innerVolume, baseArea, height, usable, costMinor *big.Int
	payload, maxItems, quantity                      *big.Int
}

func sortedRuns(runs []valueRun) []valueRun {
	sort.SliceStable(runs, func(left, right int) bool { return runs[left].value.Cmp(runs[right].value) < 0 })
	return runs
}

func runCount(runs []valueRun) *big.Int {
	total := bi(0)
	for _, run := range runs {
		total = add(total, run.count)
	}
	return total
}

func runSum(runs []valueRun) *big.Int {
	total := bi(0)
	for _, run := range runs {
		total = add(total, mul(run.value, run.count))
	}
	return total
}

// fitRuns is how many of the smallest values sum to at most capacity; all of them when
// capacity is nil, which is unlimited.
func fitRuns(runs []valueRun, capacity *big.Int) *big.Int {
	if capacity == nil {
		return runCount(runs)
	}
	if capacity.Sign() < 0 {
		return bi(0)
	}
	taken, used := bi(0), bi(0)
	for _, run := range runs {
		room := run.count
		if run.value.Sign() != 0 {
			room = minInt(run.count, floorQuo(sub(capacity, used), run.value))
		}
		taken = add(taken, room)
		used = add(used, mul(run.value, room))
		if room.Cmp(run.count) < 0 {
			break
		}
	}
	return taken
}

// smallestSum is the sum of the count smallest values.
func smallestSum(runs []valueRun, count *big.Int) *big.Int {
	total, left := bi(0), count
	for _, run := range runs {
		if left.Sign() <= 0 {
			break
		}
		taken := minInt(run.count, left)
		total = add(total, mul(run.value, taken))
		left = sub(left, taken)
	}
	return total
}

func largestSum(runs []valueRun, count *big.Int) *big.Int {
	reversed := make([]valueRun, len(runs))
	for index, run := range runs {
		reversed[len(runs)-1-index] = run
	}
	return smallestSum(reversed, count)
}

// capacityTotal is the sum of value times quantity, or nil when it is unbounded: some type
// sets no limit, or an unlimited quantity of a type whose limit is positive. A type that holds
// nothing adds nothing.
func capacityTotal(containers []boundContainer, value func(boundContainer) *big.Int) *big.Int {
	total := bi(0)
	for _, container := range containers {
		limit := value(container)
		if limit == nil {
			return nil
		}
		if container.quantity == nil {
			if limit.Sign() > 0 {
				return nil
			}
			continue
		}
		total = add(total, mul(limit, container.quantity))
	}
	return total
}

// largestDeclared is the largest limit, or nil when some type sets none.
func largestDeclared(containers []boundContainer, value func(boundContainer) *big.Int) *big.Int {
	var largest *big.Int
	for _, container := range containers {
		limit := value(container)
		if limit == nil {
			return nil
		}
		if largest == nil || limit.Cmp(largest) > 0 {
			largest = limit
		}
	}
	return largest
}

// containerBoundOf is L1, given L0: the largest capacity of every kind granted to every
// container.
func containerBoundOf(volumes, weights []valueRun, shrinks bool, placed *big.Int, containers []boundContainer) *big.Int {
	if placed.Sign() <= 0 || len(containers) == 0 {
		return bi(0)
	}
	bound := bi(1)
	largestVolume := largestDeclared(containers, func(c boundContainer) *big.Int { return c.usable })
	if !shrinks && largestVolume.Sign() > 0 {
		bound = maxInt(bound, ceilDiv(smallestSum(volumes, placed), largestVolume))
	}
	if payload := largestDeclared(containers, func(c boundContainer) *big.Int { return c.payload }); payload != nil &&
		payload.Sign() > 0 {
		bound = maxInt(bound, ceilDiv(smallestSum(weights, placed), payload))
	}
	if slots := largestDeclared(containers, func(c boundContainer) *big.Int { return c.maxItems }); slots != nil &&
		slots.Sign() > 0 {
		bound = maxInt(bound, ceilDiv(placed, slots))
	}
	return bound
}

// costBoundOf is L2: the opened cheapest containers the inventory holds, greedily by cost.
func costBoundOf(containers []boundContainer, opened *big.Int) *big.Int {
	cheapestFirst := append([]boundContainer(nil), containers...)
	sort.SliceStable(cheapestFirst, func(left, right int) bool {
		return cheapestFirst[left].costMinor.Cmp(cheapestFirst[right].costMinor) < 0
	})
	total, left := bi(0), opened
	for _, container := range cheapestFirst {
		if left.Sign() <= 0 {
			break
		}
		taken := left
		if container.quantity != nil {
			taken = minInt(container.quantity, left)
		}
		total = add(total, mul(container.costMinor, taken))
		left = sub(left, taken)
	}
	return total
}

// positiveValues are the values above zero.
func positiveValues(containers []boundContainer, value func(boundContainer) *big.Int) []*big.Int {
	var out []*big.Int
	for _, container := range containers {
		if measure := value(container); measure.Sign() > 0 {
			out = append(out, measure)
		}
	}
	return out
}

func smallestOf(values []*big.Int) *big.Int {
	smallest := values[0]
	for _, value := range values[1:] {
		smallest = minInt(smallest, value)
	}
	return smallest
}

func largestOf(values []*big.Int) *big.Int {
	largest := values[0]
	for _, value := range values[1:] {
		largest = maxInt(largest, value)
	}
	return largest
}

// unusedBoundOf is L3: the summed per-container ppm, less the opened - 1 the ceilings can lose.
func unusedBoundOf(volumes []valueRun, shrinks bool, placed *big.Int, containers []boundContainer, opened *big.Int) *big.Int {
	inner := positiveValues(containers, func(c boundContainer) *big.Int { return c.innerVolume })
	if opened.Sign() <= 0 || shrinks || len(inner) == 0 {
		return bi(0)
	}
	scale := bi(scoreScale)
	filled := ceilDiv(mul(largestSum(volumes, placed), scale), smallestOf(inner))
	return maxInt(bi(0), sub(sub(mul(opened, scale), filled), sub(opened, bi(1))))
}

// heightBoundOf is L4: the placed volume over the widest floor, in the tallest container, less
// the opened - 1 the per-container floors can lose.
func heightBoundOf(volumes []valueRun, shrinks bool, placed *big.Int, containers []boundContainer, opened *big.Int) *big.Int {
	floors := positiveValues(containers, func(c boundContainer) *big.Int { return c.baseArea })
	heights := positiveValues(containers, func(c boundContainer) *big.Int { return c.height })
	if opened.Sign() <= 0 || shrinks || len(floors) == 0 || len(heights) == 0 {
		return bi(0)
	}
	required := ceilDiv(smallestSum(volumes, placed), largestOf(floors))
	return maxInt(bi(0), sub(floorQuo(mul(required, bi(scoreScale)), largestOf(heights)), sub(opened, bi(1))))
}

// requestLowerBound is (L0, L1, L2, L3, L4), or nil where the refusal predicate withholds the
// bound. shrinks drops every volume term: an instance that can occupy less than its box stops
// nominal volumes summing.
func requestLowerBound(volumes, weights []valueRun, shrinks bool, containers []boundContainer) []*big.Int {
	volumeCapacity := capacityTotal(containers, func(c boundContainer) *big.Int { return c.usable })
	payloadCapacity := capacityTotal(containers, func(c boundContainer) *big.Int { return c.payload })
	slotCapacity := capacityTotal(containers, func(c boundContainer) *big.Int { return c.maxItems })
	for _, total := range []*big.Int{runSum(volumes), runSum(weights), volumeCapacity, payloadCapacity, slotCapacity} {
		if total != nil && total.Cmp(maxBoundSum) > 0 {
			return nil
		}
	}
	count := runCount(volumes)
	placeable := count
	if len(containers) > 0 {
		if !shrinks {
			placeable = minInt(placeable, fitRuns(volumes, volumeCapacity))
		}
		placeable = minInt(placeable, fitRuns(weights, payloadCapacity))
		if slotCapacity != nil {
			placeable = minInt(placeable, slotCapacity)
		}
	} else {
		placeable = bi(0)
	}
	opened := containerBoundOf(volumes, weights, shrinks, placeable, containers)
	bound := []*big.Int{sub(count, placeable), opened, costBoundOf(containers, opened),
		unusedBoundOf(volumes, shrinks, placeable, containers, opened),
		heightBoundOf(volumes, shrinks, placeable, containers, opened)}
	for _, value := range bound {
		if value.Cmp(maxBoundValue) > 0 {
			return nil
		}
	}
	return bound
}

// boundInputs is the request as the bound reads it: every instance, fixed placements included
// (they are part of their item's quantity), and every declared container type.
func boundInputs(context *checkContext) (volumes, weights []valueRun, shrinks bool, containers []boundContainer) {
	for _, value := range context.items.values {
		spec := value.(*itemSpec)
		quantity := integer(spec.quantity, "quantity")
		volumes = append(volumes, valueRun{spec.nominalVolume(), quantity})
		weights = append(weights, valueRun{spec.weight, quantity})
		shrinks = shrinks || (quantity.Sign() > 0 && (spec.nestingHeight != nil ||
			isText(spec.shapeType, "convex_hull") || isText(spec.shapeType, "compressible")))
	}
	for _, value := range context.containers.values {
		spec := value.(*containerSpec)
		containers = append(containers, boundContainer{innerVolume: spec.volume(), baseArea: mul(spec.inner[0], spec.inner[1]),
			height: spec.inner[2], usable: usableVolume(spec), costMinor: spec.costMinor, payload: spec.maxPayload,
			maxItems: spec.maxItems, quantity: spec.quantity})
	}
	return sortedRuns(volumes), sortedRuns(weights), shrinks, containers
}

// statedBound is the bound in the objective's score order, or nil with the reason none is
// stated.
func statedBound(request, status interface{}, context *checkContext) ([]*big.Int, string) {
	name := field(field(request, "configuration", newJSONObject()), "objective", "default")
	hashKey(name)
	objective, _ := name.(string)
	order, covered := boundOrders[objective]
	if !covered {
		return nil, "objective " + pyRepr(name) + " has no bound"
	}
	for _, value := range context.containers.values {
		if value.(*containerSpec).madeToMeasure != nil {
			return nil, "a container is made to measure"
		}
	}
	if isText(status, "infeasible") {
		return nil, "status is 'infeasible'"
	}
	if isText(status, "invalid_result") {
		return nil, "status is 'invalid_result'"
	}
	volumes, weights, shrinks, containers := boundInputs(context)
	bound := requestLowerBound(volumes, weights, shrinks, containers)
	if bound == nil {
		return nil, "the request is past a declared ceiling"
	}
	var billed *big.Int
	if isBilledObjective(objective) {
		billed = billedTerm(objective, field(request, "configuration", newJSONObject()), context, volumes, weights, shrinks, bound)
		if billed == nil {
			return nil, "no priceable inventory carries a packing that attains the count bound"
		}
	}
	ordered := make([]*big.Int, len(order))
	for index, key := range order {
		ordered[index] = bound[key.position]
		if key.term == billedWeightKey || key.term == landedChargeKey {
			ordered[index] = billed
		} else if key.term != "" {
			ordered[index] = objectiveTerm(key.term, context, volumes, shrinks, containers, bound[0])
		}
		if ordered[index].Cmp(maxBoundValue) > 0 {
			return nil, "the " + objective + " key is past the portable ceiling"
		}
	}
	return ordered, ""
}

// objectiveTerm is the key only one objective ranks by, each conditional on L0 like the five:
// the least value forgone and the least summed top of a packing leaving unpacked behind, and
// the least unpacked share of requested volume any packing scores. O(t log t + c).
func objectiveTerm(name string, context *checkContext, volumes []valueRun, shrinks bool,
	containers []boundContainer, unpacked *big.Int) *big.Int {
	if name == "value_forgone" {
		var values []valueRun
		for _, value := range context.items.values {
			spec := value.(*itemSpec)
			worth := bi(0)
			if truthy(spec.value) {
				worth = integer(spec.value, "value")
			}
			values = append(values, valueRun{worth, integer(spec.quantity, "quantity")})
		}
		return smallestSum(sortedRuns(values), unpacked)
	}
	if shrinks {
		return bi(0)
	}
	if name == "achieved_height" {
		placed := sub(runCount(volumes), unpacked)
		floors := positiveValues(containers, func(c boundContainer) *big.Int { return c.baseArea })
		if placed.Sign() <= 0 || len(floors) == 0 {
			return bi(0)
		}
		return ceilDiv(smallestSum(volumes, placed), largestOf(floors))
	}
	requested := runSum(volumes)
	capacity := capacityTotal(containers, func(c boundContainer) *big.Int { return c.usable })
	if requested.Sign() == 0 || capacity == nil {
		return bi(0)
	}
	return ceilDiv(mul(maxInt(bi(0), sub(requested, capacity)), bi(scoreScale)), requested)
}

// departure is the first position where score leaves bound and the sign of the difference,
// or -1 when it leaves nowhere. Lexicographic, because each bound holds only over packings
// attaining the ones before it.
func departure(score, bound []*big.Int) (position, sign int) {
	for index := 0; index < len(score) && index < len(bound); index++ {
		if order := score[index].Cmp(bound[index]); order != 0 {
			return index, order
		}
	}
	return -1, 0
}

// countValues is the list when it is 1 to 5 non-negative integers (booleans are not), or nil.
func countValues(emitted interface{}) []*big.Int {
	list, ok := emitted.([]interface{})
	if !ok || len(list) < 1 || len(list) > 5 {
		return nil
	}
	counts := make([]*big.Int, len(list))
	for index, value := range list {
		number := strictInt(value)
		if number == nil || number.Sign() < 0 {
			return nil
		}
		counts[index] = number
	}
	return counts
}

func sameInts(left, right []*big.Int) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].Cmp(right[index]) != 0 {
			return false
		}
	}
	return true
}

// expectedGap is the gap a correct result carries at position key, nil fields for none.
type expectedGap struct {
	key, absolute, denominator *big.Int
}

func gapFieldMatches(name string, actual interface{}, expected expectedGap) bool {
	switch name {
	case "gap_key":
		return integerMatches(actual, expected.key)
	case "absolute_gap":
		return integerMatches(actual, expected.absolute)
	}
	if expected.denominator == nil {
		return actual == nil
	}
	object, ok := actual.(*jsonObject)
	if !ok || len(object.keys) != 2 {
		return false
	}
	return integerMatches(get(object, "numerator", nil), expected.absolute) &&
		integerMatches(get(object, "denominator", nil), expected.denominator)
}

// integerMatches is the field absent or null where expected is nil, else an integer (not a
// boolean) equal to it.
func integerMatches(actual interface{}, expected *big.Int) bool {
	if expected == nil {
		return actual == nil
	}
	number := strictInt(actual)
	return number != nil && number.Cmp(expected) == 0
}

func gapText(name string, expected expectedGap) string {
	switch {
	case name == "gap_key" && expected.key != nil:
		return expected.key.String()
	case name == "absolute_gap" && expected.absolute != nil:
		return expected.absolute.String()
	case name == "relative_gap" && expected.denominator != nil:
		return expected.absolute.String() + "/" + expected.denominator.String()
	}
	return "absent"
}

// checkReportedBound holds lower_bound to the recomputed prefix, and the gap to it and the
// score.
func checkReportedBound(emitted, score, bound []*big.Int, at int, fact interface{}, issues *[]ResultIssue) {
	prefix := bound
	if len(emitted) < len(bound) {
		prefix = bound[:len(emitted)]
	}
	if !sameInts(emitted, prefix) {
		*issues = append(*issues, ResultIssue{"optimality_bound_mismatch",
			"reported " + intList(emitted) + ", recomputed " + intList(prefix)})
	}
	length, gap := len(bound), expectedGap{}
	if at >= 0 {
		length = at + 1
		gap.key, gap.absolute = bi(int64(at)), sub(score[at], bound[at])
		if bound[at].Sign() != 0 {
			gap.denominator = bound[at]
		}
	}
	if len(emitted) != length {
		*issues = append(*issues, ResultIssue{"optimality_gap_mismatch",
			"lower_bound has " + bi(int64(len(emitted))).String() + " entries, expected " + bi(int64(length)).String()})
	}
	for _, name := range gapFields {
		if !gapFieldMatches(name, get(fact, name, nil), gap) {
			*issues = append(*issues, ResultIssue{"optimality_gap_mismatch", name + " should be " + gapText(name, gap)})
		}
	}
}

// checkOptimalityBound is the bound and the gap recomputed from the request, and the one route
// to optimal they open. Absence is never an issue: it makes no claim, so it cannot make a false
// one, and results from producers that predate the field stay valid.
func checkOptimalityBound(request, result interface{}, context *checkContext, score []*big.Int,
	issues *[]ResultIssue) {
	fact := member(result, "optimality")
	status := member(result, "status")
	bound, withheld := statedBound(request, status, context)
	at, sign := -1, 0
	if bound != nil {
		at, sign = departure(score, bound)
	}
	below := sign < 0
	if below {
		*issues = append(*issues, ResultIssue{"score_below_bound", "score[" + bi(int64(at)).String() + "] is " +
			score[at].String() + ", below its lower bound " + bound[at].String()})
	}
	emitted := get(fact, "lower_bound", nil)
	if emitted != nil && at >= 0 && sub(score[at], bound[at]).Cmp(maxBoundValue) > 0 {
		*issues = append(*issues, ResultIssue{"optimality_gap_mismatch", "the gap exceeds the portable result ceiling"})
	}
	counts := countValues(emitted)
	switch {
	case emitted == nil:
		for _, name := range gapFields {
			if get(fact, name, nil) != nil {
				*issues = append(*issues, ResultIssue{"optimality_gap_mismatch", "a gap is reported without lower_bound"})
				break
			}
		}
	case counts == nil:
		*issues = append(*issues, ResultIssue{"optimality_bound_mismatch",
			"lower_bound must be a list of 1 to 5 non-negative integers"})
	case bound == nil:
		*issues = append(*issues, ResultIssue{"optimality_bound_mismatch",
			"lower_bound is reported where no bound is stated: " + withheld})
	case below:
		*issues = append(*issues, ResultIssue{"optimality_bound_mismatch",
			"lower_bound is reported for a score below the recomputed bound"})
	default:
		checkReportedBound(counts, score, bound, at, fact, issues)
	}
	attained := bound != nil && at < 0
	complete := truthy(member(result, "complete"))
	if isText(status, "optimal") && !(complete && attained) {
		*issues = append(*issues, ResultIssue{"result_fact_mismatch",
			"status 'optimal' requires a complete result that attains the recomputed lower bound"})
	}
	claimsAttainment := counts != nil && sameInts(counts, score)
	if isText(status, "feasible") && complete && claimsAttainment {
		*issues = append(*issues, ResultIssue{"result_fact_mismatch",
			"status is 'feasible', but the result attains its lower_bound; expected 'optimal'"})
	}
	if isText(get(fact, "code", nil), "proven_optimal") && !claimsAttainment {
		*issues = append(*issues, ResultIssue{"unproven_optimality_claim",
			"optimality.code is 'proven_optimal' without an attained lower_bound"})
	}
}
