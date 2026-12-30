package algorithm

import (
	"math/big"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/ints"
)

// finishingTypeLimit is the container types a round of finishing an order may try.
const finishingTypeLimit = 8

// finishBest finishes the portfolio's best result, ranked by plan score and then by start id,
// in place. Only the best, so a start that packed everything is never replaced. results is
// not empty.
func (o *SolverOrchestrator) finishBest(results []RawSolution, containers []*domain.Container,
	cfg *config.PackingConfig, deadline *Deadline, fixed int) {
	best := 0
	var bestScore ObjectiveScore
	for index, raw := range results {
		score := planScore(plan{packed: raw.Containers}, unpackedInstances(raw.Unpacked), cfg)
		if bestScore != nil {
			order := score.Compare(bestScore)
			if order > 0 || (order == 0 && raw.SolverName >= results[best].SolverName) {
				continue
			}
		}
		best, bestScore = index, score
	}
	results[best] = o.finishedOrder(results[best], containers, cfg, deadline, fixed)
}

// finishedOrder is raw with its leftover units placed, when the effort budget cut
// it.
//
// A budget spent choosing among container types leaves units behind that a few more placements
// would ship. This step does not choose: it tops up the container opened last, unless that is
// one of the fixed, then opens further ones, trying at most finishingTypeLimit types a round.
// It spends at most the start's budget once more. That work is outside the reported counters,
// which stay within the caller's limits, and the answer still says the budget stopped
// the search. A container its rate table cannot price is never kept: it would turn a shippable
// answer into a refusal.
func (o *SolverOrchestrator) finishedOrder(raw RawSolution, containers []*domain.Container,
	cfg *config.PackingConfig, deadline *Deadline, fixed int) RawSolution {
	if len(raw.Unpacked) == 0 || !raw.EffortLimitReached {
		return raw
	}
	stats := &SearchStats{}
	budget := deadline.WithEffort(cfg.EffortBudget(), stats)
	greedy := startConfigFor("volume:greedy", cfg)
	solver := NewExtremePointSolver(o.customConstraints, o.scorer)
	planner := o.planner()
	packed := append([]*domain.PackedContainer(nil), raw.Containers...)
	remaining := volumeOrder(unpackedInstances(raw.Unpacked), greedy)

	filled := func(container *domain.Container, sequence int64,
		units []domain.ItemInstance) (SingleContainerSolution, bool) {
		var one SingleContainerSolution
		if budget.Expired() || untilTimeLimit(func() {
			one, _ = planner.trial(solver, container, sequence, units, greedy, stats, budget)
		}) {
			return one, false
		}
		if one.State.PlacementCount() == 0 {
			return one, false
		}
		committed, _ := commitState(one.State)
		return one, UnpriceableContainer([]*domain.PackedContainer{committed}, greedy) == nil
	}

	if len(packed) > fixed {
		last := packed[len(packed)-1]
		var declared *domain.Container
		for _, container := range containers {
			if container.ID() == last.Container().ID() {
				declared = container
				break
			}
		}
		var units []domain.ItemInstance
		for _, placement := range last.ExpandPlacements() {
			units = append(units, placement.Instance())
		}
		held := int64(len(units))
		units = volumeOrder(append(units, remaining...), greedy)
		if one, ok := filled(declared, last.Sequence(), units); ok && one.State.PlacementCount() > held {
			committed, ids := commitState(one.State)
			packed[len(packed)-1] = committed
			remaining = withoutIDs(units, ids)
		}
	}

	maximum := int64(len(packed) + len(remaining))
	if limit := greedy.MaxContainers(); limit != nil {
		maximum = *limit
	}
	for len(remaining) > 0 && int64(len(packed)) < maximum {
		var best *SingleContainerSolution
		var bestScore SortKey
		for _, container := range finishingTypes(remaining, containers, openedByType(packed), greedy) {
			one, ok := filled(container, nextSequence(packed, container.ID()), remaining)
			if !ok {
				continue
			}
			score := planner.roundScore(one, len(remaining), greedy, false)
			if best == nil || score.Compare(bestScore) < 0 {
				solved := one
				best, bestScore = &solved, score
			}
			if one.State.PlacementCount() == int64(len(remaining)) {
				break
			}
		}
		if best == nil {
			break
		}
		committed, ids := commitState(best.State)
		packed = append(packed, committed)
		remaining = withoutIDs(remaining, ids)
	}

	finished := planScore(plan{packed: packed}, remaining, greedy)
	if finished.Compare(planScore(plan{packed: raw.Containers}, unpackedInstances(raw.Unpacked), greedy)) >= 0 {
		return raw
	}
	stated := make(map[string]domain.UnpackedItem, len(raw.Unpacked))
	for _, unpacked := range raw.Unpacked {
		stated[unpacked.Instance.ID()] = unpacked
	}
	left := make([]domain.UnpackedItem, len(remaining))
	for index, unit := range remaining {
		unpacked, ok := stated[unit.ID()]
		if !ok {
			unpacked = domain.NewUnpackedItem(unit, "effort_limit", nil)
		}
		left[index] = unpacked
	}
	raw.Containers, raw.Unpacked, raw.Exhaustive = packed, left, false
	return raw
}

func volumeOrder(units []domain.ItemInstance, cfg *config.PackingConfig) []domain.ItemInstance {
	return sortInstances(units, func(unit domain.ItemInstance) SortKey { return volumeOrderKey(unit, cfg) })
}

func nextSequence(packed []*domain.PackedContainer, id string) int64 {
	highest := int64(0)
	for _, container := range packed {
		if container.Container().ID() == id {
			highest = ints.Max(highest, container.Sequence())
		}
	}
	return highest + 1
}

// finishingTypes are the container types worth a trial for these units: the cheapest that could
// hold them all by size, volume and weight, then the roomiest that could. Where none could, the
// roomiest that hold any unit. For u units, T types and d distinct items,
// expected O(u + T log(T+1) + T*d) with bounded eligibility checks.
func finishingTypes(units []domain.ItemInstance, containers []*domain.Container, opened map[string]int64,
	cfg *config.PackingConfig) []*domain.Container {
	var distinct []domain.ItemInstance
	seen := map[string]bool{}
	volume := new(big.Int)
	weight := int64(0)
	for _, unit := range units {
		if id := unit.Item().ID(); !seen[id] {
			seen[id] = true
			distinct = append(distinct, unit)
		}
		volume.Add(volume, domain.ItemOccupiedVolume(unit))
		weight = saturatingAdd(weight, unit.Item().Weight().Ticks())
	}

	holds := func(container *domain.Container, unit domain.ItemInstance) bool {
		homes := unit.Item().EligibleContainerTags()
		return (homes.Len() == 0 || homes.Intersects(container.Tags())) && fitsSomewhere(unit,
			[]*domain.Container{container}, unit.Item().AllowedRotations(), cfg.Clearance())
	}
	couldHoldAll := func(container *domain.Container) bool {
		payload := container.MaxPayload()
		if container.InnerDimensions().Volume().Cmp(volume) < 0 || (payload != nil && payload.Ticks() < weight) {
			return false
		}
		for _, unit := range distinct {
			if !holds(container, unit) {
				return false
			}
		}
		return true
	}

	var inStock []*domain.Container
	for _, container := range containers {
		if quantity := container.Quantity(); quantity == nil || opened[container.ID()] < *quantity {
			inStock = append(inStock, container)
		}
	}
	order := stableOrder(len(inStock), func(index int) SortKey {
		container := inStock[index]
		return SortKey{Big(negated(container.InnerDimensions().Volume())), Int(container.CostMinor()),
			Str(container.ID())}
	})
	var chosen []*domain.Container
	for _, container := range orderedContainers(inStock) {
		if couldHoldAll(container) {
			chosen = append(chosen, container)
			if len(chosen) == finishingTypeLimit-1 {
				break
			}
		}
	}
	if len(chosen) == 0 {
		for _, index := range order {
			for _, unit := range distinct {
				if holds(inStock[index], unit) {
					chosen = append(chosen, inStock[index])
					break
				}
			}
			if len(chosen) == finishingTypeLimit {
				break
			}
		}
		return chosen
	}
	for _, index := range order {
		most := inStock[index]
		if !couldHoldAll(most) {
			continue
		}
		for _, container := range chosen {
			if container == most {
				return chosen
			}
		}
		return append(chosen, most)
	}
	return chosen
}
