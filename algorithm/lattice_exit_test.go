package algorithm

import (
	"reflect"
	"strings"
	"testing"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
)

// Where a complete lattice ends the portfolio, as the reference's
// test_solvers.py. Six 100x200x200 cartons lie flat in a 500x300x200 box as one lattice, and
// seven with two turned into the strip it leaves.
func lattices(t *testing.T, length, width, height, quantity, boxLength, boxWidth, boxHeight,
	boxes int64) ([]domain.ItemInstance, []*domain.Container) {
	t.Helper()
	spec := domain.NewItemSpec("carton", domain.MustDimensions(mm(length), mm(width), mm(height)))
	spec.Quantity = quantity
	item, err := domain.NewItem(spec)
	if err != nil {
		t.Fatal(err)
	}
	containerSpec := domain.ContainerSpec{ID: "box",
		InnerDimensions: domain.MustDimensions(mm(boxLength), mm(boxWidth), mm(boxHeight))}
	if boxes > 0 {
		containerSpec.Quantity = &boxes
	}
	container, err := domain.NewContainer(containerSpec)
	if err != nil {
		t.Fatal(err)
	}
	return item.Instances(), []*domain.Container{container}
}

func boundedRun(t *testing.T, items []domain.ItemInstance, containers []*domain.Container,
	options config.Options) PortfolioRun {
	t.Helper()
	options.TimeLimitMS = 60_000
	cfg, err := config.New(options)
	if err != nil {
		t.Fatal(err)
	}
	return NewSolverOrchestrator(NoExtensions()).SolvePortfolio(items, containers, cfg, DeadlineOfMilliseconds(60_000))
}

func startedSolvers(run PortfolioRun) []string {
	var names []string
	for _, record := range run.Starts {
		if record.Started {
			names = append(names, strings.Split(record.ID, ":")[0])
		}
	}
	return names
}

func TestACompleteLatticeThatAttainsTheBoundEndsTheSearch(t *testing.T) {
	items, containers := lattices(t, 20, 20, 20, 2000, 400, 400, 400, 20)
	run := boundedRun(t, items, containers, config.Default(config.Balanced))
	if started := startedSolvers(run); !reflect.DeepEqual(started, []string{"grid"}) {
		t.Fatalf("started %v", started)
	}
}

func TestALatticeAboveTheBoundLeavesOnlyTheBlockStartToRun(t *testing.T) {
	for _, profile := range []config.SolverProfile{config.Fast, config.Balanced, config.Quality} {
		for _, coordinates := range []bool{true, false} {
			items, containers := lattices(t, 100, 200, 200, 14, 500, 300, 200, 0)
			options := config.Default(profile)
			options.RequirePlacementCoordinates = coordinates
			run := boundedRun(t, items, containers, options)
			if started := startedSolvers(run); !reflect.DeepEqual(started, []string{"grid", "homogeneous_blocks"}) {
				t.Fatalf("%v %v: started %v", profile, coordinates, started)
			}
			used := map[string]int{}
			for _, solution := range run.Solutions {
				used[strings.Split(solution.SolverName, ":")[0]] = len(solution.Containers)
			}
			if !reflect.DeepEqual(used, map[string]int{"grid": 3, "homogeneous_blocks": 2}) {
				t.Fatalf("%v %v: containers %v", profile, coordinates, used)
			}
		}
	}
}

func TestARestartBudgetOfTwoStillBuysTheBlockStartAfterALattice(t *testing.T) {
	for restarts, want := range map[int64][]string{1: {"grid"}, 2: {"grid", "homogeneous_blocks"},
		8: {"grid", "homogeneous_blocks"}} {
		items, containers := lattices(t, 100, 200, 200, 14, 500, 300, 200, 0)
		options := config.Default(config.Balanced)
		limit := restarts
		options.EffortBudget = &config.EffortBudget{MaxRestarts: &limit}
		run := boundedRun(t, items, containers, options)
		if started := startedSolvers(run); !reflect.DeepEqual(started, want) {
			t.Fatalf("max_restarts %d: started %v", restarts, started)
		}
		if int64(len(run.Starts)) != restarts {
			t.Fatalf("max_restarts %d: %d records", restarts, len(run.Starts))
		}
	}
}

func TestAnIncompleteLatticeIsCompletedByTheBlockStartUnderFast(t *testing.T) {
	items, containers := lattices(t, 100, 200, 200, 7, 500, 300, 200, 1)
	run := boundedRun(t, items, containers, config.Default(config.Fast))
	var left []int
	for _, solution := range run.Solutions {
		left = append(left, len(solution.Unpacked))
	}
	if !reflect.DeepEqual(left, []int{1, 0}) {
		t.Fatalf("unpacked %v", left)
	}
}

func TestALatticeAnswerStandsWhereABlockStartWouldScanTooMuch(t *testing.T) {
	for _, coordinates := range []bool{true, false} {
		items, containers := lattices(t, 10, 10, 10, 1, 10, 10, 10, 0)
		options := config.Default(config.Balanced)
		options.RequirePlacementCoordinates = coordinates
		cfg, err := config.New(options)
		if err != nil {
			t.Fatal(err)
		}
		one := boundedRun(t, items, containers, options).Solutions[0].Containers[0]
		// A larger type on offer keeps the bound below one item a container, and items x
		// containers is then the square of the container count.
		_, larger := lattices(t, 10, 10, 10, 1, 500, 500, 500, 0)
		for count, settles := range map[int]bool{1414: false, 1415: true} {
			packed := make([]*domain.PackedContainer, count)
			for index := range packed {
				packed[index] = one
			}
			if latticeSettles(RawSolution{Containers: packed}, larger, cfg) != settles {
				t.Fatalf("%v: %d containers: want %v", coordinates, count, settles)
			}
		}
	}
}

// Fixed placements can cover the whole request, which leaves the portfolio no free item.
func TestARequestWithNoFreeItemStillGetsItsStarts(t *testing.T) {
	_, containers := lattices(t, 100, 100, 100, 1, 500, 300, 200, 0)
	for _, profile := range []config.SolverProfile{config.Fast, config.Balanced} {
		run := boundedRun(t, nil, containers, config.Default(profile))
		listed := run.Starts[len(run.Starts)-1].ID
		if !strings.HasPrefix(listed, "homogeneous_blocks:") {
			t.Fatalf("%v: last start %s", profile, listed)
		}
	}
}
