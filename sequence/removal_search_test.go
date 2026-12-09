package sequence

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/packvium/packvium-go/domain"
)

// The removal search must answer exactly what the rescan it replaced answered: the same
// order, or the same error naming the same boxes. The corpus pins this path thinly, so the
// two are compared here on generated scenes: boxes resting on and standing in front of each
// other, several stops and boxes on none, under every set of allowed directions.

// rescanLowestRemovable is the search removalSearch replaced: the lowest index among
// candidates with nothing remaining resting on it and some allowed direction clear of what
// remains, rescanned from scratch at every step. O(n^2 * d) per step.
func rescanLowestRemovable(candidates []int, remaining presentSet, graph DependencyGraph, boxes []domain.Box,
	container domain.Dimensions, directions []string) (int, bool) {
	for _, index := range candidates {
		if anyPresent(graph.dependsOn[index], remaining) {
			continue
		}
		if _, clear := clearDirection(index, boxes, remaining, container, directions); clear {
			return index, true
		}
	}
	return 0, false
}

func rescanRemovalOrder(boxes []domain.Box, container domain.Dimensions, directions []string) ([]int, error) {
	graph := BuildUnloadingGraph(boxes)
	present := allPresent(len(boxes))
	order := make([]int, 0, len(boxes))
	for len(order) < len(boxes) {
		remaining := presentIndexes(present)
		chosen, found := rescanLowestRemovable(remaining, present, graph, boxes, container, directions)
		if !found {
			return nil, newSequenceError(remaining)
		}
		order = append(order, chosen)
		present[chosen] = false
	}
	if err := ReplayRemovalOrder(boxes, container, order, directions); err != nil {
		return nil, err
	}
	return order, nil
}

func rescanRouteRemovalOrder(boxes []domain.Box, stops []*int64, container domain.Dimensions,
	directions []string) ([]int, error) {
	graph := BuildUnloadingGraph(boxes)
	remaining := allPresent(len(boxes))
	var order []int
	for _, stop := range distinctStops(stops) {
		var due []int
		for index := range boxes {
			if index < len(stops) && stops[index] != nil && *stops[index] == stop {
				due = append(due, index)
			}
		}
		for len(due) > 0 {
			chosen, found := rescanLowestRemovable(due, remaining, graph, boxes, container, directions)
			if !found {
				return nil, &RouteSequenceError{stop, sortedCopy(due)}
			}
			order = append(order, chosen)
			remaining[chosen] = false
			due = without(due, chosen)
		}
	}
	return order, nil
}

// generatedScene fills some cells of a 4 x 3 x 3 grid of 10-tick cells with a box each.
// Half the boxes start on their cell's floor and half fill it to its ceiling, so boxes often
// rest on each other; the rest are shrunk or shifted so that sweeps cross partially.
func generatedScene(random *rand.Rand) ([]domain.Box, domain.Dimensions) {
	var boxes []domain.Box
	for x := int64(0); x < 4; x++ {
		for y := int64(0); y < 3; y++ {
			for z := int64(0); z < 3; z++ {
				if random.Intn(3) == 0 {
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
				boxes = append(boxes, box(x*10+offset[0], y*10+offset[1], z*10+offset[2], size[0], size[1], size[2]))
			}
		}
	}
	return boxes, domain.MustDimensions(40, 30, 30)
}

// generatedStops puts each box on one of three stops, or on none.
func generatedStops(random *rand.Rand, count int) []*int64 {
	stops := make([]*int64, count)
	for index := range stops {
		if stop := int64(random.Intn(4)); stop > 0 {
			stops[index] = &stop
		}
	}
	return stops
}

// everyDirectionSet is all 64 subsets of the six walls, the empty one included, each in
// the canonical order.
func everyDirectionSet() [][]string {
	var sets [][]string
	for mask := 0; mask < 1<<len(domain.AllDirections); mask++ {
		var set []string
		for bit, direction := range domain.AllDirections {
			if mask&(1<<bit) != 0 {
				set = append(set, direction)
			}
		}
		sets = append(sets, set)
	}
	return sets
}

func outcome(order []int, err error) string {
	if err != nil {
		return fmt.Sprintf("%T %v", err, err)
	}
	return fmt.Sprint(order)
}

// removedAfterCounting is how many boxes the search removed through their blocker counts,
// so the test knows the counted path ran and not only the early-exit scan.
func removedAfterCounting(boxes []domain.Box, inner domain.Dimensions, directions []string) int {
	search := newRemovalSearch(boxes, inner, directions)
	every := make([]int, len(boxes))
	for index := range every {
		every[index] = index
	}
	removed := 0
	for {
		chosen, found := search.nextRemovable(every)
		if !found {
			return removed
		}
		if search.states[chosen] == exitCounted {
			removed++
		}
		search.remove(chosen)
	}
}

func TestTheRemovalSearchAnswersAsTheRescanDid(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	sets := everyDirectionSet()
	compared, refused, viaCounts := 0, 0, 0
	for scene := 0; scene < 120; scene++ {
		boxes, inner := generatedScene(random)
		stops := generatedStops(random, len(boxes))
		for _, directions := range sets {
			viaCounts += removedAfterCounting(boxes, inner, directions)
			for _, pair := range []struct {
				name           string
				search, rescan func() ([]int, error)
			}{
				{"removal",
					func() ([]int, error) { return SafeRemovalOrder(boxes, inner, directions) },
					func() ([]int, error) { return rescanRemovalOrder(boxes, inner, directions) }},
				{"route removal",
					func() ([]int, error) { return SafeRouteRemovalOrder(boxes, stops, inner, directions) },
					func() ([]int, error) { return rescanRouteRemovalOrder(boxes, stops, inner, directions) }},
			} {
				order, err := pair.search()
				expectedOrder, expectedErr := pair.rescan()
				if !reflect.DeepEqual(order, expectedOrder) || outcome(order, err) != outcome(expectedOrder, expectedErr) {
					t.Fatalf("scene %d, %s, directions %v: search %s, rescan %s", scene, pair.name, directions,
						outcome(order, err), outcome(expectedOrder, expectedErr))
				}
				compared++
				if err != nil {
					refused++
				}
			}
		}
	}
	// Counted, so a generator that only ever produced one kind of answer cannot read as a pass.
	if refused == 0 || refused == compared || viaCounts == 0 {
		t.Fatalf("%d of %d comparisons refused, %d boxes removed through their counts: the scenes do not "+
			"exercise every path", refused, compared, viaCounts)
	}
	t.Logf("removal search: %d orders and errors identical to the rescan's, %d of them errors; %d boxes removed "+
		"through their blocker counts", compared, refused, viaCounts)
}
