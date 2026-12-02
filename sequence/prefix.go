package sequence

import (
	"math/big"

	"github.com/packvium/packvium-go/constraint"
	"github.com/packvium/packvium-go/domain"
)

// VerifyLoadingPrefixBusinessRules reuses the load calculations proven for a finished scene
// against every loading prefix, not only the final state, and returns a *SequenceReplayError
// at the first step whose prefix breaks a limit: knowing which addition first broke it is
// more useful than "the finished scene is invalid".
//
// A scene with no load rule and no elevated contact rule is answered in O(n). Otherwise a
// floor step nothing rests on, with no nesting yet, bears nothing and changes no other load,
// so only its own density is checked, O(1); every other step rebuilds the prefix's load graph,
// O(n^2) worst case. Ground contact rules are re-derived from the prefix exactly as the
// support constraint defines a supporting surface: at replay time the prefix is already the
// complete set.
func VerifyLoadingPrefixBusinessRules(placements []domain.Placement, order []int, container *domain.Container) error {
	if err := requirePermutation(order, len(placements)); err != nil {
		return err
	}
	rules := prefixRulesOf(placements, constraint.DensityLimitTicks(container))
	if !rules.load && !rules.ground {
		return nil
	}
	all := constraint.Units(placements)
	present := make([]domain.Placement, 0, len(placements))
	units := make([]constraint.LoadUnit, 0, len(placements))
	elevatedBases := map[int64]bool{}
	anyNesting := false
	for step, index := range order {
		candidate, unit := placements[index], all[index]
		present, units = append(present, candidate), append(units, unit)
		box := candidate.EnvelopeBox()
		if box.Origin().Z() != 0 {
			elevatedBases[box.Origin().Z()] = true
		}
		anyNesting = anyNesting || unit.NestingItemID != nil
		isolatedFloorStep := box.Origin().Z() == 0 && !anyNesting && !elevatedBases[box.Z2()]
		if problem := rules.stepProblem(present, units, isolatedFloorStep); problem != nil {
			return replayError(index, step, problem.Code+": "+problem.Detail)
		}
	}
	return nil
}

// prefixRules is which of the prefix checks a scene can fail at all.
type prefixRules struct {
	densityLimit *int64
	grouped      bool
	nonStackable bool
	load, ground bool
}

// prefixRulesOf reads once which rules any placement declares. A caller may hand this any
// scene, validated or not, so the stacking-group rule is re-checked too, only when some item
// declares a list. O(n).
func prefixRulesOf(placements []domain.Placement, densityLimit *int64) prefixRules {
	rules := prefixRules{densityLimit: densityLimit}
	limited := false
	for _, placement := range placements {
		item := placement.Instance().Item()
		rules.grouped = rules.grouped || item.AcceptsStackingGroups().Len() > 0
		rules.nonStackable = rules.nonStackable || !item.Stackable()
		limited = limited || item.MaxTopLoad() != nil || item.MaxStackedItems() != nil
		rule := item.GroundContactRule()
		rules.ground = rules.ground || (rule != nil && *rule != "free" && placement.EnvelopeBox().Origin().Z() != 0)
	}
	rules.load = densityLimit != nil || rules.grouped || rules.nonStackable || limited
	return rules
}

// stepProblem is the first rule the prefix ending in its last placement breaks, or nil.
func (r prefixRules) stepProblem(present []domain.Placement, units []constraint.LoadUnit, isolatedFloorStep bool) *constraint.Violation {
	var problem *constraint.Violation
	switch {
	case isolatedFloorStep:
		problem = ownDensityProblem(units[len(units)-1], r.densityLimit)
	case r.load:
		problem = r.loadProblem(present, units)
	}
	if problem == nil && r.ground {
		problem = groundContactProblem(present)
	}
	return problem
}

// ownDensityProblem is a unit bearing nothing but itself crushing its own footprint.
func ownDensityProblem(unit constraint.LoadUnit, densityLimit *int64) *constraint.Violation {
	if densityLimit == nil {
		return nil
	}
	bearing := new(big.Int).Mul(big.NewInt(unit.WeightTicks), big.NewInt(constraint.SquareMetreTicks))
	allowed := new(big.Int).Mul(big.NewInt(*densityLimit), unit.Box.Dimensions().ExactBaseArea().Big())
	if bearing.Cmp(allowed) > 0 {
		return &constraint.Violation{Code: "stack_density_exceeded", Detail: unit.Label}
	}
	return nil
}

func (r prefixRules) loadProblem(present []domain.Placement, units []constraint.LoadUnit) *constraint.Violation {
	graph := constraint.NewLoadSupportGraph(units, 1)
	analysis := constraint.NewLoadAnalysis(units, graph)
	if problem := analysis.Overloaded(); problem != nil {
		return problem
	}
	if problem := analysis.StackLimitExceeded(); problem != nil {
		return problem
	}
	if problem := analysis.StackDensityExceeded(r.densityLimit); problem != nil {
		return problem
	}
	if r.nonStackable {
		for index, count := range analysis.StackedCounts() {
			if !present[index].Instance().Item().Stackable() && count > 0 {
				return &constraint.Violation{Code: "non_stackable_item_has_load", Detail: units[index].Label}
			}
		}
	}
	if r.grouped {
		return graph.NonStackableFailure(present, present[len(present)-1].Instance(), len(present)-1)
	}
	return nil
}

func groundContactProblem(present []domain.Placement) *constraint.Violation {
	candidate := present[len(present)-1]
	rule := candidate.Instance().Item().GroundContactRule()
	box := candidate.EnvelopeBox()
	if rule == nil || *rule == "free" || box.Origin().Z() == 0 {
		return nil
	}
	support := constraint.CandidateView(present[:len(present)-1], candidate.Instance(), box)
	count := len(support.Supporters())
	violated := (*rule == "covered" && !constraint.TouchesCorners(box, support.SupporterBoxes())) ||
		(*rule == "single" && count != 1) || (*rule == "multiple" && count < 2)
	if violated {
		return &constraint.Violation{Code: "ground_contact_violation", Detail: candidate.Instance().ID()}
	}
	return nil
}
