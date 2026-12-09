// Package packer solves a packing request: it runs the solver portfolio, validates and
// scores every answer, and returns the best with its ranked alternatives.
package packer

import (
	"fmt"
	"sort"

	"github.com/packvium/packvium-go/algorithm"
	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/result"
	"github.com/packvium/packvium-go/validation"
)

// Packer is an immutable solver for one configuration and set of extensions.
type Packer struct {
	cfg        *config.PackingConfig
	extensions *algorithm.ExtensionRegistry
	scorer     algorithm.SolutionScorer
	clock      algorithm.Clock
}

// New is a packer with the configured objective and the monotonic clock; nil extensions are
// the built-ins only.
func New(cfg *config.PackingConfig, extensions *algorithm.ExtensionRegistry) *Packer {
	return NewWith(cfg, extensions, nil, nil)
}

// NewWith also takes a solution scorer overriding the configured objective, and a clock; nil
// for either is the default.
func NewWith(cfg *config.PackingConfig, extensions *algorithm.ExtensionRegistry, scorer algorithm.SolutionScorer,
	clock algorithm.Clock) *Packer {
	if extensions == nil {
		extensions = algorithm.NoExtensions()
	}
	return &Packer{cfg, extensions, scorer, clock}
}

// UnratedWeightError is a finished answer whose billed weight the tariff cannot price.
type UnratedWeightError struct{ Message string }

func (e *UnratedWeightError) Error() string { return e.Message }

// Pack solves the request. A malformed request, an unpriceable objective or answer, and an
// arithmetic overflow are returned as errors, never panics.
func (p *Packer) Pack(items []*domain.Item, containers []*domain.Container) (*result.PackingResult, error) {
	return p.PackWithFixedPlacements(items, containers, nil)
}

// PackWithFixedPlacements is Pack with items pinned before the solve. Fixed items take the
// first instances of their type, their containers open first and are always kept, and the
// solve packs around them. A fixed set that is not a valid packing on its own, or a placement
// with an empty id, an unknown orientation or a container instance below one, is refused with
// a *domain.InvalidRequestError whose Code is "invalid_fixed_placement".
func (p *Packer) PackWithFixedPlacements(items []*domain.Item, containers []*domain.Container,
	fixed []domain.FixedPlacement) (packed *result.PackingResult, err error) {
	return p.PackWithCurrency(items, containers, fixed, nil)
}

// PackWithCurrency is PackWithFixedPlacements for a request declaring its ISO 4217 currency,
// nil for none. The code is echoed by the result and every alternative and never scored; a
// rate table stating another one is refused.
func (p *Packer) PackWithCurrency(items []*domain.Item, containers []*domain.Container,
	fixed []domain.FixedPlacement, currency *string) (packed *result.PackingResult, err error) {
	defer algorithm.RecoverRefusal(&err)
	// The JSON path's rules, with its reason and field: a request built from objects is refused
	// exactly where the same request as JSON would be.
	if err := checkObjects(p.cfg, items, containers, fixed, currency); err != nil {
		return nil, err
	}
	return p.packChecked(items, containers, fixed, currency)
}

// packChecked is PackWithCurrency once the request's rules have passed.
func (p *Packer) packChecked(items []*domain.Item, containers []*domain.Container,
	fixed []domain.FixedPlacement, currency *string) (*result.PackingResult, error) {
	request, err := domain.NewPackingRequest(items, solvingFrames(containers))
	if err != nil {
		return nil, err
	}
	request = request.WithFixedPlacements(fixed)
	if err := refuseUnpriceableObjectives(p.cfg, request); err != nil {
		return nil, err
	}
	load, err := admitFixedPlacements(request, p.cfg.MinimumSupportRatio(), p.cfg.Clearance(), p.cfg.MaxContainers())
	if err != nil {
		return nil, err
	}
	// Once per pack, from the request alone and before the first solver runs, so whether a
	// result states a bound never depends on which solver won or how much time was left.
	bound := p.objectiveBound(request)
	clock := p.clock
	if clock == nil {
		clock = algorithm.MonotonicClock()
	}
	deadline := algorithm.DeadlineWithClock(p.cfg.TimeLimitMS(), clock)
	portfolio := algorithm.NewSolverOrchestrator(p.extensions).SolvePortfolioFrom(load.free,
		request.Containers(), p.cfg, deadline, load.containers)
	scorer := p.scorer
	if scorer == nil {
		scorer = algorithm.ResolveObjective(p.cfg.Objective(), p.cfg)
	}
	order := requestOrder(items)
	ranked := make([]*result.PackingResult, 0, len(portfolio.Solutions))
	for _, raw := range portfolio.Solutions {
		one, err := p.rank(raw, request, portfolio.Starts, scorer, deadline, bound, order)
		if err != nil {
			return nil, err
		}
		ranked = append(ranked, one)
	}
	ranked = sortResults(ranked)
	var valid []*result.PackingResult
	for _, one := range ranked {
		if one.Status != result.InvalidResult {
			valid = append(valid, one)
		}
	}
	selected := ranked
	if len(valid) > 0 {
		selected = valid
	}
	best := selected[0]
	if unpriceable := algorithm.UnpriceableContainer(best.Containers, p.cfg); unpriceable != nil {
		return nil, unratedWeight(unpriceable)
	}
	// The unpriceable sentinel is a search device, never an answer, for runner-ups too: filter
	// before slicing to top-k.
	var alternatives []*result.PackingResult
	for _, one := range selected[1:] {
		if int64(len(alternatives)) >= p.cfg.TopK()-1 {
			break
		}
		if algorithm.UnpriceableContainer(one.Containers, p.cfg) == nil {
			alternatives = append(alternatives, one.WithCurrency(currency))
		}
	}
	return best.WithCurrency(currency).WithAlternatives(alternatives), nil
}

// solvingFrames is every container as the solvers pack it: a pallet with an overhang limit
// becomes its widened frame carrying its deck, so no solver, bound or validator needs to know
// the limit exists. O(c).
func solvingFrames(containers []*domain.Container) []*domain.Container {
	frames := make([]*domain.Container, len(containers))
	for index, container := range containers {
		frames[index] = container.SolvingFrame()
	}
	return frames
}

// sortResults ranks valid answers first, then by score, then by start id, ties stable.
func sortResults(ranked []*result.PackingResult) []*result.PackingResult {
	keys := make([]algorithm.SortKey, len(ranked))
	for index, one := range ranked {
		invalid := int64(0)
		if one.Status == result.InvalidResult {
			invalid = 1
		}
		keys[index] = algorithm.Key(algorithm.Int(invalid), algorithm.Nested(algorithm.Ints(one.Score)),
			algorithm.Str(one.Algorithm.Solver))
	}
	order := make([]int, len(ranked))
	for index := range order {
		order[index] = index
	}
	sort.SliceStable(order, func(i, j int) bool { return keys[order[i]].Less(keys[order[j]]) })
	out := make([]*result.PackingResult, len(ranked))
	for position, index := range order {
		out[position] = ranked[index]
	}
	return out
}

// refuseUnpriceableObjectives refuses, before any solver runs, a cost objective without a
// divisor and a landed-cost objective over a container without a tariff: both are static
// properties of the request. There is no library-chosen default divisor.
func refuseUnpriceableObjectives(cfg *config.PackingConfig, request *domain.PackingRequest) error {
	objective := cfg.Objective()
	priced := objective == "shipping_cost" || objective == algorithm.LandedCostObjective
	if priced && cfg.DimensionalWeightDivisor() == nil {
		return &algorithm.UnknownObjectiveError{Message: "the " + objective +
			" objective requires configuration.dimensional_weight_divisor"}
	}
	if objective != algorithm.LandedCostObjective {
		return nil
	}
	for _, container := range request.Containers() {
		if container.RateTable() == nil {
			return &algorithm.UnknownObjectiveError{Message: "the lowest_landed_cost objective requires a rate_table " +
				"on every container; '" + container.ID() + "' has none"}
		}
	}
	return nil
}

// unratedWeight refuses a finished answer whose billed weight its tariff cannot price.
func unratedWeight(unpriceable *algorithm.Unpriceable) error {
	return &UnratedWeightError{fmt.Sprintf(
		"container '%s' bills at %d g, above its rate table's last bracket (%d g); the shipment has no published price",
		unpriceable.ContainerID, unpriceable.BilledGrams, unpriceable.LastBracketG)}
}

// objectiveBound is the request's lower bound in the objective's score order, over every
// instance, fixed placements included, or nil. A custom solution scorer ranks by positions
// the bound knows nothing about, so it gets none.
func (p *Packer) objectiveBound(request *domain.PackingRequest) []int64 {
	if p.scorer != nil {
		return nil
	}
	return algorithm.ObjectiveBoundForConfig(request.Instances(), request.Containers(), p.cfg)
}

func (p *Packer) rank(raw algorithm.RawSolution, request *domain.PackingRequest, records []result.StartRecord,
	scorer algorithm.SolutionScorer, deadline *algorithm.Deadline, bound []int64,
	order map[string]int) (*result.PackingResult, error) {
	score := []int64(scorer.Score(raw))
	status := statusOf(raw)
	var warnings []string
	if p.cfg.ValidateResult() {
		if report := p.validate(raw, request); !report.Valid() {
			status = result.InvalidResult
			for _, issue := range report.Issues() {
				warnings = append(warnings, issue.Code+": "+issue.Detail)
			}
		}
	}
	if unsupported := result.UnsupportedPlacementsWarning(raw.Containers, p.cfg.MinimumSupportRatio()); unsupported != "" {
		warnings = append(warnings, unsupported)
	}
	termination, err := result.AggregateTermination(markWinner(records, raw.SolverName), status == result.InvalidResult)
	if err != nil {
		return nil, err
	}
	if raw.EffortLimitReached && !raw.TimeLimitReached {
		termination = termination.WithCode("effort_limit")
	}
	globalDeadline, _ := termination.Attribute("global_deadline_reached")
	report := result.AlgorithmReport{
		Profile: string(p.cfg.Profile()), Solver: raw.SolverName, DurationMS: deadline.ElapsedMS(), Seed: p.cfg.Seed(),
		TimeLimitReached: globalDeadline == true || raw.TimeLimitReached, EffortLimitReached: raw.EffortLimitReached,
		CandidatesEvaluated: raw.Stats.CandidatesEvaluated, PlacementsAttempted: raw.Stats.PlacementsAttempted,
		Metrics: raw.Stats.Metrics(),
	}
	return statedOptimality(result.NewPackingResult(status, raw.Containers, inRequestOrder(raw.Unpacked, order),
		report, score, warnings, termination, p.cfg.Objective()), bound), nil
}

// requestOrder is each item id's position in the request. O(items).
func requestOrder(items []*domain.Item) map[string]int {
	order := make(map[string]int, len(items))
	for index, item := range items {
		order[item.ID()] = index
	}
	return order
}

// inRequestOrder is unpacked in the order the request listed the items, each item's
// instances by number, so every engine reports one order whichever search left the items out
// and in whichever order it gave up on them. Sorted once where the result is assembled, never
// inside a solver: which instances a search leaves out is unchanged. O(u log u) for u
// unpacked instances.
func inRequestOrder(unpacked []domain.UnpackedItem, order map[string]int) []domain.UnpackedItem {
	sorted := append([]domain.UnpackedItem(nil), unpacked...)
	sort.SliceStable(sorted, func(left, right int) bool {
		leftItem, rightItem := sorted[left].Instance, sorted[right].Instance
		leftPosition, rightPosition := order[leftItem.Item().ID()], order[rightItem.Item().ID()]
		if leftPosition != rightPosition {
			return leftPosition < rightPosition
		}
		return leftItem.Sequence() < rightItem.Sequence()
	})
	return sorted
}

// statedOptimality is ranked with the optimality its score states against the request's
// bound. Attainment is the only route to optimal: a complete result whose score meets the
// bound on every position is proven, and nothing else is, since an exhausted candidate set
// covers only the points it generated. A result the bound does not speak for keeps the
// optimality its status alone derives. O(1).
func statedOptimality(ranked *result.PackingResult, bound []int64) *result.PackingResult {
	if bound == nil || ranked.Status == result.InvalidResult {
		return ranked
	}
	statement := algorithm.StatementOf(ranked.Score, bound)
	if statement == nil {
		return ranked
	}
	if ranked.Complete() && statement.Gap == nil {
		ranked = ranked.WithStatus(result.Optimal)
	}
	return ranked.WithOptimality(optimalityFact(ranked.Optimality.Code(), statement))
}

// optimalityFact is the optimality code with the statement's fields, in the order the
// reference writes them.
func optimalityFact(code string, statement *algorithm.BoundStatement) result.ResultFact {
	fields := []interface{}{"lower_bound", integerList(statement.LowerBound)}
	if gap := statement.Gap; gap != nil {
		fields = append(fields, "gap_key", int64(gap.Key), "absolute_gap", gap.AbsoluteGap)
		if gap.Bound > 0 {
			// Unreduced, so the pair reads as (score - bound, bound) by eye.
			fields = append(fields, "relative_gap",
				map[string]interface{}{"numerator": gap.AbsoluteGap, "denominator": gap.Bound})
		}
	}
	return result.NewResultFactWith(code, fields...)
}

func integerList(values []int64) []interface{} {
	out := make([]interface{}, len(values))
	for index, value := range values {
		out[index] = value
	}
	return out
}

func statusOf(raw algorithm.RawSolution) result.PackingStatus {
	if len(raw.Unpacked) > 0 {
		if raw.TimeLimitReached {
			return result.TimeLimit
		}
		return result.BestFound
	}
	// RawSolution.Exhaustive is a hint for extension scorers, not a proof: optimal comes only
	// from attaining the request's lower bound (statedOptimality).
	return result.Feasible
}

// validate re-derives every guarantee from per-item placements, so a compact lattice container
// is expanded just for the check; the returned result stays compact.
func (p *Packer) validate(raw algorithm.RawSolution, request *domain.PackingRequest) validation.ValidationReport {
	expanded := make([]*domain.PackedContainer, len(raw.Containers))
	for index, container := range raw.Containers {
		expanded[index] = container
		if container.LatticeSummary() != nil {
			expanded[index] = domain.NewPackedContainer(container.Container(), container.Sequence(),
				container.ExpandPlacements())
		}
	}
	clearance := p.cfg.Clearance()
	return validation.ValidateWithUnpacked(request, expanded, p.cfg.MinimumSupportRatio(), &clearance, raw.Unpacked)
}

// markWinner selects the first start record carrying the winner's id.
func markWinner(records []result.StartRecord, solverName string) []result.StartRecord {
	marked := make([]result.StartRecord, len(records))
	winnerMarked := false
	for index, record := range records {
		record.Selected = !winnerMarked && record.ID == solverName
		winnerMarked = winnerMarked || record.Selected
		marked[index] = record
	}
	return marked
}
