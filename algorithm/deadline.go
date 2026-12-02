package algorithm

import (
	"time"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/internal/ints"
	"github.com/packvium/packvium-go/internal/wide"
)

// MinimumSliceNS is the least a multi-start is ever given, or a long start list would hand
// out slices too small to place one item.
const MinimumSliceNS int64 = 1_000_000

// Clock reads monotonic nanoseconds from an arbitrary origin.
type Clock func() int64

// MonotonicClock reads the process's monotonic clock; it is the only clock the engine reads.
func MonotonicClock() Clock {
	origin := time.Now()
	return func() int64 { return int64(time.Since(origin)) }
}

// TimeLimitReached unwinds a search that ran out of time or effort. It travels as a panic
// value, exactly where the reference throws, and every solver that can stop early recovers it
// at the boundary the reference catches it at.
type TimeLimitReached struct{ message string }

func (t TimeLimitReached) Error() string { return t.message }

// Deadline is a monotonic budget that can hand bounded sub-budgets to individual starts. An
// attached effort budget is read against a live SearchStats, so Expired trips on whichever
// bound, time or counted work, is hit first.
//
// A spent budget answers true to a poll, and that poll is a search refusing further work: the
// deadline records it, so the effort flag says the budget stopped the search, not that a
// counter equals its limit afterwards. A search that used exactly its budget and finished was
// not stopped. Code asking afterwards whether a search was cut reads Stopped, which records
// nothing.
type Deadline struct {
	limitNS int64
	clock   Clock
	started int64
	effort  *config.EffortBudget
	stats   *SearchStats
	// effortStopped is per-solve state: set once a poll found the effort budget spent and the
	// search stopped there.
	effortStopped bool
}

func newDeadline(limitNS int64, clock Clock, effort *config.EffortBudget, stats *SearchStats) *Deadline {
	return &Deadline{limitNS: limitNS, clock: clock, started: clock(), effort: effort, stats: stats}
}

// DeadlineOfMilliseconds is a budget on the monotonic clock.
func DeadlineOfMilliseconds(milliseconds int64) *Deadline {
	return DeadlineWithClock(milliseconds, MonotonicClock())
}

// DeadlineWithClock is a budget on the given clock.
func DeadlineWithClock(milliseconds int64, clock Clock) *Deadline {
	return newDeadline(ints.MulExact(milliseconds, 1_000_000), clock, nil, nil)
}

// ElapsedMS is the whole milliseconds since the budget started.
func (d *Deadline) ElapsedMS() int64 { return (d.clock() - d.started) / 1_000_000 }

// RemainingNS is the budget left, negative once it is spent.
func (d *Deadline) RemainingNS() int64 { return d.limitNS - (d.clock() - d.started) }

// EffortExceeded reports whether the attached effort budget is spent; a query that records
// nothing.
func (d *Deadline) EffortExceeded() bool {
	return d.effort != nil && d.stats != nil &&
		d.effort.Exceeded(d.stats.CandidatesEvaluated, d.stats.PlacementsAttempted, d.stats.SearchNodesExpanded)
}

// EffortStops reports whether the effort budget stops the search at this poll, recording that
// it did. Only a caller about to do more work asks: asking is refusing it.
func (d *Deadline) EffortStops() bool {
	if !d.EffortExceeded() {
		return false
	}
	d.effortStopped = true
	return true
}

// EffortStopped reports whether a poll found the effort budget spent and stopped the search.
func (d *Deadline) EffortStopped() bool { return d.effortStopped }

// Stopped reports whether the search was cut, by the effort budget at a poll or by the clock;
// it records nothing.
func (d *Deadline) Stopped() bool { return d.effortStopped || d.RemainingNS() <= 0 }

// Expired is a poll: whether either bound has been hit, recording an effort stop.
func (d *Deadline) Expired() bool { return d.EffortStops() || d.RemainingNS() <= 0 }

// Slice is this budget shared among parts starts, never below MinimumSliceNS unless less
// than that remains.
func (d *Deadline) Slice(parts int64) *Deadline { return d.Share(1, parts) }

// Share is weight/total of what is left, never below MinimumSliceNS unless less than that
// remains; all of it when this is the last share. O(1).
func (d *Deadline) Share(weight, total int64) *Deadline {
	remaining := d.RemainingNS()
	// Past the limit the share is expired whatever its size.
	if total <= weight || remaining <= 0 {
		return newDeadline(remaining, d.clock, d.effort, d.stats)
	}
	// remaining x weight can pass 64 bits for a vast time limit; the quotient cannot.
	share, _ := wide.Mul(remaining, weight).QuoSmall(uint64(total)).Int64()
	return newDeadline(ints.Max(share, ints.Min(remaining, MinimumSliceNS)), d.clock, d.effort, d.stats)
}

// WithEffort binds an effort budget to one start's own stats, keeping the same time bound.
func (d *Deadline) WithEffort(budget *config.EffortBudget, stats *SearchStats) *Deadline {
	return newDeadline(d.RemainingNS(), d.clock, budget, stats)
}

// Check unwinds the search with TimeLimitReached once the budget is spent.
func (d *Deadline) Check() {
	if d.Expired() {
		panic(TimeLimitReached{"packing time limit reached"})
	}
}

// untilTimeLimit runs search and reports whether it was cut by TimeLimitReached. Any other
// panic keeps unwinding.
func untilTimeLimit(search func()) (reached bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if _, ok := recovered.(TimeLimitReached); !ok {
				panic(recovered)
			}
			reached = true
		}
	}()
	search()
	return false
}

// placementCeilings are the PlacementsAttempted and CandidatesEvaluated values of stats at
// which the budget stops a search, nil for a counter no limit reads. A scan compares a counter
// with its ceiling before each step, so the counter never passes its limit. O(1).
func (d *Deadline) placementCeilings(stats *SearchStats) (attempts, candidates *int64) {
	if d.effort == nil || d.stats != stats {
		return nil, nil
	}
	return d.effort.MaxPlacementAttempts, d.effort.MaxCandidatesEvaluated
}

// effortRoom reports whether the budget leaves room for candidates, placements and nodes more
// counted steps on stats, so a solver that counts a run of steps at once never passes a
// limit; a query that records nothing. O(1).
func (d *Deadline) effortRoom(stats *SearchStats, candidates, placements, nodes int64) bool {
	if d.effort == nil || d.stats != stats {
		return true
	}
	return fits(d.effort.MaxCandidatesEvaluated, stats.CandidatesEvaluated, candidates) &&
		fits(d.effort.MaxPlacementAttempts, stats.PlacementsAttempted, placements) &&
		fits(d.effort.MaxSearchNodes, stats.SearchNodesExpanded, nodes)
}

func fits(limit *int64, used, more int64) bool { return limit == nil || used+more <= *limit }

// searchNodeCeiling is the stats.SearchNodesExpanded at which the attached budget stops a
// search counting nodes on stats, or nil when counting there can never trip it: no budget,
// no node bound, or a budget that reads another SearchStats.
func (d *Deadline) searchNodeCeiling(stats *SearchStats) *int64 {
	if d.effort == nil || d.effort.MaxSearchNodes == nil || d.stats != stats {
		return nil
	}
	return d.effort.MaxSearchNodes
}
