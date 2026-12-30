package algorithm

import (
	"sort"
	"strings"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/constraint"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/ints"
	"github.com/packvium/packvium-go/result"
)

// solverNames are the built-in solvers in registration order.
var solverNames = []string{"grid", "extreme_points", "homogeneous_blocks", "layer", "maximal_spaces", "exact_small"}

// SolverOrchestrator runs the portfolio: every solver over every distinct item order,
// sequentially and in a fixed order, so the ranked answer never depends on scheduling. Each
// start gets its own slice of the deadline, or, under an effort budget, the whole of what is
// left, the clock then being only the request's fuse.
type SolverOrchestrator struct {
	customConstraints []constraint.PlacementConstraint
	customOrders      []ItemOrderStrategy
	customSolvers     []SingleContainerSolver
	customScorer      CandidateScorer
	customSelector    ContainerSelector
	scorer            CandidateScorer
	reasons           *unpackedReasons
}

// NewSolverOrchestrator runs the built-in portfolio plus the registry's extensions.
func NewSolverOrchestrator(extensions *ExtensionRegistry) *SolverOrchestrator {
	scorer := extensions.CandidateScorer()
	if scorer == nil {
		scorer = DefaultCandidateScorer{}
	}
	constraints := extensions.PlacementConstraints()
	return &SolverOrchestrator{
		customConstraints: constraints, customOrders: extensions.ItemOrderStrategies(),
		customSolvers: extensions.Solvers(), customScorer: extensions.CandidateScorer(),
		customSelector: extensions.ContainerSelector(), scorer: scorer,
		reasons: &unpackedReasons{constraints, scorer},
	}
}

// SolvePortfolio runs every start, capped by the effort budget's restart limit.
func (o *SolverOrchestrator) SolvePortfolio(items []domain.ItemInstance, containers []*domain.Container,
	cfg *config.PackingConfig, deadline *Deadline) PortfolioRun {
	return o.SolvePortfolioFrom(items, containers, cfg, deadline, nil)
}

// SolvePortfolioFrom is SolvePortfolio continuing from preloaded: the containers a request's
// fixed placements name, each holding only its fixed items, in the order they open. Every
// start fills them first and keeps them, whatever else it does.
func (o *SolverOrchestrator) SolvePortfolioFrom(items []domain.ItemInstance, containers []*domain.Container,
	cfg *config.PackingConfig, deadline *Deadline, preloaded []*domain.PackedContainer) PortfolioRun {
	starts := o.starts(items, containers, cfg)
	budget := cfg.EffortBudget()
	var cutBlocks *start
	if budget != nil && budget.MaxRestarts != nil && *budget.MaxRestarts < int64(len(starts)) {
		// The added block start is always last, so a cut list has lost it.
		if last := starts[len(starts)-1]; isAddedBlockStart(last.solver) {
			cutBlocks = &last
		}
		starts = starts[:*budget.MaxRestarts]
	}
	run := o.solveSequential(items, containers, cfg, deadline, starts, budget, preloaded, cutBlocks)
	return withoutABlockStartThatOnlyTies(run, starts, cfg)
}

func (o *SolverOrchestrator) solveSequential(items []domain.ItemInstance, containers []*domain.Container,
	cfg *config.PackingConfig, deadline *Deadline, starts []start, budget *config.EffortBudget,
	preloaded []*domain.PackedContainer, cutBlocks *start) PortfolioRun {
	var results []RawSolution
	onlyBlocksLeft := false
	completed := map[string]start{}
	weights := sliceWeights(starts)
	weightsLeft := suffixSums(weights)
	records := make([]result.StartRecord, len(starts))
	for index, current := range starts {
		records[index] = result.StartRecord{ID: current.id()}
	}
	for position := range starts {
		current := starts[position]
		if deadline.Expired() {
			break
		}
		if onlyBlocksLeft && !isAddedBlockStart(current.solver) {
			continue
		}
		if isRefinement(current.orderName) {
			refined, eligible := refinementOf(current, results, completed, cfg)
			if !eligible {
				continue
			}
			current = refined
		}
		stats := &SearchStats{}
		weight := weights[position]
		if runsUnsliced(current) {
			weight = weightsLeft[position]
		}
		slice := startBudget(deadline, budget, stats, weightsLeft[position], weight)
		startConfig := startConfigFor(current.orderName, cfg)
		if cfg.Profile() == config.Quality && isAddedBlockStart(current.solver) {
			startConfig = onePlan(cfg)
		}
		outcome := o.acrossContainers(current.solver, current.order, containers, startConfig, stats, slice, preloaded)
		wallReached, effortReached := limitsReached(outcome.reached, slice.EffortStopped(), slice.RemainingNS())
		unpacked := outcome.unpacked
		if effortReached {
			unpacked = relabelEffort(unpacked)
		}
		results = append(results, RawSolution{current.id(), outcome.packed, unpacked, stats, wallReached, effortReached,
			outcome.proven})
		completed[current.id()] = current
		records[position] = result.StartRecord{ID: current.id(), Started: true, Completed: !outcome.reached,
			Truncated: outcome.reached}
		// A complete lattice ends the search where it attains the request's bound, and elsewhere
		// leaves the added block start alone to run: it can fill the strip a lattice leaves and it
		// is bounded, where a per-item search spends what is left of the deadline. That holds
		// only when the lattice arithmetic really ran, and never for a custom scorer, which asks
		// for a placement behaviour the lattice cannot honour.
		if outcome.dominantLattice && len(unpacked) == 0 && o.customScorer == nil {
			if latticeSettles(results[len(results)-1], containers, cfg) {
				break
			}
			onlyBlocksLeft = true
			// A restart budget cut the block start; the starts before it no longer run, so it
			// takes the last slot. A budget of one has no slot left.
			if last := len(starts) - 1; cutBlocks != nil && last > 0 {
				starts[last] = *cutBlocks
				records[last] = result.StartRecord{ID: cutBlocks.id()}
			}
		}
	}
	return o.finishPortfolio(items, containers, cfg, deadline, results, records, preloaded)
}

// blockStartScanLimit is the most items x containers a block start after a complete lattice
// may scan. Every container a start opens walks the items still left, so its time grows with
// that product; past this the lattice's own answer stands rather than spending the deadline.
const blockStartScanLimit = 2000000

// isAddedBlockStart reports whether a start is the block start the portfolio adds, which
// carries its own node bound, rather than one the profile or the caller named.
func isAddedBlockStart(solver SingleContainerSolver) bool {
	blocks, ok := solver.(*HomogeneousBlockSolver)
	return ok && blocks.nodeLimit != nil
}

// latticeSettles reports whether the search ends at a complete lattice answer. It does where
// the score attains the request's lower bound on every position that decides what is shipped
// and what it costs; the geometric tie-breaks after them, unused volume and stack height, are
// not asked, since no search runs for those alone. Without a bound nothing is proven. It also
// ends where the block start would scan past blockStartScanLimit, which settles the time and
// not the question. The answer is complete, so its instances are the request's and the bound is
// read from them: ObjectiveBoundForConfig's cost, plus O(n + c) to score the answer.
func latticeSettles(solution RawSolution, containers []*domain.Container, cfg *config.PackingConfig) bool {
	placed := int64(0)
	for _, container := range solution.Containers {
		placed += container.PlacementCount()
	}
	if placed*int64(len(solution.Containers)) > blockStartScanLimit {
		return true
	}
	instances := make([]domain.ItemInstance, 0, placed)
	for _, container := range solution.Containers {
		instances = append(instances, container.Instances()...)
	}
	objectiveBound := ObjectiveBoundForConfig(instances, containers, cfg)
	if objectiveBound == nil {
		return false
	}
	score := ResolveObjective(cfg.Objective(), cfg).Score(solution)
	for position, least := range objectiveBound {
		if !isGeometricTieBreak(cfg.Objective(), position) && score[position] > least {
			return false
		}
	}
	return true
}

// sliceWeights is each start's weight in the time slicing. The late-type neighbourhoods are
// greedy re-runs of one order, so together they weigh one start: with T of them, each weighs 1
// and every other start T. Without neighbourhoods every start weighs 1, an even share;
// otherwise twenty item types would halve every other start's time. O(starts).
func sliceWeights(starts []start) []int64 {
	neighbourhoods := int64(0)
	for _, current := range starts {
		if strings.HasPrefix(current.orderName, neighbourhoodPrefix) {
			neighbourhoods++
		}
	}
	weights := make([]int64, len(starts))
	for index, current := range starts {
		weights[index] = 1
		if neighbourhoods > 0 && !strings.HasPrefix(current.orderName, neighbourhoodPrefix) {
			weights[index] = neighbourhoods
		}
	}
	return weights
}

// runsUnsliced is whether a start runs on all the time left rather than its share of it. The block solver's lattice is cheap in counted work and is often the whole answer, so it
// runs on all the time left rather than its share of it, and the starts after it share what it leaves. Under an effort budget every start already gets all that is left. O(1).
func runsUnsliced(current start) bool {
	return current.solver.Name() == "homogeneous_blocks"
}

// suffixSums is, at each index, the sum of the weights from that index on. O(n).
func suffixSums(weights []int64) []int64 {
	sums := make([]int64, len(weights)+1)
	for index := len(weights) - 1; index >= 0; index-- {
		sums[index] = sums[index+1] + weights[index]
	}
	return sums
}

// startBudget is the deadline one start runs under. Without an effort budget each start gets
// its weighted share of what is left, so a slow start cannot starve the rest. Under one the clock
// is only the request's fuse: every start gets all that is left, and the clock stops the
// search only as a whole, so the portfolio-wide deadline and time_limit_reached say it did. A
// slice would let a start the clock cut lose quietly, making a budgeted answer depend on the
// machine's speed.
func startBudget(deadline *Deadline, budget *config.EffortBudget, stats *SearchStats, weightLeft, weight int64) *Deadline {
	if budget == nil {
		return deadline.Share(weight, weightLeft)
	}
	return deadline.WithEffort(budget, stats)
}

// limitsReached is which limit cut a start, as (wall clock, effort budget): at most one, and
// only for a start that was cut. The effort budget is named only when a poll found it spent
// and the search stopped there, not when a finished start used exactly its budget.
func limitsReached(reached, effortStopped bool, remainingNS int64) (wall, effort bool) {
	effort = reached && effortStopped
	return reached && !effort && remainingNS <= 0, effort
}

func relabelEffort(unpacked []domain.UnpackedItem) []domain.UnpackedItem {
	out := make([]domain.UnpackedItem, len(unpacked))
	for index, item := range unpacked {
		if item.Reason == "time_limit" {
			item = domain.NewUnpackedItem(item.Instance, "effort_limit", item.Details)
		}
		out[index] = item
	}
	return out
}

func (o *SolverOrchestrator) finishPortfolio(items []domain.ItemInstance, containers []*domain.Container,
	cfg *config.PackingConfig, deadline *Deadline, results []RawSolution, records []result.StartRecord,
	preloaded []*domain.PackedContainer) PortfolioRun {
	globalDeadline := deadline.Expired()
	finished := make([]result.StartRecord, len(records))
	for index, record := range records {
		record.GlobalDeadlineReached = globalDeadline
		finished[index] = record
	}
	solutions := append([]RawSolution(nil), results...)
	if len(solutions) == 0 {
		fallbackID := "portfolio:fallback"
		unpacked := make([]domain.UnpackedItem, len(items))
		for index, item := range items {
			found := o.reasons.reason(item, containers, true, cfg.Clearance())
			unpacked[index] = domain.NewUnpackedItem(item, found.code, found.details)
		}
		solutions = append(solutions, RawSolution{SolverName: fallbackID,
			Containers: append([]*domain.PackedContainer(nil), preloaded...), Unpacked: unpacked, Stats: &SearchStats{},
			TimeLimitReached: true})
		finished = append(finished, result.StartRecord{ID: fallbackID, Started: true, Completed: true,
			GlobalDeadlineReached: globalDeadline})
	} else if cfg.EffortBudget() != nil {
		o.finishBest(solutions, containers, cfg, deadline, len(preloaded))
	}
	return PortfolioRun{solutions, finished}
}

func (o *SolverOrchestrator) starts(items []domain.ItemInstance, containers []*domain.Container,
	cfg *config.PackingConfig) []start {
	orders := ItemOrders(items, cfg, o.customOrders)
	var starts []start
	for _, solver := range o.solvers(items, cfg) {
		// A lattice ignores item order, so repeating it per ordering only burns budget.
		chosen := orders
		if solver.OrderInsensitive() && len(orders) > 1 {
			chosen = orders[:1]
		}
		for _, order := range chosen {
			starts = append(starts, start{solver, order.Name, order.Order})
		}
	}
	// Last, so a restart budget drops it first and the profile's own starts keep theirs.
	var added []start
	if len(orders) > 0 {
		if blocks := o.blockStart(items, containers, cfg); blocks != nil {
			added = []start{{blocks, orders[0].Name, orders[0].Order}}
		}
	}
	if cfg.ContainerPlanBeamWidth() <= 1 || cfg.Profile() != config.Quality {
		return append(starts, added...)
	}
	withGreedy := make([]start, 0, len(starts))
	var extreme *start
	for index, current := range starts {
		if current.solver.Name() != "homogeneous_blocks" {
			current.orderName += ":greedy"
		}
		withGreedy = append(withGreedy, current)
		if extreme == nil && current.solver.Name() == "extreme_points" {
			extreme = &starts[index]
		}
	}
	if extreme == nil {
		return append(withGreedy, added...)
	}
	// The refinements are placeholders until they run: each re-runs the best eligible
	// extreme-point answer found before it (refinementOf), so its solver and order are only
	// known then. One neighbourhood start per item type, then the beam over the best answer.
	for _, itemType := range sortedItemTypes(items) {
		withGreedy = append(withGreedy, start{extreme.solver, neighbourhoodPrefix + itemType, extreme.order})
	}
	withGreedy = append(withGreedy, start{extreme.solver, bestBeam, extreme.order})
	return append(withGreedy, added...)
}

const (
	neighbourhoodPrefix = "neighborhood:"
	bestBeam            = "best:beam"
)

func sortedItemTypes(items []domain.ItemInstance) []string {
	seen := map[string]bool{}
	var types []string
	for _, item := range items {
		if id := item.Item().ID(); !seen[id] {
			seen[id] = true
			types = append(types, id)
		}
	}
	sort.Strings(types)
	return types
}

func isRefinement(orderName string) bool {
	return strings.HasPrefix(orderName, neighbourhoodPrefix) || strings.HasSuffix(orderName, ":beam")
}

// refinementOf turns a placeholder refinement into the start it runs: the best answer so far
// from the built-in extreme-point solver (a greedy one, for a neighbourhood), ranked by the
// configured objective and then by start id. A neighbourhood re-runs that answer's order with
// one item type moved to the end; the beam re-runs it as it was, with the beams on. False
// when no answer is eligible, and the start is skipped. O(r * c) for r answers so far.
func refinementOf(placeholder start, results []RawSolution, completed map[string]start,
	cfg *config.PackingConfig) (start, bool) {
	neighbourhood := strings.HasPrefix(placeholder.orderName, neighbourhoodPrefix)
	scorer := ResolveObjective(cfg.Objective(), cfg)
	var best *RawSolution
	var bestScore ObjectiveScore
	for index := range results {
		candidate := &results[index]
		if _, builtIn := completed[candidate.SolverName].solver.(*ExtremePointSolver); !builtIn {
			continue
		}
		if neighbourhood && !strings.HasSuffix(candidate.SolverName, ":greedy") {
			continue
		}
		score := scorer.Score(*candidate)
		if best == nil {
			best, bestScore = candidate, score
			continue
		}
		if order := score.Compare(bestScore); order < 0 || (order == 0 && candidate.SolverName < best.SolverName) {
			best, bestScore = candidate, score
		}
	}
	if best == nil {
		return start{}, false
	}
	base := completed[best.SolverName]
	if !neighbourhood {
		return start{base.solver, base.orderName + ":beam", base.order}, true
	}
	itemType := strings.TrimPrefix(placeholder.orderName, neighbourhoodPrefix)
	late := make([]domain.ItemInstance, 0, len(base.order))
	var moved []domain.ItemInstance
	for _, item := range base.order {
		if item.Item().ID() == itemType {
			moved = append(moved, item)
		} else {
			late = append(late, item)
		}
	}
	return start{base.solver, base.orderName + ":late_" + itemType, append(late, moved...)}, true
}

// runsGreedy reports whether a start keeps one candidate per item: the greedy orderings and
// their late-type neighbourhoods. A refinement of a winning neighbourhood, named ":beam",
// still carries ":late_" in its name, yet it is the one start meant to search wide.
func runsGreedy(orderName string) bool {
	if strings.HasSuffix(orderName, ":beam") {
		return false
	}
	return strings.HasSuffix(orderName, ":greedy") || strings.Contains(orderName, ":late_")
}

// lateTypeRefinementWidth is the beam width and candidates per item for the best:beam
// refinement of a winning late-type ordering. Other refinements keep the
// profile's width.
const lateTypeRefinementWidth = 4

// startConfigFor is the configuration one portfolio start searches with: the beams off for a
// greedy pass, narrowed to lateTypeRefinementWidth for a late-type refinement.
func startConfigFor(orderName string, cfg *config.PackingConfig) *config.PackingConfig {
	if runsGreedy(orderName) {
		options := cfg.Options()
		options.MaxCandidatesPerItem, options.ContainerPlanBeamWidth, options.ContainerPlanNodeLimit = 1, 1, 1
		return mustConfig(options)
	}
	if strings.HasSuffix(orderName, ":beam") && strings.Contains(orderName, ":late_") {
		options := cfg.Options()
		options.MaxCandidatesPerItem = ints.Min(options.MaxCandidatesPerItem, lateTypeRefinementWidth)
		options.ContainerPlanBeamWidth = ints.Min(options.ContainerPlanBeamWidth, lateTypeRefinementWidth)
		return mustConfig(options)
	}
	return cfg
}

// onePlan is the configuration the added block start searches with under quality: one container
// plan, as balanced runs it by default, since the start is there to be cheap.
func onePlan(cfg *config.PackingConfig) *config.PackingConfig {
	options := cfg.Options()
	options.ContainerPlanBeamWidth, options.ContainerPlanNodeLimit = 1, 1
	return mustConfig(options)
}

// mustConfig builds a configuration derived from a valid one, which cannot be refused.
func mustConfig(options config.Options) *config.PackingConfig {
	derived, err := config.New(options)
	if err != nil {
		refuse(err)
	}
	return derived
}

// blockStartNodeLimit is the lattice nodes the added block start may
// enumerate per mode: the bound quality gives the same solver through
// containerPlanNodeLimit.
const blockStartNodeLimit = 100_000

// blockStart is the block start the portfolio adds to the profile's own, or nil.
// Single-type blocks fill a carton load in milliseconds where a per-item search spends its
// whole budget, so the low-latency profiles run them as one more start and let the score
// decide; only where the lattice can express the whole request, since a start that fell back
// to the per-item solver would repeat one already in the portfolio. Every profile adds it to a
// request GridSolver takes: one lattice per container is not always the densest packing of a
// type that is not a cube, and the strip it leaves can hold turned copies. O(n + c * t) for t
// distinct item types, to check the gates.
func (o *SolverOrchestrator) blockStart(items []domain.ItemInstance, containers []*domain.Container,
	cfg *config.PackingConfig) *HomogeneousBlockSolver {
	if len(cfg.Solvers()) > 0 || len(o.customSolvers) > 0 || len(o.customConstraints) > 0 {
		return nil
	}
	fungible := GridSolver{}.Supports(items)
	if cfg.Profile() != config.Fast && cfg.Profile() != config.Balanced && !fungible {
		return nil
	}
	// A lattice takes whichever type fills best; it cannot honour a caller's say over which
	// item goes first, so it stays out when the items do not all lead alike.
	// items is empty where fixed placements cover the whole request.
	for _, item := range items {
		if OrderingLead(item, cfg).Compare(OrderingLead(items[0], cfg)) != 0 {
			return nil
		}
	}
	modes := []blockMode{countMode, volumeMode}
	if cfg.Profile() == config.Fast || fungible {
		// One enumeration, the one the objective ranks by: fast is latency-bound, and where
		// every item is the same box the most pieces are also the most volume.
		modes = []blockMode{countMode}
		if ranksByVolume(cfg) {
			modes = []blockMode{volumeMode}
		}
	}
	solver := newBoundedBlockSolver(modes, blockStartNodeLimit)
	if len(containers) == 0 {
		return nil
	}
	for _, container := range containers {
		if !solver.supports(container, items, cfg) {
			return nil
		}
	}
	return solver
}

// withoutABlockStartThatOnlyTies drops the added block start's answer unless it strictly
// beats every start of the profile's own: on a tie the ranking falls to the solver name,
// which would hand the result to a lattice that knows nothing of the orderings the profile's
// own starts honour. Its start record stays. O(s) scores.
func withoutABlockStartThatOnlyTies(run PortfolioRun, starts []start, cfg *config.PackingConfig) PortfolioRun {
	added := ""
	for _, current := range starts {
		if isAddedBlockStart(current.solver) {
			added = current.id()
			break
		}
	}
	if added == "" {
		return run
	}
	scorer := ResolveObjective(cfg.Objective(), cfg)
	var bestOwn ObjectiveScore
	for _, solution := range run.Solutions {
		if solution.SolverName == added {
			continue
		}
		if score := scorer.Score(solution); bestOwn == nil || score.Compare(bestOwn) < 0 {
			bestOwn = score
		}
	}
	if bestOwn == nil {
		return run
	}
	kept := make([]RawSolution, 0, len(run.Solutions))
	for _, solution := range run.Solutions {
		if solution.SolverName != added || scorer.Score(solution).Compare(bestOwn) < 0 {
			kept = append(kept, solution)
		}
	}
	return PortfolioRun{kept, run.Starts}
}

func (o *SolverOrchestrator) solvers(items []domain.ItemInstance, cfg *config.PackingConfig) []SingleContainerSolver {
	var base []SingleContainerSolver
	if names := cfg.Solvers(); len(names) > 0 {
		base = o.namedSolvers(names)
	} else {
		base = o.defaultSolvers(items, cfg)
	}
	return append(append([]SingleContainerSolver(nil), o.customSolvers...), base...)
}

func (o *SolverOrchestrator) namedSolvers(names []string) []SingleContainerSolver {
	var unknown []string
	for _, name := range names {
		if !containsName(solverNames, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		refuse(&UnknownSolverError{"unknown solver name(s) " + pythonList(unknown) + "; expected one of " +
			pythonList(sortedStrings(solverNames))})
	}
	solvers := make([]SingleContainerSolver, len(names))
	for index, name := range names {
		solvers[index] = o.solver(name)
	}
	return solvers
}

func containsName(names []string, wanted string) bool {
	for _, name := range names {
		if name == wanted {
			return true
		}
	}
	return false
}

func (o *SolverOrchestrator) solver(name string) SingleContainerSolver {
	switch name {
	case "grid":
		return GridSolver{}
	case "extreme_points":
		return NewExtremePointSolver(o.customConstraints, o.scorer)
	case "homogeneous_blocks":
		return NewHomogeneousBlockSolver(o.customConstraints)
	case "layer":
		return NewLayerSolver(o.customConstraints, o.scorer)
	case "maximal_spaces":
		return NewMaximalSpaceSolver(o.customConstraints, o.scorer)
	}
	return NewExactSmallSolver(o.customConstraints, o.scorer)
}

func (o *SolverOrchestrator) defaultSolvers(items []domain.ItemInstance, cfg *config.PackingConfig) []SingleContainerSolver {
	grid := GridSolver{}
	if grid.Supports(items) && len(o.customConstraints) == 0 {
		if cfg.Profile() == config.Fast {
			return []SingleContainerSolver{grid}
		}
		return []SingleContainerSolver{grid, NewExtremePointSolver(nil, o.scorer)}
	}
	if cfg.Profile() == config.Fast {
		return []SingleContainerSolver{NewLayerSolver(o.customConstraints, o.scorer)}
	}
	small := int64(len(items)) <= cfg.ExactItemLimit()
	if cfg.Profile() == config.ExactSmall && small {
		return []SingleContainerSolver{NewExactSmallSolver(o.customConstraints, o.scorer),
			NewExtremePointSolver(o.customConstraints, o.scorer)}
	}
	if cfg.Profile() == config.Quality {
		var quality []SingleContainerSolver
		if small {
			quality = append(quality, NewExactSmallSolver(o.customConstraints, o.scorer))
		}
		return append(quality, NewHomogeneousBlockSolver(o.customConstraints),
			NewExtremePointSolver(o.customConstraints, o.scorer), NewMaximalSpaceSolver(o.customConstraints, o.scorer),
			NewLayerSolver(o.customConstraints, o.scorer))
	}
	return []SingleContainerSolver{NewExtremePointSolver(o.customConstraints, o.scorer),
		NewLayerSolver(o.customConstraints, o.scorer)}
}

func (o *SolverOrchestrator) acrossContainers(solver SingleContainerSolver, items []domain.ItemInstance,
	containers []*domain.Container, cfg *config.PackingConfig, stats *SearchStats, deadline *Deadline,
	preloaded []*domain.PackedContainer) planOutcome {
	_, defaultSelector := o.customSelector.(DefaultContainerSelector)
	beam := cfg.ContainerPlanBeamWidth() > 1 && (o.customSelector == nil || defaultSelector)
	planner := o.planner()
	opened, reached := openPreloaded(solver, preloaded, items, containers, cfg, stats, deadline)
	if beam {
		return planner.plans(solver, items, opened, reached, containers, cfg, stats, deadline)
	}
	return planner.greedy(solver, items, opened, reached, containers, cfg, stats, deadline)
}

// planner spreads one start's items across containers with the caller's selector, if any.
func (o *SolverOrchestrator) planner() *containerPlanner {
	selector := o.customSelector
	if selector == nil {
		selector = DefaultContainerSelector{}
	}
	return &containerPlanner{selector, o.reasons}
}

// openPreloaded fills every container holding fixed items, first, and keeps it whatever it
// gets, returning the plan every start continues from. A container that search cannot fill
// (the deadline has passed, or the solver hit it) is kept with its fixed items alone:
// dropping it would drop items the request says are already loaded. O(f * S) for f fixed
// containers.
func openPreloaded(solver SingleContainerSolver, preloaded []*domain.PackedContainer, items []domain.ItemInstance,
	containers []*domain.Container, cfg *config.PackingConfig, stats *SearchStats, deadline *Deadline) (plan, bool) {
	current := plan{nil, items, newInventory(containers), map[string]int64{}, true, true}
	reached := false
	for _, fixed := range preloaded {
		seeded := fixed.Container().WithPreloaded(fixed.Placements())
		var one *SingleContainerSolution
		if !reached && !deadline.Expired() {
			var solved SingleContainerSolution
			if !untilTimeLimit(func() {
				solved = solver.PackOne(seeded, fixed.Sequence(), current.remaining, cfg, stats, deadline)
			}) {
				one = &solved
			}
		}
		if one == nil || one.TimeLimitReached {
			reached = true
		}
		state := NewContainerState(seeded, fixed.Sequence())
		if one != nil {
			state = one.State
		}
		committed, ids := commitState(state)
		sequences := current.copySequences()
		sequences[seeded.ID()] = fixed.Sequence()
		current = plan{append(append([]*domain.PackedContainer(nil), current.packed...), committed),
			withoutIDs(current.remaining, ids), current.stock.taken(seeded.ID()), sequences,
			current.exhaustive && one != nil && one.Exhaustive, current.dominant && one != nil && one.DominantLattice}
	}
	return current, reached
}
