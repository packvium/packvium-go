// Objectives: seven ways to be "best", and the loads where they disagree.
//
// Run it from packvium-go/:
//
//	go run ./examples/objectives
//
// Every solve returns the arrangement that scores best -- but "best" is a choice, and it is
// the one setting most likely to make the library look wrong when it is merely answering a
// different question than you meant to ask. This example builds loads where two objectives
// genuinely pick different containers, so the difference is visible rather than asserted.
//
// The score is always a lexicographic vector of exact integers, never a float, and its first
// key is unpacked_count: no objective will leave an item behind to save money. The one
// exception is `maximum_volume`, which ranks the unpacked share of the volume first. Ratios
// are parts per million.
package main

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/packvium/packvium-go/algorithm"
	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/packer"
	"github.com/packvium/packvium-go/result"
	"github.com/packvium/packvium-go/units"
)

var widgets = []*domain.Item{item("widget", "500 g", 8, nil)}

func main() {
	snug := container("snug", "300", 500, nil, nil)
	roomy := container("roomy", "400", 150, nil, nil)
	both := []*domain.Container{snug, roomy}

	fmt.Println("default          ", describe(solve(options(""), widgets, both)))
	fmt.Println("lowest_cost      ", describe(solve(options("lowest_cost"), widgets, both)))
	fmt.Println("shipping_cost    ", describe(solve(byWeight("shipping_cost"), widgets, both)))

	dearPerGram := container("snug", "300", 0, rateTable([]int64{6_000, 20_000}, []int64{2_400, 3_100}), nil)
	cheapPerGram := container("roomy", "400", 0, rateTable([]int64{6_000, 20_000}, []int64{900, 1_500}), nil)
	fmt.Println("landed_cost      ", describe(solve(byWeight("lowest_landed_cost"), widgets, []*domain.Container{dearPerGram, cheapPerGram})))

	tooNarrow := container("roomy", "400", 0, rateTable([]int64{2_000}, []int64{900}), nil)
	if _, err := pack(byWeight("lowest_landed_cost"), widgets, []*domain.Container{tooNarrow}); err != nil {
		fmt.Println("landed_cost*     ", "refused:", err)
	}

	// A price means nothing without its currency, so a rate card may say which one it is in,
	// and the request must then say the same: the result echoes it as currency. The engine
	// never converts and never ranks by it -- it refuses a card priced in another currency
	// rather than add euros to dollars.
	inEuros := container("roomy", "400", 0, rateTable([]int64{6_000, 20_000}, []int64{900, 1_500}).WithCurrency("EUR"), nil)
	quoted := solveIn(byWeight("lowest_landed_cost"), widgets, []*domain.Container{inEuros}, "EUR")
	fmt.Println("landed_cost EUR  ", quoted.Score[1], *quoted.Currency)
	var refusal *domain.InvalidRequestError
	if _, err := packIn(byWeight("lowest_landed_cost"), widgets, []*domain.Container{inEuros}, "USD"); errors.As(err, &refusal) {
		fmt.Println("landed_cost USD  ", "refused:", refusal.Reason, refusal.Field)
	}

	fmt.Println("open_dimension   ", describe(solve(options("open_dimension_height"), widgets, both)))

	one := int64(1)
	tiny := []*domain.Container{container("tiny", "", 0, nil, &one)}
	gold, gravel := int64(90_000), int64(10)
	mixed := []*domain.Item{item("gold", "500 g", 2, &gold), item("gravel", "500 g", 2, &gravel)}
	outcome := solve(options("maximum_value"), mixed, tiny)
	var kept, left []string
	for _, packed := range outcome.Containers {
		for _, placement := range packed.Placements() {
			kept = append(kept, placement.Instance().Item().ID())
		}
	}
	for _, unpacked := range outcome.Unpacked {
		left = append(left, unpacked.Instance.Item().ID())
	}
	fmt.Println("maximum_value    ", "packed:", list(kept), "left behind:", list(left))

	// Every objective above states a lower bound on its score: no packing that obeys the
	// request can score below it. Here the bound equals the score, so no packing could leave
	// less value behind. The status stays best_found rather
	// than optimal only because two items were left out; a result short of its bound carries
	// the gap instead (gap_key, absolute_gap, relative_gap).
	bound, _ := outcome.Optimality.Attribute("lower_bound")
	fmt.Println("maximum_value    ", outcome.Optimality.Code(), "bound:", integers(bound.([]interface{})),
		"score:", integers(outcome.Score))

	byVolume()
}

// byVolume shows `maximum_volume`: load the most cubic metres, even at the cost of more items
// left behind. Its first key is the unpacked share of the volume, in parts per million, not
// the unpacked count. The one crate holds either the long case or the three short ones.
// `default` keeps the count of unpacked items lowest and leaves the long case.
// `maximum_volume` keeps the unpacked volume lowest and leaves the three short ones.
func byVolume() {
	loads := []*domain.Item{sized("long", "200", "100", "100", 1), sized("short", "100", "100", "50", 3)}
	one := int64(1)
	oneCrate := []*domain.Container{container("crate", "", 0, nil, &one)}
	for _, objective := range []string{"default", "maximum_volume"} {
		outcome := solve(options(objective), loads, oneCrate)
		var left []string
		for _, unpacked := range outcome.Unpacked {
			left = append(left, unpacked.Instance.Item().ID())
		}
		fmt.Printf("%-17s left behind: %s score: %s\n", objective, list(left), integers(outcome.Score))
	}
}

// integers spells a list of integers in the bracketed, comma-separated notation every
// Packvium language's output shares.
func integers(values interface{}) string {
	var spelled []string
	switch list := values.(type) {
	case []int64:
		for _, value := range list {
			spelled = append(spelled, fmt.Sprint(value))
		}
	case []interface{}:
		for _, value := range list {
			spelled = append(spelled, fmt.Sprint(value))
		}
	}
	return "[" + strings.Join(spelled, ", ") + "]"
}

// An example must not change answer merely because the host was busy. These solves need a
// fraction of the budget; the generous wall-clock value is only a safety fuse, so a loaded
// machine cannot cut the multi-start portfolio short and let a different start win.
const safetyFuseMS = 60_000

func options(objective string) config.Options {
	options := config.Default(config.Balanced)
	options.TimeLimitMS = safetyFuseMS
	if objective != "" {
		options.Objective = objective
	}
	return options
}

// byWeight prices billed weight at 5000 cm^3 per kg, the divisor both cost objectives need.
func byWeight(objective string) config.Options {
	options := options(objective)
	divisor := int64(5000)
	options.DimensionalWeightDivisor = &divisor
	options.DimensionalWeightLengthUnit, options.DimensionalWeightWeightUnit = "cm", "kg"
	return options
}

func pack(options config.Options, items []*domain.Item, containers []*domain.Container) (*result.PackingResult, error) {
	cfg, err := config.New(options)
	check(err)
	return packer.New(cfg, algorithm.NoExtensions()).Pack(items, containers)
}

// packIn is pack for a request declaring its currency.
func packIn(options config.Options, items []*domain.Item, containers []*domain.Container, currency string) (*result.PackingResult, error) {
	cfg, err := config.New(options)
	check(err)
	return packer.New(cfg, algorithm.NoExtensions()).PackWithCurrency(items, containers, nil, &currency)
}

func solveIn(options config.Options, items []*domain.Item, containers []*domain.Container, currency string) *result.PackingResult {
	outcome, err := packIn(options, items, containers, currency)
	check(err)
	return outcome
}

func solve(options config.Options, items []*domain.Item, containers []*domain.Container) *result.PackingResult {
	outcome, err := pack(options, items, containers)
	check(err)
	return outcome
}

// describe prints the chosen container, and the score in Python's tuple notation, which
// every Packvium language's output shares.
func describe(outcome *result.PackingResult) string {
	chosen := "none"
	if len(outcome.Containers) > 0 {
		chosen = outcome.Containers[0].Container().ID()
	}
	score := make([]string, len(outcome.Score))
	for index, component := range outcome.Score {
		score[index] = fmt.Sprint(component)
	}
	return fmt.Sprintf("('%s', (%s))", chosen, strings.Join(score, ", "))
}

func list(values []string) string {
	sort.Strings(values)
	quoted := make([]string, len(values))
	for index, value := range values {
		quoted[index] = "'" + value + "'"
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func item(id, weight string, quantity int64, value *int64) *domain.Item {
	size, err := domain.DimensionsOf("100", "100", "100", "mm")
	check(err)
	spec := domain.NewItemSpec(id, size)
	spec.Weight, spec.Quantity, spec.Value = parseWeight(weight), quantity, value
	created, err := domain.NewItem(spec)
	check(err)
	return created
}

// sized is a 1 kg item of the given size, for loads where shape rather than value decides.
func sized(id, length, width, height string, quantity int64) *domain.Item {
	size, err := domain.DimensionsOf(length, width, height, "mm")
	check(err)
	spec := domain.NewItemSpec(id, size)
	spec.Weight, spec.Quantity = parseWeight("1 kg"), quantity
	created, err := domain.NewItem(spec)
	check(err)
	return created
}

// container is a cube of side edge mm, or the 200 x 100 x 100 "tiny" box when edge is empty.
func container(id, edge string, cost int64, rates *domain.RateTable, quantity *int64) *domain.Container {
	length, width, height := edge, edge, edge
	if edge == "" {
		length, width, height = "200", "100", "100"
	}
	size, err := domain.DimensionsOf(length, width, height, "mm")
	check(err)
	payload := parseWeight("20 kg")
	created, err := domain.NewContainer(domain.ContainerSpec{
		ID: id, InnerDimensions: size, MaxPayload: &payload, CostMinor: cost, RateTable: rates, Quantity: quantity,
	})
	check(err)
	return created
}

func rateTable(brackets, prices []int64) *domain.RateTable {
	table, err := domain.NewRateTable(brackets, prices, 0, 0)
	check(err)
	return table
}

func parseWeight(text string) units.Weight {
	value, err := units.ParseWeight(units.TextQuantity(text), "g", units.Nearest)
	check(err)
	return value
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
