package sequence

import "github.com/packvium/packvium-go/domain"

// exitState is what the removal search knows about one box's way out: never tested, found
// blocked once, or counted (each direction's sweep with its present blockers). A box found
// removable is removed at once, so no state records that.
type exitState int

const (
	exitUntested exitState = iota
	exitBlocked
	exitCounted
)

// countedExit is one allowed direction's sweep and how many present boxes stand in it.
type countedExit struct {
	sweep    domain.Sweep
	blockers int
}

// removalSearch is the lowest-index-first removal search. It answers exactly what a rescan
// from index 0 after every removal would. A box found blocked by the early-exit scan is only
// marked; blocked a second time it gets per-direction blocker counts that each removal
// lowers, so it is never tested against the whole scene again. A scene whose first box is
// usually removable never pays for counts at all.
//
// Worst case O(n^2 * d) for n boxes and d directions: each box is scanned once with early
// exit, counted once in O(n * d), then costs O(d) per removal, where rescanning cost
// O(n^3 * d). O(n * d) memory.
type removalSearch struct {
	boxes      []domain.Box
	container  domain.Dimensions
	directions []string
	present    presentSet
	// restingOnTop is how many present boxes still rest on each box; supporters is what
	// each box rests on.
	restingOnTop []int
	supporters   [][]int
	states       []exitState
	exits        [][]countedExit
}

func newRemovalSearch(boxes []domain.Box, container domain.Dimensions, directions []string) *removalSearch {
	graph := BuildUnloadingGraph(boxes)
	search := &removalSearch{
		boxes: boxes, container: container, directions: directions, present: allPresent(len(boxes)),
		restingOnTop: make([]int, len(boxes)), supporters: make([][]int, len(boxes)),
		states: make([]exitState, len(boxes)), exits: make([][]countedExit, len(boxes)),
	}
	for lower, riders := range graph.dependsOn {
		search.restingOnTop[lower] = len(riders)
		for _, rider := range riders {
			search.supporters[rider] = append(search.supporters[rider], lower)
		}
	}
	return search
}

// nextRemovable is the first of candidates, in their order, that is present and removable
// now.
func (s *removalSearch) nextRemovable(candidates []int) (int, bool) {
	for _, index := range candidates {
		if s.present[index] && s.removable(index) {
			return index, true
		}
	}
	return 0, false
}

// remove takes removed out of the scene: every counted exit it stood in is one blocker
// lighter, and every box it rested on carries one rider fewer. O(n * d).
func (s *removalSearch) remove(removed int) {
	s.present[removed] = false
	box := s.boxes[removed]
	for index, state := range s.states {
		if state != exitCounted {
			continue
		}
		for direction := range s.exits[index] {
			if s.exits[index][direction].sweep.Intersects(box) {
				s.exits[index][direction].blockers--
			}
		}
	}
	for _, lower := range s.supporters[removed] {
		s.restingOnTop[lower]--
	}
	s.supporters[removed] = nil
}

func (s *removalSearch) removable(index int) bool {
	if s.restingOnTop[index] > 0 {
		return false
	}
	switch s.states[index] {
	case exitUntested:
		s.states[index] = exitBlocked
		_, clear := clearDirection(index, s.boxes, s.present, s.container, s.directions)
		return clear
	case exitBlocked:
		s.exits[index] = s.countBlockers(index)
		s.states[index] = exitCounted
	}
	for _, exit := range s.exits[index] {
		if exit.blockers == 0 {
			return true
		}
	}
	return false
}

// countBlockers is each allowed direction's sweep with the present boxes standing in it.
// O(n * d).
func (s *removalSearch) countBlockers(index int) []countedExit {
	counted := make([]countedExit, len(s.directions))
	for position, direction := range s.directions {
		region := sweep(s.boxes[index], s.container, direction)
		blockers := 0
		for other, here := range s.present {
			if here && other != index && region.Intersects(s.boxes[other]) {
				blockers++
			}
		}
		counted[position] = countedExit{region, blockers}
	}
	return counted
}
