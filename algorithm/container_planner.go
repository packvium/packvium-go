package algorithm

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/constraint"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/ints"
)

// containerPlanner spreads one start's items across containers: greedily, one container per
// round, or as a beam over whole container plans when containerPlanBeamWidth exceeds one.
type containerPlanner struct {
	selector ContainerSelector
	reasons  *unpackedReasons
}

// planOutcome is what one start produced across every container it opened.
type planOutcome struct {
	packed          []*domain.PackedContainer
	unpacked        []domain.UnpackedItem
	proven          bool
	reached         bool
	dominantLattice bool
}

// orderedContainers tries containers cheapest first, then smallest, then by id.
func orderedContainers(containers []*domain.Container) []*domain.Container {
	order := stableOrder(len(containers), func(index int) SortKey {
		container := containers[index]
		return SortKey{Int(container.CostMinor()), Big(container.InnerDimensions().Volume()), Str(container.ID())}
	})
	out := make([]*domain.Container, len(containers))
	for position, index := range order {
		out[position] = containers[index]
	}
	return out
}

// maximumContainers is the containers a plan may open: max_containers, or else every type's
// quantity summed. The sum saturates at math.MaxInt64 instead of wrapping: 1,025 types
// at the admitted ceiling of 2^53 - 1 pass 2^63 - 1, and a wrapped budget opened no container.
// Saturating keeps the answer exact, because no plan opens anywhere near 2^63 - 1 containers.
// O(c) for c container types.
func maximumContainers(containers []*domain.Container, items []domain.ItemInstance, cfg *config.PackingConfig) int64 {
	if limit := cfg.MaxContainers(); limit != nil {
		return *limit
	}
	total := int64(0)
	for _, container := range containers {
		quantity := int64(len(items))
		if limit := container.Quantity(); limit != nil {
			quantity = *limit
		}
		total = saturatingAdd(total, quantity)
	}
	return total
}

// saturatingAdd is a + b for non-negative operands, held at math.MaxInt64 past it.
func saturatingAdd(a, b int64) int64 {
	if b > math.MaxInt64-a {
		return math.MaxInt64
	}
	return a + b
}

// inventory is the containers left per type, in request order; a nil count is unlimited.
type inventory struct {
	ids  []string
	left map[string]*int64
}

func newInventory(containers []*domain.Container) inventory {
	stock := inventory{left: map[string]*int64{}}
	for _, container := range containers {
		stock.ids = append(stock.ids, container.ID())
		stock.left[container.ID()] = container.Quantity()
	}
	return stock
}

func (i inventory) exhausted(id string) bool {
	left := i.left[id]
	return left != nil && *left <= 0
}

// taken is a copy with one container of id used.
func (i inventory) taken(id string) inventory {
	copied := inventory{ids: i.ids, left: make(map[string]*int64, len(i.left))}
	for key, value := range i.left {
		copied.left[key] = value
	}
	if left := i.left[id]; left != nil {
		decremented := *left - 1
		copied.left[id] = &decremented
	}
	return copied
}

// signature renders the counts in request order; the keys are the same for every plan, so
// the values alone identify an inventory.
func (i inventory) signature() string {
	parts := make([]string, len(i.ids))
	for index, id := range i.ids {
		if left := i.left[id]; left != nil {
			parts[index] = strconv.FormatInt(*left, 10)
		} else {
			parts[index] = "null"
		}
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

type trial struct {
	score    SortKey
	solution SingleContainerSolution
}

// greedy is the greedy container plan; under lowest_cost, the cheaper of two.
// Opening the container that seats the most pieces is right when one box holds the order, and
// opening the one whose projected cost is least is right when several cheap boxes hold it: on
// 73 conformance requests each lost to the other somewhere. Both plans are built and the
// objective's own score keeps the better, the first on a tie, so no answer costs more than
// before. Twice the container-planning work, for this objective only: O(rounds * c * S) as
// before with a constant of two, plus O(p) to score each plan.
func (p *containerPlanner) greedy(solver SingleContainerSolver, items []domain.ItemInstance, start plan, reached bool,
	containers []*domain.Container, cfg *config.PackingConfig, stats *SearchStats, deadline *Deadline) planOutcome {
	first := p.greedyPlan(solver, items, start, reached, containers, cfg, stats, deadline, false)
	if _, defaultSelector := p.selector.(DefaultContainerSelector); cfg.Objective() != "lowest_cost" || !defaultSelector {
		return first
	}
	if first.reached || !projectedCostCanBeat(first.packed, containers) {
		return first
	}
	projected := p.greedyPlan(solver, items, start, reached, containers, cfg, stats, deadline, true)
	// A plan a limit stopped is not comparable, and a larger budget could make it the cheaper one.
	if projected.reached {
		first.proven, first.reached = false, true
		return first
	}
	firstScore := planScore(plan{packed: first.packed}, unpackedInstances(first.unpacked), cfg)
	projectedScore := planScore(plan{packed: projected.packed}, unpackedInstances(projected.unpacked), cfg)
	if projectedScore.Compare(firstScore) < 0 {
		return projected
	}
	return first
}

func unpackedInstances(unpacked []domain.UnpackedItem) []domain.ItemInstance {
	instances := make([]domain.ItemInstance, len(unpacked))
	for index, item := range unpacked {
		instances[index] = item.Instance
	}
	return instances
}

// projectedCostCanBeat reports whether the projected-cost greedy plan could cost less than
// packed. Not when every type costs the same: the projected cost then orders trials
// as the pieces they seat do, so the plan would be the same. Not when packed already costs no
// more than the cheapest type, since any plan opens at least one container. O(c + p).
func projectedCostCanBeat(packed []*domain.PackedContainer, containers []*domain.Container) bool {
	cheapest, dearest := containers[0].CostMinor(), containers[0].CostMinor()
	madeToMeasure := false
	for _, container := range containers {
		cheapest = ints.Min(cheapest, container.CostMinor())
		dearest = ints.Max(dearest, container.CostMinor())
		madeToMeasure = madeToMeasure || container.MadeToMeasure() != nil
	}
	// A made-to-measure box is priced as fabricated, so its trials differ in cost.
	if cheapest == dearest && !madeToMeasure {
		return false
	}
	opened := new(big.Int)
	for _, box := range packed {
		opened.Add(opened, big.NewInt(box.Container().CostMinor()))
	}
	return opened.Cmp(big.NewInt(cheapest)) > 0
}

// greedyPlan runs rounds: each round packs every container type and commits the best one.
// O(rounds * c * S).
func (p *containerPlanner) greedyPlan(solver SingleContainerSolver, items []domain.ItemInstance, start plan,
	reached bool, containers []*domain.Container, cfg *config.PackingConfig, stats *SearchStats,
	deadline *Deadline, projectedCost bool) planOutcome {
	remaining := start.remaining
	packed := append([]*domain.PackedContainer(nil), start.packed...)
	exhaustive, dominantLattice := start.exhaustive, start.dominant
	stock := start.stock
	sequence := start.copySequences()
	maximum := maximumContainers(containers, items, cfg)
	ordered := orderedContainers(containers)
	for len(remaining) > 0 && int64(len(packed)) < maximum && !reached {
		if deadline.Expired() {
			reached = true
			break
		}
		var trials []trial
		for _, container := range ordered {
			if stock.exhausted(container.ID()) {
				continue
			}
			var one SingleContainerSolution
			if untilTimeLimit(func() {
				one, _ = p.trial(solver, container, sequence[container.ID()]+1, remaining, cfg, stats, deadline)
			}) {
				reached = true
				break
			}
			if one.TimeLimitReached {
				reached = true
			}
			if one.State.PlacementCount() == 0 {
				if reached {
					break
				}
				continue
			}
			trials = append(trials, trial{p.roundScore(one, len(remaining), cfg, projectedCost), one})
			if reached {
				break
			}
		}
		if len(trials) == 0 {
			break
		}
		best := trials[stableOrder(len(trials), func(index int) SortKey { return trials[index].score })[0]].solution
		chosen := best.State.Container
		sequence[chosen.ID()]++
		exhaustive = exhaustive && best.Exhaustive
		dominantLattice = dominantLattice && best.DominantLattice
		stock = stock.taken(chosen.ID())
		committed, ids := commitState(best.State)
		packed = append(packed, committed)
		remaining = withoutIDs(remaining, ids)
		if reached {
			break
		}
	}
	unpacked := p.explainAll(remaining, containers, reached, packed, cfg)
	// RawSolution.Exhaustive is a hint for extension scorers, not a proof: a result is optimal
	// only when its score attains the request's lower bound.
	proven := exhaustive && !reached && len(unpacked) == 0 && len(packed) == 1
	return planOutcome{packed, unpacked, proven, reached, dominantLattice}
}

// trial is one container's trial for a round and how many single-container solves it spent:
// one for a declared container, the rung chain for a made-to-measure one, whose trial comes
// back already fabricated. A cut by the time
// limit unwinds as TimeLimitReached.
func (p *containerPlanner) trial(solver SingleContainerSolver, container *domain.Container, sequence int64,
	items []domain.ItemInstance, cfg *config.PackingConfig, stats *SearchStats, deadline *Deadline) (SingleContainerSolution, int64) {
	if container.MadeToMeasure() != nil {
		return p.madeToMeasureTrial(solver, container, sequence, items, cfg, stats, deadline)
	}
	if container.Deck() != nil && !container.HasPreloaded() {
		return palletTrial(solver, container, sequence, items, cfg, stats, deadline)
	}
	return solver.PackOne(container, sequence, items, cfg, stats, deadline), 1
}

// palletTrial packs the deck alone first and uses the overhang only when it places more.
// Every solver starts at its frame's origin, the corner of the overhang zone, so a frame solve
// overhangs even a load the deck holds, and is billed for it. The deck rung is the container
// as declared; its trial moves onto the frame unchanged. At most two solves; a deck rung that
// did not place everything proves nothing about the frame, so a trial that needed both is
// never exhaustive. A frame with fixed items skips the rung, since they may already overhang.
func palletTrial(solver SingleContainerSolver, frame *domain.Container, sequence int64, items []domain.ItemInstance,
	cfg *config.PackingConfig, stats *SearchStats, deadline *Deadline) (SingleContainerSolution, int64) {
	rungConfig := withCoordinates(cfg)
	deck := frame.Deck()
	onDeck := solver.PackOne(frame.DeckAlone(), sequence, items, rungConfig, stats, deadline)
	placedOnDeck := onDeck.State.PlacementCount()
	if placedOnDeck == int64(len(items)) || onDeck.TimeLimitReached || deadline.Expired() {
		return moved(frame, onDeck, deck.X, deck.Y), 1
	}
	var framed SingleContainerSolution
	if untilTimeLimit(func() { framed = solver.PackOne(frame, sequence, items, rungConfig, stats, deadline) }) {
		kept := moved(frame, onDeck, deck.X, deck.Y)
		kept.Exhaustive, kept.TimeLimitReached = false, true
		return kept, 1
	}
	if framed.State.PlacementCount() > placedOnDeck {
		chosen := seated(frame, framed, cfg)
		chosen.Exhaustive = false
		return chosen, 2
	}
	kept := moved(frame, onDeck, deck.X, deck.Y)
	kept.Exhaustive, kept.TimeLimitReached = false, framed.TimeLimitReached
	return kept, 2
}

// withCoordinates is cfg asking for placement coordinates: a rung trial is rebuilt or
// re-cut from its placements, which a compact lattice does not list.
func withCoordinates(cfg *config.PackingConfig) *config.PackingConfig {
	if cfg.RequirePlacementCoordinates() {
		return cfg
	}
	options := cfg.Options()
	options.RequirePlacementCoordinates = true
	return mustConfig(options)
}

// moved is a trial's whole load moved by (dx, dy) on the frame, rebuilt so the state's points
// and index describe the frame. Relative geometry is unchanged, so only a floor placement's
// support, its overlap with the deck, is measured again. O(p) adds.
func moved(frame *domain.Container, one SingleContainerSolution, dx, dy int64) SingleContainerSolution {
	state := NewContainerState(frame, one.State.Sequence)
	deck := frame.Deck()
	for _, placement := range one.State.Placements {
		shifted := placement.Shifted(dx, dy)
		if shifted.EnvelopeOrigin().Z() == 0 {
			shifted = shifted.WithSupportRatio(domain.FloorSupportRatio(deck, shifted.EnvelopeBox()))
		}
		state.Add(shifted)
	}
	one.State, one.DominantLattice = state, false
	return one
}

// seated is a frame trial moved to the least overhang, kept where the solver left it if the
// move would leave a floor placement short of support. O(p).
func seated(frame *domain.Container, one SingleContainerSolution, cfg *config.PackingConfig) SingleContainerSolution {
	boxes := make([]domain.Box, len(one.State.Placements))
	for index, placement := range one.State.Placements {
		boxes[index] = placement.EnvelopeBox()
	}
	dx, dy := frame.Deck().CentringOffset(boxes)
	if dx == 0 && dy == 0 {
		return one
	}
	candidate := moved(frame, one, dx, dy)
	support := constraint.NewSupportConstraint(cfg.MinimumSupportRatio())
	for _, placement := range candidate.State.Placements {
		if placement.EnvelopeOrigin().Z() != 0 {
			continue
		}
		context := constraint.NewContext(frame, nil, placement.Instance(), placement.EnvelopeOrigin(),
			placement.Rotation(), placement.Dimensions(), placement.EnvelopeDimensions())
		if !support.Evaluate(context).Allowed() {
			return one
		}
	}
	return candidate
}

// madeToMeasureTrial tries each solving envelope in ascending order and keeps the first that
// places every item; failing that, the trial the round's own key prefers, the smaller rung on
// a tie. At most four solves and two trial states alive. A compact lattice cannot describe a
// box cut to the achieved extent, so the rung solves always report coordinates, and a rung
// choice is a heuristic, so the trial is never exhaustive. O(r) to size the rungs for r
// items, plus the solves.
func (p *containerPlanner) madeToMeasureTrial(solver SingleContainerSolver, container *domain.Container,
	sequence int64, items []domain.ItemInstance, cfg *config.PackingConfig, stats *SearchStats,
	deadline *Deadline) (SingleContainerSolution, int64) {
	maximum := domain.Triple(container.InnerDimensions())
	rungs := container.MadeToMeasure().SolvingEnvelopes(maximum, domain.InstanceEdges(items, cfg.Clearance().Ticks()))
	rungConfig := withCoordinates(cfg)
	var best, last *SingleContainerSolution
	var bestKey SortKey
	stopped := false
	trials := int64(0)
	for _, rung := range rungs {
		var one SingleContainerSolution
		if untilTimeLimit(func() {
			one = solver.PackOne(container.WithEnvelope(rung), sequence, items, rungConfig, stats, deadline)
		}) {
			if best == nil {
				panic(TimeLimitReached{"packing time limit reached"})
			}
			stopped = true
			break
		}
		trials++
		stopped = one.TimeLimitReached
		solved := one
		last = &solved
		if one.State.PlacementCount() > 0 {
			fabricated := fabricatedTrial(container, one, domain.Extent(one.State.Placements))
			if !keepsReserve(fabricated.State) {
				fabricated = fabricatedTrial(container, one, rung)
			}
			if one.State.PlacementCount() == int64(len(items)) {
				return fabricated, trials
			}
			key := p.roundScore(fabricated, len(items), cfg, false)
			if best == nil || key.Compare(bestKey) < 0 {
				best, bestKey = &fabricated, key
			}
		}
		if stopped || deadline.Expired() {
			stopped = true
			break
		}
	}
	chosen := last
	if best != nil {
		chosen = best
	}
	result := *chosen
	result.TimeLimitReached = result.TimeLimitReached || stopped
	return result, trials
}

// fabricatedTrial is a rung trial as the box cut for it: cut to achieved, the achieved extent
// of its placements (envelope far faces with clearance) or the rung itself, rounded up onto
// the machine grid, where a rung already lies. O(p).
func fabricatedTrial(declared *domain.Container, one SingleContainerSolution, achieved [3]int64) SingleContainerSolution {
	state := one.State.Copy()
	state.Container = declared.Fabricate(achieved)
	state.usableVolume = nil
	one.State, one.Exhaustive, one.DominantLattice = state, false, false
	return one
}

// keepsReserve reports whether a fabricated box keeps its void-fill reserve. The reserve is a
// share of the box that ships, so a box cut tight to its load can break a reserve the rung
// kept: the trial then cuts the rung itself, on the grid by construction and solved under its
// reserve. O(1).
func keepsReserve(state *ContainerState) bool {
	return state.Container.VoidFillReserveRatio() == 0 || state.UsedVolume.Cmp(state.UsableVolume()) <= 0
}

func withoutIDs(items []domain.ItemInstance, ids map[string]bool) []domain.ItemInstance {
	var kept []domain.ItemInstance
	for _, item := range items {
		if !ids[item.ID()] {
			kept = append(kept, item)
		}
	}
	return kept
}

// roundScore is the greedy round's key for one trial, read from the container the trial
// built: a made-to-measure trial carries its fabricated box, so the key prices the box that
// ships, never the machine maximum.
func (p *containerPlanner) roundScore(one SingleContainerSolution, remainingCount int,
	cfg *config.PackingConfig, projectedCost bool) SortKey {
	container := one.State.Container
	billed := cfg.Objective() == "shipping_cost" || cfg.Objective() == LandedCostObjective
	if !billed || cfg.DimensionalWeightDivisor() == nil {
		if projectedCost {
			// The round keeps the trial whose container, opened as often as the round's
			// items would need, costs least, not the one that seated the most pieces. The product
			// is exact: 2^53 - 1 times a million items passes 64 bits. O(1).
			placed := ints.Max(one.State.PlacementCount(), 1)
			needed := (int64(remainingCount) + placed - 1) / placed
			projected := new(big.Int).Mul(big.NewInt(container.CostMinor()), big.NewInt(needed))
			return SortKey{Big(projected), Int(-one.State.PlacementCount()), Int(container.CostMinor()),
				Big(new(big.Int).Sub(container.InnerDimensions().Volume(), one.State.UsedVolume)), Str(container.ID())}
		}
		if _, defaultSelector := p.selector.(DefaultContainerSelector); defaultSelector && ranksByVolume(cfg) {
			// The round keeps the trial that loaded the most volume, not the one that seated
			// the most pieces. A caller's own selector is left alone.
			used := one.State.UsedVolume
			return SortKey{Big(negated(used)), Int(container.CostMinor()),
				Big(new(big.Int).Sub(container.InnerDimensions().Volume(), used)), Str(container.ID())}
		}
		return p.selector.Score(container, one)
	}
	billedTicks := BilledStateTicks(one.State, cfg)
	placed := one.State.PlacementCount()
	if cfg.Objective() == "shipping_cost" {
		return SortKey{Int(-placed), Int(billedTicks), Str(container.ID())}
	}
	// Landed cost ranks the round by the money the finished score will charge: this trial is
	// committed verbatim, so its billed weight is final. An unpriceable trial is unshippable,
	// not merely dear, so it sorts behind every priceable one.
	charge := ChargeOrUnpriceable(container, billedTicks)
	perContainer := ints.Max(placed, 1)
	return SortKey{Int(charge), Int((int64(remainingCount) + perContainer - 1) / perContainer), Int(-placed),
		Str(container.ID())}
}

// commitState freezes a finished state into a packed container, loads assigned, and the ids
// it consumed. The packed container is the request's, not the seeded instance: anything that
// rebuilds a state from a packed container re-adds every placement itself, and a seeded
// container would add the fixed ones twice.
func commitState(state *ContainerState) (*domain.PackedContainer, map[string]bool) {
	ids := map[string]bool{}
	container := state.Container.WithoutPreloaded()
	if state.LatticeSummary != nil {
		for _, item := range state.LatticeItems {
			ids[item.ID()] = true
		}
		return domain.NewLatticePackedContainer(container, state.Sequence, state.LatticeSummary,
			state.LatticeItems), ids
	}
	for _, placement := range state.Placements {
		ids[placement.Instance().ID()] = true
	}
	return domain.NewPackedContainer(container, state.Sequence, AssignTopLoads(state.Placements)), ids
}

func (p *containerPlanner) explainAll(remaining []domain.ItemInstance, containers []*domain.Container, reached bool,
	packed []*domain.PackedContainer, cfg *config.PackingConfig) []domain.UnpackedItem {
	unpacked := make([]domain.UnpackedItem, 0, len(remaining))
	opened := openedByType(packed)
	diagnostic := newSupportDiagnostic(packed)
	for _, item := range remaining {
		unpacked = append(unpacked, p.reasons.explain(item, containers, reached, diagnostic, opened, cfg))
	}
	return unpacked
}

// plan is a partial container plan: the containers committed so far, the items left, the
// stock left and the last instance number opened per container type.
type plan struct {
	packed     []*domain.PackedContainer
	remaining  []domain.ItemInstance
	stock      inventory
	sequences  map[string]int64
	exhaustive bool
	dominant   bool
}

func (p plan) copySequences() map[string]int64 {
	copied := make(map[string]int64, len(p.sequences)+1)
	for id, sequence := range p.sequences {
		copied[id] = sequence
	}
	return copied
}

// planNodeLimit is the plan beam's node budget: at least one trial per container type for
// every plan the beam keeps, so a beam wider than its configured limit still compares every
// type rather than committing to the first in static order. A product past int64 is a
// budget no search reaches, so it saturates. O(1).
func planNodeLimit(cfg *config.PackingConfig, containerTypes int) int64 {
	width, types := cfg.ContainerPlanBeamWidth(), int64(containerTypes)
	if types > 0 && width > math.MaxInt64/types {
		return math.MaxInt64
	}
	return ints.Max(cfg.ContainerPlanNodeLimit(), width*types)
}

// plans is a beam over whole container plans. Each level expands every plan by every
// container type, keeps the best per (remaining items, inventory) signature, and ranks by an
// admissible bound. O(levels * width * c * S) with the node limit as a hard cap.
func (p *containerPlanner) plans(solver SingleContainerSolver, items []domain.ItemInstance, initial plan, reached bool,
	containers []*domain.Container, cfg *config.PackingConfig, stats *SearchStats, deadline *Deadline) planOutcome {
	var beam []plan
	if !reached {
		beam = []plan{initial}
	}
	incumbent := initial
	nodes := int64(0)
	maximum := maximumContainers(containers, items, cfg)
	ordered := orderedContainers(containers)
	nodeLimit := planNodeLimit(cfg, len(containers))
	for len(beam) > 0 && nodes < nodeLimit {
		var expansions []plan
		for _, current := range beam {
			if len(current.remaining) == 0 || int64(len(current.packed)) >= maximum {
				// Already weighed against the incumbent when it was created (below), and the
				// incumbent only ever improves, so it cannot win now.
				continue
			}
			for _, container := range ordered {
				if nodes >= nodeLimit {
					break
				}
				if deadline.Expired() {
					reached = true
					break
				}
				if current.stock.exhausted(container.ID()) {
					continue
				}
				var one SingleContainerSolution
				var solves int64
				if untilTimeLimit(func() {
					one, solves = p.trial(solver, container, current.sequences[container.ID()]+1, current.remaining, cfg,
						stats, deadline)
				}) {
					nodes++
					reached = true
					break
				}
				// Each rung is one single-container solve, so the node limit keeps bounding the
				// work of a made-to-measure chain.
				nodes += solves
				reached = reached || one.TimeLimitReached
				if one.State.PlacementCount() == 0 {
					continue
				}
				child := extendPlan(current, container, one)
				expansions = append(expansions, child)
				if betterPlan(child, incumbent, cfg) {
					incumbent = child
				}
				if reached {
					break
				}
			}
			if reached {
				break
			}
		}
		if reached || len(expansions) == 0 {
			break
		}
		beam = nextBeam(expansions, containers, cfg)
	}
	unpacked := p.explainAll(incumbent.remaining, containers, reached, incumbent.packed, cfg)
	proven := incumbent.exhaustive && !reached && len(unpacked) == 0 && len(incumbent.packed) == 1
	return planOutcome{incumbent.packed, unpacked, proven, reached, incumbent.dominant}
}

func extendPlan(current plan, container *domain.Container, one SingleContainerSolution) plan {
	committed, ids := commitState(one.State)
	packed := append(append([]*domain.PackedContainer(nil), current.packed...), committed)
	sequences := current.copySequences()
	sequences[container.ID()]++
	return plan{packed, withoutIDs(current.remaining, ids), current.stock.taken(container.ID()), sequences,
		current.exhaustive && one.Exhaustive, current.dominant && one.DominantLattice}
}

func nextBeam(expansions []plan, containers []*domain.Container, cfg *config.PackingConfig) []plan {
	position := map[string]int{}
	var dominant []plan
	for _, candidate := range expansions {
		signature := instanceSignature(candidate.remaining) + "::" + candidate.stock.signature()
		at, seen := position[signature]
		if !seen {
			position[signature] = len(dominant)
			dominant = append(dominant, candidate)
			continue
		}
		if planScore(candidate, nil, cfg).Compare(planScore(dominant[at], nil, cfg)) < 0 {
			dominant[at] = candidate
		}
	}
	order := stableOrder(len(dominant), func(index int) SortKey { return planBound(dominant[index], containers, cfg) })
	width := int(ints.Min(cfg.ContainerPlanBeamWidth(), int64(len(order))))
	ranked := make([]plan, width)
	for at := 0; at < width; at++ {
		ranked[at] = dominant[order[at]]
	}
	return ranked
}

func betterPlan(candidate, incumbent plan, cfg *config.PackingConfig) bool {
	return planScore(candidate, candidate.remaining, cfg).Compare(planScore(incumbent, incumbent.remaining, cfg)) < 0
}

func planScore(current plan, remaining []domain.ItemInstance, cfg *config.PackingConfig) ObjectiveScore {
	unpacked := make([]domain.UnpackedItem, len(remaining))
	for index, item := range remaining {
		unpacked[index] = domain.NewUnpackedItem(item, "search_exhausted", nil)
	}
	raw := RawSolution{SolverName: "container_plan", Containers: current.packed, Unpacked: unpacked,
		Stats: &SearchStats{}}
	return ResolveObjective(cfg.Objective(), cfg).Score(raw)
}

// planBound is a lower bound on any completion of the plan, then the remaining signature as
// tie-break.
func planBound(current plan, containers []*domain.Container, cfg *config.PackingConfig) SortKey {
	score := append(ObjectiveScore(nil), planScore(current, nil, cfg)...)
	index := 2
	if cfg.Objective() == "default" {
		index = 1
	}
	score[index] += additionalContainerLowerBound(current, containers)
	return append(Ints(score), Str(instanceSignature(current.remaining)))
}

func additionalContainerLowerBound(current plan, containers []*domain.Container) int64 {
	var available []*domain.Container
	for _, container := range containers {
		if !current.stock.exhausted(container.ID()) {
			available = append(available, container)
		}
	}
	if len(current.remaining) == 0 || len(available) == 0 {
		return 0
	}
	lower := int64(0)
	nesting := false
	for _, item := range current.remaining {
		nesting = nesting || item.Item().NestingHeight() != nil
	}
	if !nesting {
		capacity := new(big.Int)
		for _, container := range available {
			if volume := container.InnerDimensions().Volume(); volume.Cmp(capacity) > 0 {
				capacity = volume
			}
		}
		if capacity.Sign() > 0 {
			required := new(big.Int)
			for _, item := range current.remaining {
				// A hull counts its own solid, as the beam and exact floors do.
				required.Add(required, domain.ItemOccupiedVolume(item))
			}
			required.Add(required, capacity).Sub(required, big.NewInt(1)).Quo(required, capacity)
			lower = ints.Max(lower, exactInt64(required))
		}
	}
	allLimited := true
	capacity := int64(0)
	for _, container := range available {
		payload := container.MaxPayload()
		if payload == nil {
			allLimited = false
			break
		}
		capacity = ints.Max(capacity, payload.Ticks())
	}
	if allLimited && capacity > 0 {
		required := int64(0)
		for _, item := range current.remaining {
			required += item.Item().Weight().Ticks()
		}
		lower = ints.Max(lower, (required+capacity-1)/capacity)
	}
	return lower
}

func instanceSignature(items []domain.ItemInstance) string { return orderSignature(items) }
