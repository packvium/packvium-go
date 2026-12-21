package algorithm

import (
	"math"
	"math/big"
	"reflect"
	"testing"

	"github.com/packvium/packvium-go/config"
)

func stoppedClock() int64 { return 0 }

func TestAShareIsItsWeightOfWhatIsLeftExactly(t *testing.T) {
	cases := []struct{ remaining, weight, total, want int64 }{
		{10_000_000_000, 3, 7, 30_000_000_000 / 7},
		{10_000_000_000, 7, 7, 10_000_000_000},
		{10_000_000_000, 1, 1_000_000, MinimumSliceNS},
		{1_000, 1, 4, 1_000},
		{0, 1, 4, 0},
		{-5, 1, 4, -5},
	}
	for _, entry := range cases {
		share := newDeadline(entry.remaining, stoppedClock, nil, nil).Share(entry.weight, entry.total)
		if got := share.RemainingNS(); got != entry.want {
			t.Errorf("%d x %d / %d: got %d, want %d", entry.remaining, entry.weight, entry.total, got, entry.want)
		}
	}
	// remaining x weight passes 64 bits; the share does not.
	want := new(big.Int).Mul(big.NewInt(math.MaxInt64), big.NewInt(3))
	want.Quo(want, big.NewInt(4))
	if got := newDeadline(math.MaxInt64, stoppedClock, nil, nil).Share(3, 4).RemainingNS(); got != want.Int64() {
		t.Errorf("3/4 of the int64 range: got %d, want %s", got, want)
	}
}

func TestNeighbourhoodsWeighOneStartBetweenThem(t *testing.T) {
	named := func(names ...string) []start {
		starts := make([]start, len(names))
		for index, name := range names {
			starts[index] = start{orderName: name}
		}
		return starts
	}
	if got := sliceWeights(named("volume", "weight")); !reflect.DeepEqual(got, []int64{1, 1}) {
		t.Errorf("without neighbourhoods: %v", got)
	}
	got := sliceWeights(named("volume", neighbourhoodPrefix+"a", neighbourhoodPrefix+"b", neighbourhoodPrefix+"c", bestBeam))
	if !reflect.DeepEqual(got, []int64{3, 1, 1, 1, 3}) {
		t.Errorf("with three neighbourhoods: %v", got)
	}
	if sums := suffixSums(got); !reflect.DeepEqual(sums, []int64{9, 6, 5, 4, 3, 0}) {
		t.Errorf("suffix sums: %v", sums)
	}
}

func TestThePlanBeamTriesEveryContainerTypeForEveryPlanItKeeps(t *testing.T) {
	options := config.Default(config.Balanced)
	options.ContainerPlanBeamWidth, options.ContainerPlanNodeLimit = 4, 5
	cfg, err := config.New(options)
	if err != nil {
		t.Fatal(err)
	}
	if got := planNodeLimit(cfg, 3); got != 12 {
		t.Errorf("width 4 over 3 types: %d", got)
	}
	options.ContainerPlanNodeLimit = 100
	if cfg, err = config.New(options); err != nil {
		t.Fatal(err)
	}
	if got := planNodeLimit(cfg, 3); got != 100 {
		t.Errorf("a node limit above width x types: %d", got)
	}
	options.ContainerPlanBeamWidth = math.MaxInt64 / 2
	if cfg, err = config.New(options); err != nil {
		t.Fatal(err)
	}
	if got := planNodeLimit(cfg, 3); got != math.MaxInt64 {
		t.Errorf("a product past int64 saturates: %d", got)
	}
}

func TestTheBlockStartRunsOnAllTheTimeLeft(t *testing.T) {
	// The lattice alone is often the whole answer, and its even share of a 20 s
	// limit is about a second, which a loaded host does not give it.
	if !runsUnsliced(start{solver: NewHomogeneousBlockSolver(nil)}) {
		t.Error("the block start should run on all the time left")
	}
	if runsUnsliced(start{solver: NewExtremePointSolver(nil, nil)}) {
		t.Error("an extreme-point start keeps its share")
	}
}
