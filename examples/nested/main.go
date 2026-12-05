// Nested packing: cartons into a pallet, in one call.
//
// Run it from packvium-go/:
//
//	go run ./examples/nested
//
// Real fulfilment is rarely one level. Units go into cartons, cartons go onto a pallet, and
// sometimes pallets go into a trailer. nested.Pack runs those levels in order and feeds
// each level's packed containers into the next level as items -- a carton that came out of
// level one arrives at level two as a box with its own outer dimensions and its total
// packed weight.
//
// The levels stay independent on purpose. Level two does not reach back and repack level
// one to get a better pallet, because that would make the carton contents depend on the
// pallet, and a carton you already taped shut cannot be repacked. To explore that
// trade-off, nested.PackWithBeam(items, levels, 3) carries the three best carton sets up a
// level and keeps the one whose pallet scores best.
package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/nested"
	"github.com/packvium/packvium-go/units"
)

func main() {
	items := []*domain.Item{
		item("mug", dims("120", "120", "100"), "400 g", 24),
		item("plate", dims("260", "260", "20"), "600 g", 16),
	}
	fast := config.Default(config.Fast)
	fast.TimeLimitMS = 60_000
	cartonConfig, err := config.New(fast)
	check(err)
	small, large := dims("310", "310", "310"), dims("412", "412", "412")
	levels := []nested.Level{
		{Name: "carton", Config: cartonConfig, Containers: []*domain.Container{
			container(domain.ContainerSpec{ID: "box-s", InnerDimensions: dims("300", "300", "300"), OuterDimensions: &small,
				TareWeight: weight("300 g"), MaxPayload: payload("15 kg"), CostMinor: 120}),
			container(domain.ContainerSpec{ID: "box-l", InnerDimensions: dims("400", "400", "400"), OuterDimensions: &large,
				TareWeight: weight("500 g"), MaxPayload: payload("25 kg"), CostMinor: 180}),
		}},
		{Name: "pallet", Containers: []*domain.Container{
			container(domain.ContainerSpec{ID: "euro", InnerDimensions: dims("1200", "800", "1400"),
				TareWeight: weight("25 kg"), MaxPayload: payload("700 kg"), CostMinor: 1500}),
		}},
	}

	outcome, err := nested.Pack(items, levels)
	check(err)
	for index, packedLevel := range outcome.Levels {
		fmt.Printf("== %s ==\n", levels[index].Name)
		fmt.Printf("   status: %s\n", packedLevel.Status)
		fmt.Printf("   containers used: %d\n", len(packedLevel.Containers))
		for _, packed := range packedLevel.Containers {
			fmt.Printf("     %-8s holding %d item(s)\n", packed.Container().ID(), len(packed.Placements()))
		}
		if len(packedLevel.Unpacked) > 0 {
			fmt.Printf("   left over: %d\n", len(packedLevel.Unpacked))
		}
		fmt.Println()
	}
	cartons := len(outcome.Levels[0].Containers)
	pallets := len(outcome.Levels[len(outcome.Levels)-1].Containers)
	fmt.Printf("%d carton(s) travelling on %d pallet(s)\n", cartons, pallets)

	// The run above is greedy: level one keeps its own best carton set and level two packs
	// whatever it was handed. A beam width of K carries the K best carton sets up instead,
	// and the pallet's score -- the outermost level's -- picks the winner. A width of 1 is
	// the greedy chain, answer for answer.
	fmt.Println()
	for _, width := range []int{1, 3} {
		chain, err := nested.PackWithBeam(items, levels, width)
		check(err)
		cartonLevel, palletLevel := chain.Levels[0], chain.Levels[1]
		used := make([]string, len(cartonLevel.Containers))
		for index, packed := range cartonLevel.Containers {
			used[index] = packed.Container().ID()
		}
		fmt.Printf("level_beam_width=%d: cartons %s (cost %d), pallet unused volume %d ppm\n",
			width, strings.Join(used, ", "), cartonLevel.Score[2], palletLevel.Score[3])
	}
	// Under a width of 3 the carton level is dearer on its own -- two large boxes instead of
	// a large and a small one -- and it wins anyway, because the pallet built from those
	// cartons wastes less space. That is the trade the greedy chain cannot see.
}

func item(id string, size domain.Dimensions, mass string, quantity int64) *domain.Item {
	spec := domain.NewItemSpec(id, size)
	spec.Weight, spec.Quantity = weight(mass), quantity
	created, err := domain.NewItem(spec)
	check(err)
	return created
}

func container(spec domain.ContainerSpec) *domain.Container {
	created, err := domain.NewContainer(spec)
	check(err)
	return created
}

func dims(length, width, height string) domain.Dimensions {
	value, err := domain.DimensionsOf(length, width, height, "mm")
	check(err)
	return value
}

func weight(text string) units.Weight {
	value, err := units.ParseWeight(units.TextQuantity(text), "g", units.Nearest)
	check(err)
	return value
}

func payload(text string) *units.Weight {
	value := weight(text)
	return &value
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
