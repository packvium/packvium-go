package algorithm

import (
	"reflect"
	"testing"

	"github.com/packvium/packvium-go/domain"
)

func requestInstances(t *testing.T, items []*domain.Item, containers []*domain.Container) []domain.ItemInstance {
	t.Helper()
	request, err := domain.NewPackingRequest(items, containers)
	if err != nil {
		t.Fatal(err)
	}
	return request.Instances()
}

// lowest_cost reads the same five numbers in its own order; maximum_value,
// open_dimension_height and maximum_volume add their own term to four of them; the billed
// objectives get none.
func TestTheRequestBoundIsStatedOnlyForTheCoveredObjectives(t *testing.T) {
	items := []*domain.Item{testItem(t, "A", false)}
	_, tall := testContainers(t)
	containers := []*domain.Container{tall}
	instances := requestInstances(t, items, containers)
	vector := ComputeObjectiveBounds(instances, containers)
	if got := ObjectiveBoundFor(instances, containers, "default"); !reflect.DeepEqual(got, vector) {
		t.Fatalf("default %v, want %v", got, vector)
	}
	want := []int64{vector[0], vector[2], vector[1], vector[3], vector[4]}
	if got := ObjectiveBoundFor(instances, containers, "lowest_cost"); !reflect.DeepEqual(got, want) {
		t.Fatalf("lowest_cost %v, want %v", got, want)
	}
	for objective, term := range map[string]int{"maximum_value": 1, "open_dimension_height": 1, "maximum_volume": 0} {
		got := ObjectiveBoundFor(instances, containers, objective)
		if len(got) != 5 {
			t.Fatalf("%s states %v", objective, got)
		}
		rest := append(append([]int64(nil), got[:term]...), got[term+1:]...)
		if !reflect.DeepEqual(rest, vector[:4]) {
			t.Errorf("%s states %v around its own term, want %v", objective, got, vector[:4])
		}
	}
	for _, objective := range []string{"shipping_cost", "lowest_landed_cost"} {
		if got := ObjectiveBoundFor(instances, containers, objective); got != nil {
			t.Errorf("%s states %v", objective, got)
		}
	}
}

// A box cut to measure has no declared size until it is cut.
func TestAMadeToMeasureContainerGetsNoBound(t *testing.T) {
	machine, err := domain.NewMadeToMeasure([3]int64{mm(60), mm(60), mm(60)}, [3]int64{mm(25), mm(25), mm(25)}, 0, 0,
		[3]int64{})
	if err != nil {
		t.Fatal(err)
	}
	container, err := domain.NewContainer(domain.ContainerSpec{ID: "m",
		InnerDimensions: domain.MustDimensions(mm(1510), mm(1510), mm(1510)), MadeToMeasure: machine})
	if err != nil {
		t.Fatal(err)
	}
	items := []*domain.Item{testItem(t, "A", false)}
	containers := []*domain.Container{container}
	if got := ObjectiveBoundFor(requestInstances(t, items, containers), containers, "default"); got != nil {
		t.Fatalf("states %v", got)
	}
}

// A request past a declared ceiling withholds the bound and nothing else: no panic reaches
// the pack.
func TestABoundPastTheCeilingIsWithheldNotRaised(t *testing.T) {
	spec := domain.NewItemSpec("heavy", domain.MustDimensions(mm(10), mm(10), mm(10)))
	spec.Weight, spec.Quantity = grams(1), 2
	item, err := domain.NewItem(spec)
	if err != nil {
		t.Fatal(err)
	}
	// One item per container: two open, and their cost is past the portable result ceiling.
	quantity, slots := int64(2), int64(1)
	container, err := domain.NewContainer(domain.ContainerSpec{ID: "c",
		InnerDimensions: domain.MustDimensions(mm(100), mm(100), mm(100)), Quantity: &quantity, MaxItems: &slots,
		CostMinor: 9007199254740991})
	if err != nil {
		t.Fatal(err)
	}
	containers := []*domain.Container{container}
	instances := requestInstances(t, []*domain.Item{item}, containers)
	if got := ObjectiveBoundFor(instances, containers, "lowest_cost"); got != nil {
		t.Fatalf("states %v", got)
	}
}

func TestTheStatementRunsThroughTheFirstMissedPosition(t *testing.T) {
	bound := []int64{0, 1, 0, 783555, 216445}
	cases := []struct {
		score []int64
		want  *BoundStatement
	}{
		{[]int64{0, 1, 0, 783555, 466666},
			&BoundStatement{bound, &BoundGap{Key: 4, AbsoluteGap: 250221, Bound: 216445}}},
		{[]int64{0, 2, 0, 0, 0}, &BoundStatement{[]int64{0, 1}, &BoundGap{Key: 1, AbsoluteGap: 1, Bound: 1}}},
		{[]int64{1, 1, 0, 0, 0}, &BoundStatement{[]int64{0}, &BoundGap{Key: 0, AbsoluteGap: 1, Bound: 0}}},
		// The attained case carries no gap at all rather than a zero one.
		{append([]int64(nil), bound...), &BoundStatement{bound, nil}},
		// A score below its bound refutes the bound: nothing is stated.
		{[]int64{0, 0, 5, 5, 5}, nil},
		// A gap past the portable ceiling cannot be carried exactly.
		{[]int64{9007199254740992, 1, 0, 0, 0}, nil},
	}
	for _, c := range cases {
		if got := StatementOf(c.score, bound); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: %+v, want %+v", c.score, got, c.want)
		}
	}
}

func TestLegacyBoundLimitsCannotChangeSolverResults(t *testing.T) {
	items := []*domain.Item{testItem(t, "A", false)}
	_, tall := testContainers(t)
	containers := []*domain.Container{tall}
	instances := requestInstances(t, items, containers)
	want := ObjectiveBoundFor(instances, containers, "default")
	if want == nil {
		t.Fatal("the request must have a bound")
	}

	sum, value := MaxBoundSum.String(), MaxBoundValue.Int64()
	defer func() {
		MaxBoundSum.SetString(sum, 10)
		MaxBoundValue.SetInt64(value)
	}()
	MaxBoundSum.SetInt64(0)
	MaxBoundValue.SetInt64(0)

	if got := ObjectiveBoundFor(instances, containers, "default"); !reflect.DeepEqual(got, want) {
		t.Errorf("bound = %v, want %v", got, want)
	}
	if got := StatementOf([]int64{2}, []int64{1}); got == nil || got.Gap == nil || got.Gap.AbsoluteGap != 1 {
		t.Errorf("statement = %+v, want an absolute gap of 1", got)
	}
}
