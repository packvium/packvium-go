package packer

import (
	"reflect"
	"testing"

	"github.com/packvium/packvium-go/algorithm"
	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/result"
)

// Eight cubes fill the box exactly: the score attains every position of the bound, so the
// result is proven optimal and states the whole bound with no gap.
func TestAResultThatAttainsItsBoundIsOptimal(t *testing.T) {
	packed, err := New(configOf(t, config.Default(config.Balanced)), nil).
		Pack([]*domain.Item{cube(t, "cube", 50, 8)}, []*domain.Container{box(t, "carton", 100)})
	if err != nil {
		t.Fatal(err)
	}
	bound, _ := packed.Optimality.Attribute("lower_bound")
	if packed.Status != result.Optimal || packed.Optimality.Code() != "proven_optimal" ||
		!reflect.DeepEqual(bound, []interface{}{int64(0), int64(1), int64(0), int64(0), int64(1000000)}) {
		t.Fatalf("%s %s %v", packed.Status, packed.Optimality.Code(), bound)
	}
	if _, gap := packed.Optimality.Attribute("gap_key"); gap {
		t.Fatal("an attained bound states a gap")
	}
}

// A custom solution scorer ranks by positions the bound knows nothing about.
func TestACustomSolutionScorerGetsNoBound(t *testing.T) {
	cfg := configOf(t, config.Default(config.Balanced))
	packed, err := NewWith(cfg, nil, algorithm.ResolveObjective(cfg.Objective(), cfg), nil).
		Pack([]*domain.Item{cube(t, "cube", 50, 8)}, []*domain.Container{box(t, "carton", 100)})
	if err != nil {
		t.Fatal(err)
	}
	if _, stated := packed.Optimality.Attribute("lower_bound"); stated || packed.Status != result.Feasible {
		t.Fatalf("%s %v", packed.Status, packed.Optimality.ToMap())
	}
}

// A request whose instance volume passes the declared ceiling is answered without a bound,
// under the profiles whose search once computed one too.
func TestARequestPastTheCeilingIsAnsweredWithoutABound(t *testing.T) {
	first := domain.NewItemSpec("a", domain.MustDimensions(1_000_000_000_000_000, 1, 600_000_000_000_000))
	second := domain.NewItemSpec("c", domain.MustDimensions(1_000_000_000_000_000, 1, 600_000_000_000_001))
	var items []*domain.Item
	for _, spec := range []domain.ItemSpec{first, second} {
		item, err := domain.NewItem(spec)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	container, err := domain.NewContainer(domain.ContainerSpec{ID: "b",
		InnerDimensions: domain.MustDimensions(1_000_000_000_000_000, 1, 1_000_000_000_000_000)})
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []config.SolverProfile{config.Quality, config.ExactSmall} {
		packed, err := New(configOf(t, config.Default(profile)), nil).Pack(items, []*domain.Container{container})
		if err != nil {
			t.Fatalf("%s: %v", profile, err)
		}
		if _, stated := packed.Optimality.Attribute("lower_bound"); stated {
			t.Fatalf("%s states %v", profile, packed.Optimality.ToMap())
		}
	}
}
