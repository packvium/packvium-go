package packer

import (
	"runtime"
	"testing"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/units"
)

// and on a request built from objects: the JSON rules' refusals, with the JSON
// path's reason and field, and the units ceiling checked before any item is expanded.

const billedDetail = "must bill at most 9223372036854775807 weight ticks in all across the containers the items can open"

func billedConfig(t *testing.T, objective string, limit *int64) *config.PackingConfig {
	t.Helper()
	options := config.Default(config.Fast)
	divisor := int64(1)
	options.Objective = objective
	options.DimensionalWeightDivisor = &divisor
	options.DimensionalWeightLengthUnit = "mm"
	options.DimensionalWeightWeightUnit = "lb"
	options.MaxContainers = limit
	return configOf(t, options)
}

func stockBox(t *testing.T, id string, sideMM int64, stock *int64) *domain.Container {
	t.Helper()
	side := sideMM * units.TicksPerMM
	container, err := domain.NewContainer(domain.ContainerSpec{ID: id, InnerDimensions: domain.MustDimensions(side, side, side), Quantity: stock})
	if err != nil {
		t.Fatal(err)
	}
	return container
}

func TestTheObjectPathChargesOnlyAsManyBoxesAsTheLimitOpens(t *testing.T) {
	one, two, three, five := int64(1), int64(2), int64(3), int64(5)
	items := []*domain.Item{cube(t, "cube", 100, 3)}
	for _, limit := range []*int64{&one, &two} {
		if err := checkObjects(billedConfig(t, "shipping_cost", limit), items, []*domain.Container{stockBox(t, "box", 1000, &three)}, nil, nil); err != nil {
			t.Errorf("a limit of %d refused: %v", *limit, err)
		}
	}
	if err := checkObjects(billedConfig(t, "shipping_cost", &one), items, []*domain.Container{stockBox(t, "box", 1000, nil)}, nil, nil); err != nil {
		t.Errorf("unlimited stock under a limit of one refused: %v", err)
	}
	for name, limit := range map[string]*int64{"equal": &three, "above the stock": &five, "none": nil} {
		err := checkObjects(billedConfig(t, "shipping_cost", limit), items, []*domain.Container{stockBox(t, "box", 1000, &three)}, nil, nil)
		refusal, ok := err.(*domain.InvalidRequestError)
		if !ok || refusal.Reason != "above_maximum" || refusal.Field != "/containers" || refusal.Detail != billedDetail {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, order := range [][]*domain.Container{
		{stockBox(t, "big", 1300, &one), stockBox(t, "small", 1000, &three)}, {stockBox(t, "small", 1000, &three), stockBox(t, "big", 1300, &one)}} {
		if err := checkObjects(billedConfig(t, "shipping_cost", &one), items, order, nil, nil); err != nil {
			t.Errorf("one dearest box refused: %v", err)
		}
		if err := checkObjects(billedConfig(t, "shipping_cost", &two), items, order, nil, nil); err == nil {
			t.Error("two boxes admitted")
		}
	}
}

func TestTheObjectPathAdmitsAMillionUnitsAndRefusesOneMoreBeforeExpansion(t *testing.T) {
	containers := []*domain.Container{box(t, "box", 200)}
	cfg := configOf(t, config.Default(config.Fast))
	for _, split := range [][]int64{{999999}, {1000000}, {500000, 500000}, {400000, 400000, 200000}} {
		items := make([]*domain.Item, len(split))
		for index, quantity := range split {
			items[index] = cube(t, "cube-"+string(rune('a'+index)), 100, quantity)
		}
		if err := checkObjects(cfg, items, containers, nil, nil); err != nil {
			t.Errorf("%v refused: %v", split, err)
		}
	}
	for _, split := range [][]int64{{1000001}, {600000, 400001}, {400000, 400000, 200001}} {
		items := make([]*domain.Item, len(split))
		for index, quantity := range split {
			items[index] = cube(t, "cube-"+string(rune('a'+index)), 100, quantity)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := New(cfg, nil).Pack(items, containers)
		runtime.ReadMemStats(&after)
		refusal, ok := err.(*domain.InvalidRequestError)
		if !ok || refusal.Reason != "above_maximum" || refusal.Field != "/items" || refusal.Detail != "must hold at most 1000000 units in all" {
			t.Fatalf("%v: %v", split, err)
		}
		if grown := after.TotalAlloc - before.TotalAlloc; grown > 64<<20 {
			t.Errorf("%v allocated %d bytes, as an expansion would", split, grown)
		}
	}
}
