package validation

import (
	"math/big"
	"math/rand"
	"reflect"
	"sort"
	"strconv"
	"testing"
)

// The route-removal check must give exactly the verdicts the per-step sweep it replaced gave.
// The corpus pins this path thinly, so the two are compared here on generated scenes: items
// resting on and standing in front of each other, several stops and items on none, under
// every set of doors.

// sweepingRouteRemovalOrder is the check exitBlockers replaced: every due item's exits swept
// against every present item at every step.
func sweepingRouteRemovalOrder(label *packedLabel, entries []*placementEntry, directAbove []map[int]bool,
	container [3]*big.Int, doors []string, issues *[]ResultIssue) {
	stops := map[int]*big.Int{}
	var distinct []*big.Int
	for index, entry := range entries {
		if entry.spec == nil || entry.spec.stopIndex == nil {
			continue
		}
		stops[index] = entry.spec.stopIndex
		known := false
		for _, stop := range distinct {
			known = known || stop.Cmp(entry.spec.stopIndex) == 0
		}
		if !known {
			distinct = append(distinct, entry.spec.stopIndex)
		}
	}
	if len(stops) == 0 {
		return
	}
	directions := doors
	if len(directions) == 0 {
		directions = exitDirections
	}
	sort.Slice(distinct, func(left, right int) bool { return distinct[left].Cmp(distinct[right]) < 0 })
	present := map[int]bool{}
	for index := range entries {
		present[index] = true
	}
	for _, stop := range distinct {
		due := map[int]bool{}
		for index, value := range stops {
			if value.Cmp(stop) == 0 && present[index] {
				due[index] = true
			}
		}
		for len(due) > 0 {
			chosen := -1
			for _, item := range sortedIndices(due) {
				blocked := false
				for above := range directAbove[item] {
					blocked = blocked || present[above]
				}
				if blocked || !sweptClearExit(item, entries, present, container, directions) {
					continue
				}
				if chosen < 0 || compare(entries[item].id, entries[chosen].id) < 0 {
					chosen = item
				}
			}
			if chosen < 0 {
				var names []interface{}
				for _, index := range sortedIndices(due) {
					names = append(names, entries[index].id)
				}
				sortValues(names)
				*issues = append(*issues, ResultIssue{"unloading_order_violation", label.String() + ": stop " +
					stop.String() + " cannot fully unload " + reprList(names) + " before the route moves on"})
				return
			}
			delete(present, chosen)
			delete(due, chosen)
		}
	}
}

func sweptClearExit(item int, entries []*placementEntry, present map[int]bool, container [3]*big.Int,
	directions []string) bool {
	for _, direction := range directions {
		region := sweptRegion(entries[item].envelope, container, direction)
		blocked := false
		for _, other := range sortedIndices(present) {
			if other != item && region.intersects(entries[other].envelope) {
				blocked = true
				break
			}
		}
		if !blocked {
			return true
		}
	}
	return false
}

// generatedRoute fills about half the cells of a 4 x 3 x 3 grid of 10-tick cells with an item each, on
// one of three stops or on none. Half the items start on their cell's floor and half fill it
// to its ceiling, so items often rest on each other; the rest are shrunk or shifted so that
// exits cross partially. Ids are written so that their order is not the index order.
func generatedRoute(random *rand.Rand) ([]*placementEntry, []map[int]bool) {
	var entries []*placementEntry
	for x := int64(0); x < 4; x++ {
		for y := int64(0); y < 3; y++ {
			for z := int64(0); z < 3; z++ {
				if random.Intn(2) == 0 {
					continue
				}
				var offset, size [3]int64
				for axis := range offset {
					if random.Intn(2) == 1 {
						offset[axis] = int64(random.Intn(3))
					}
					size[axis] = 10 - offset[axis]
					if random.Intn(2) == 1 {
						size[axis] -= int64(random.Intn(int(size[axis])))
					}
				}
				spec := &itemSpec{}
				if stop := random.Intn(4); stop > 0 {
					spec.stopIndex = big.NewInt(int64(stop))
				}
				entries = append(entries, &placementEntry{
					id: "item-" + strconv.Itoa(random.Intn(1000)) + "-" + strconv.Itoa(len(entries)),
					envelope: newCuboid(bi(x*10+offset[0]), bi(y*10+offset[1]), bi(z*10+offset[2]),
						bi(size[0]), bi(size[1]), bi(size[2])),
					spec: spec,
				})
			}
		}
	}
	directAbove := make([]map[int]bool, len(entries))
	for lower, below := range entries {
		directAbove[lower] = map[int]bool{}
		for upper, above := range entries {
			if above.envelope.z.Cmp(below.envelope.z2) == 0 && footprintsOverlap(below.envelope, above.envelope) {
				directAbove[lower][upper] = true
			}
		}
	}
	return entries, directAbove
}

func footprintsOverlap(left, right cuboid) bool {
	return left.x.Cmp(right.x2) < 0 && right.x.Cmp(left.x2) < 0 && left.y.Cmp(right.y2) < 0 && right.y.Cmp(left.y2) < 0
}

func TestTheRouteRemovalCheckJudgesAsTheSweepDid(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	container := [3]*big.Int{bi(40), bi(30), bi(30)}
	label := &packedLabel{text: "truck"}
	compared, violations := 0, 0
	for scene := 0; scene < 150; scene++ {
		entries, directAbove := generatedRoute(random)
		for mask := 0; mask < 1<<len(exitDirections); mask++ {
			var doors []string
			for bit, direction := range exitDirections {
				if mask&(1<<bit) != 0 {
					doors = append(doors, direction)
				}
			}
			var counted, swept []ResultIssue
			checkRouteRemovalOrder(label, entries, directAbove, container, doors, &counted)
			sweepingRouteRemovalOrder(label, entries, directAbove, container, doors, &swept)
			if !reflect.DeepEqual(counted, swept) {
				t.Fatalf("scene %d, doors %v: counted %v, swept %v", scene, doors, counted, swept)
			}
			compared++
			if len(swept) > 0 {
				violations++
			}
		}
	}
	// Counted, so a generator that only ever produced one verdict cannot read as a pass.
	if violations == 0 || violations == compared {
		t.Fatalf("%d of %d verdicts are violations: the scenes do not exercise both verdicts", violations, compared)
	}
	t.Logf("route removal: %d verdicts identical to the per-step sweep's, %d of them violations", compared, violations)
}
