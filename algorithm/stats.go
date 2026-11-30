package algorithm

import "github.com/packvium/packvium-go/result"

// SearchStats are per-start mutable work counters; they live only for one solve.
type SearchStats struct {
	CandidatesEvaluated       int64
	PlacementsAttempted       int64
	CandidatePointsConsidered int64
	CollisionChecks           int64
	SupportChecks             int64
	SpacePartitions           int64
	SearchNodesExpanded       int64
	// objectiveLowerBound is whatever SetObjectiveLowerBound last recorded; the engine records
	// nothing here, since every result's optimality now states the request's bound.
	objectiveLowerBound []int64
}

// Metrics is the public form of the counters.
func (s *SearchStats) Metrics() result.SolverMetrics {
	return result.SolverMetrics{
		CandidatePointsConsidered: s.CandidatePointsConsidered, OrientationsConsidered: s.PlacementsAttempted,
		FeasibleCandidates: s.CandidatesEvaluated, CollisionChecks: s.CollisionChecks,
		SupportChecks: s.SupportChecks, SpacePartitions: s.SpacePartitions,
		SearchNodesExpanded: s.SearchNodesExpanded,
	}
}

// ObjectiveLowerBound is a copy of the recorded bound, or nil when none was recorded.
//
// Deprecated: the engine no longer records a bound on the stats; read the result's
// optimality, or call ObjectiveBoundFor. Kept so 1.x callers still compile.
func (s *SearchStats) ObjectiveLowerBound() []int64 {
	if s.objectiveLowerBound == nil {
		return nil
	}
	return append([]int64(nil), s.objectiveLowerBound...)
}

// SetObjectiveLowerBound records a copy of bound.
//
// Deprecated: nothing reads it; kept so 1.x callers still compile.
func (s *SearchStats) SetObjectiveLowerBound(bound []int64) {
	s.objectiveLowerBound = append([]int64{}, bound...)
}
