// Package nested packs level by level: what one level packs becomes the items of the next,
// so units go into cartons and cartons go onto pallets in one call.
package nested

import (
	"errors"
	"fmt"
	"sort"

	"github.com/packvium/packvium-go/algorithm"
	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/packer"
	"github.com/packvium/packvium-go/result"
)

// Level is one tier of the nesting: its name, the containers offered at it, and the
// configuration it is solved with (nil for the balanced defaults).
type Level struct {
	Name       string
	Containers []*domain.Container
	Config     *config.PackingConfig
}

// Result holds one packing result per level that was attempted.
type Result struct {
	Levels []*result.PackingResult
}

// ErrBeamWidth is the refusal of a level beam width below one.
var ErrBeamWidth = errors.New("level_beam_width must be a positive integer")

// chain is one sequence of level results, and the items its last level hands up.
type chain struct {
	results []*result.PackingResult
	handoff []*domain.Item
}

// Pack solves each level in turn with the greedy chain, PackWithBeam at width 1. It stops
// after the first level that leaves an item behind, because the next level would otherwise
// ship an incomplete load as if it were complete. O(levels) packing calls.
func Pack(items []*domain.Item, levels []Level) (*Result, error) {
	return PackWithBeam(items, levels, 1)
}

// PackWithBeam carries the width best chains from one level to the next. A chain extends by
// packing its handoff against the level's whole container list and, when width > 1 and the
// level offers more than one, against each container alone. Chains rank by their outermost
// result's score, then each earlier level's outward in, then generation order; two chains
// handing up the same multiset of (container type, billed dimensions, gross weight) keep only
// the better. A level with no complete candidate ends every chain, and the best incomplete
// one is the answer. Width 1 is exactly the greedy chain. At most L * width * (T + 1) level
// packs for L levels offering at most T containers each.
func PackWithBeam(items []*domain.Item, levels []Level, width int) (*Result, error) {
	if width < 1 {
		return nil, ErrBeamWidth
	}
	beam := []chain{{handoff: append([]*domain.Item(nil), items...)}}
	for _, level := range levels {
		ranked, err := rankedExtensions(level, beam, width)
		if err != nil {
			return nil, err
		}
		complete := make([]chain, 0, len(ranked))
		for _, candidate := range ranked {
			if last(candidate).Complete() {
				complete = append(complete, candidate)
			}
		}
		if len(complete) == 0 {
			return &Result{ranked[0].results}, nil
		}
		if beam, err = distinctHandoffs(complete, width); err != nil {
			return nil, err
		}
	}
	return &Result{beam[0].results}, nil
}

func last(candidate chain) *result.PackingResult { return candidate.results[len(candidate.results)-1] }

// rankedExtensions is every extension of every chain in the beam, sorted stably by the
// chain's scores from the outermost level in, so generation order is the final tie-break.
func rankedExtensions(level Level, beam []chain, width int) ([]chain, error) {
	cfg := level.Config
	if cfg == nil {
		balanced, err := config.New(config.Default(config.Balanced))
		if err != nil {
			return nil, err
		}
		cfg = balanced
	}
	solver := packer.New(cfg, algorithm.NoExtensions())
	var extensions []chain
	for _, current := range beam {
		for _, offer := range offers(level.Containers, width) {
			packed, err := solver.Pack(current.handoff, offer)
			if err != nil {
				return nil, err
			}
			results := append(append([]*result.PackingResult(nil), current.results...), packed)
			extensions = append(extensions, chain{results: results})
		}
	}
	sort.SliceStable(extensions, func(i, j int) bool {
		return compareChains(extensions[i].results, extensions[j].results) < 0
	})
	return extensions, nil
}

// offers are the container lists a level packs a handoff against: the whole list, and each
// container alone when the beam is wider than one and there is more than one to choose.
func offers(containers []*domain.Container, width int) [][]*domain.Container {
	listed := [][]*domain.Container{containers}
	if width > 1 && len(containers) > 1 {
		for _, container := range containers {
			listed = append(listed, []*domain.Container{container})
		}
	}
	return listed
}

// compareChains orders two chains of equal length by their scores, outermost level first,
// each score compared as a tuple.
func compareChains(left, right []*result.PackingResult) int {
	for index := len(left) - 1; index >= 0; index-- {
		if order := compareScores(left[index].Score, right[index].Score); order != 0 {
			return order
		}
	}
	return 0
}

func compareScores(left, right []int64) int {
	for index := 0; index < len(left) && index < len(right); index++ {
		if left[index] != right[index] {
			if left[index] < right[index] {
				return -1
			}
			return 1
		}
	}
	return len(left) - len(right)
}

// distinctHandoffs keeps the best chain for each distinct handoff, at most width of them, and
// builds the items each hands up.
func distinctHandoffs(ranked []chain, width int) ([]chain, error) {
	kept := make([]chain, 0, width)
	seen := map[string]bool{}
	for _, candidate := range ranked {
		key := handoffKey(last(candidate))
		if seen[key] {
			continue
		}
		seen[key] = true
		handoff, err := handedUp(last(candidate))
		if err != nil {
			return nil, err
		}
		candidate.handoff = handoff
		kept = append(kept, candidate)
		if len(kept) == width {
			break
		}
	}
	return kept, nil
}

// handoffKey is the multiset of what a level hands up: instance numbers and emission order
// are not part of a packing's contract, so two engines must collapse the same chains.
func handoffKey(packed *result.PackingResult) string {
	entries := make([]string, len(packed.Containers))
	for index, container := range packed.Containers {
		billed := container.BilledDimensions()
		// The type id is quoted, so no id can run into the numbers after it.
		entries[index] = fmt.Sprintf("%q %d %d %d %d", container.Container().ID(), billed.Length().Ticks(),
			billed.Width().Ticks(), billed.Height().Ticks(), container.GrossWeight().Ticks())
	}
	sort.Strings(entries)
	return fmt.Sprint(entries)
}

// handedUp is each packed container as one item of the next level. A packed container travels
// upright, with no load limit of its own.
func handedUp(packed *result.PackingResult) ([]*domain.Item, error) {
	next := make([]*domain.Item, 0, len(packed.Containers))
	for _, container := range packed.Containers {
		item, err := container.AsItem("", true, nil)
		if err != nil {
			return nil, err
		}
		next = append(next, item)
	}
	return next, nil
}
