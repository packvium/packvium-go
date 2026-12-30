package packer

import (
	"math/big"
	"strconv"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/admission"
	"github.com/packvium/packvium-go/internal/canonicaljson"
	"github.com/packvium/packvium-go/internal/ints"
	"github.com/packvium/packvium-go/internal/pointshape"
)

// checkObjects applies the request schema's rules to a request built from objects, in the
// JSON rules' order: currency, configuration, each item, item ids, each container, container
// ids, routed items beside a pallet with an overhang limit, the total weight, the total money,
// fixed placements. The constructors already refuse most of the same values but cannot know where
// in a request they will sit; this names the reason and the RFC 6901 field the JSON path
// would. Only rules the JSON path also applies are checked, so a decoded request, which passed
// them already, is never refused here. Unordered sets (accepted stacking groups, tag limits)
// are walked in code point order. O(size of the request).
func checkObjects(cfg *config.PackingConfig, items []*domain.Item, containers []*domain.Container,
	fixed []domain.FixedPlacement, currency *string) error {
	if currency != nil {
		if err := admission.CurrencyCode(*currency, "/currency"); err != nil {
			return err
		}
	}
	if err := checkConfiguration(cfg); err != nil {
		return err
	}
	for index, item := range items {
		if err := checkItem(item, domain.Pointer("items", strconv.Itoa(index))); err != nil {
			return err
		}
	}
	if err := requireUniqueIDs(requestItemIDs(items), "items"); err != nil {
		return err
	}
	for index, container := range containers {
		if err := checkContainer(container, domain.Pointer("containers", strconv.Itoa(index)), currency); err != nil {
			return err
		}
	}
	if err := requireUniqueIDs(requestContainerIDs(containers), "containers"); err != nil {
		return err
	}
	if err := checkRoutesBesidePallets(items, containers); err != nil {
		return err
	}
	if err := checkTotalWeight(items, containers); err != nil {
		return err
	}
	if err := checkTotalMoney(items, containers); err != nil {
		return err
	}
	quantities := make([]int64, len(items))
	for index, item := range items {
		quantities[index] = item.Quantity()
	}
	if err := admission.TotalItemUnits(quantities); err != nil {
		return err
	}
	if err := checkTotalBilledWeight(cfg, items, containers); err != nil {
		return err
	}
	hulls := map[string]bool{}
	for _, item := range items {
		if item.ShapeType() == domain.ConvexHull {
			hulls[item.ID()] = true
		}
	}
	for index, placement := range fixed {
		if err := checkFixedPlacement(placement, index, hulls); err != nil {
			return err
		}
	}
	return nil
}

// configurationIntegers are the configuration's integer fields in the JSON rules' order.
func configurationIntegers(cfg *config.PackingConfig) []boundedInteger {
	optional := func(value *int64, name string, minimum int64) boundedInteger {
		return boundedInteger{value, name, minimum}
	}
	value := func(number int64) *int64 { return &number }
	return []boundedInteger{
		optional(value(cfg.TimeLimitMS()), "time_limit_ms", 1), optional(value(cfg.TopK()), "alternatives", 1),
		optional(cfg.MaxContainers(), "max_containers", 1), optional(value(cfg.ExactItemLimit()), "exact_item_limit", 1),
		optional(value(cfg.MultiStartOrders()), "multi_start_orders", 1),
		optional(value(cfg.MaxCandidatesPerItem()), "max_candidates_per_item", 1),
		optional(value(cfg.MaxCandidatePoints()), "max_candidate_points", 16),
		optional(value(cfg.ContainerPlanBeamWidth()), "container_plan_beam_width", 1),
		optional(value(cfg.ContainerPlanNodeLimit()), "container_plan_node_limit", 1),
		optional(cfg.DimensionalWeightDivisor(), "dimensional_weight_divisor", 1),
		optional(value(cfg.Seed()), "seed", -canonicaljson.MaxExactMagnitude),
	}
}

type boundedInteger struct {
	value   *int64
	name    string
	minimum int64
}

func checkConfiguration(cfg *config.PackingConfig) error {
	// The objective is not checked here: an unknown one keeps its own error on this path,
	// raised when the objective is resolved.
	where := "/configuration"
	if err := checkIntegers(configurationIntegers(cfg), where); err != nil {
		return err
	}
	if err := admission.Length(big.NewInt(cfg.Clearance().Ticks()), where+"/clearance"); err != nil {
		return err
	}
	if err := ratio(cfg.MinimumSupportRatio(), where+"/minimum_support_ratio"); err != nil {
		return err
	}
	budget := cfg.EffortBudget()
	if budget == nil {
		return nil
	}
	return checkIntegers([]boundedInteger{
		{budget.MaxCandidatesEvaluated, "max_candidates_evaluated", 1},
		{budget.MaxPlacementAttempts, "max_placement_attempts", 1},
		{budget.MaxSearchNodes, "max_search_nodes", 1}, {budget.MaxRestarts, "max_restarts", 1},
	}, where+"/effort_budget")
}

func checkIntegers(fields []boundedInteger, where string) error {
	for _, field := range fields {
		if field.value == nil {
			continue
		}
		if err := integer(*field.value, where+domain.Pointer(field.name), field.minimum); err != nil {
			return err
		}
	}
	return nil
}

func checkItem(item *domain.Item, where string) error {
	if err := integer(item.Quantity(), where+"/quantity", 1); err != nil {
		return err
	}
	if err := admission.Box(domain.Triple(item.Dimensions()), where+"/dimensions"); err != nil {
		return err
	}
	if nesting := item.NestingHeight(); nesting != nil {
		if err := admission.Length(big.NewInt(nesting.Ticks()), where+"/nesting_height"); err != nil {
			return err
		}
	}
	// A weight is an int64 of ticks, so it can never pass its own ceiling here.
	if err := checkIntegers([]boundedInteger{
		{item.MaxStackedItems(), "max_stacked_items", 1},
		{item.StopIndex(), "stop_index", 0}, {item.Value(), "value", 0},
		{item.MaxCompressionPressureKPA(), "max_compression_pressure_kpa", 0},
	}, where); err != nil {
		return err
	}
	if err := ratio(item.MinimumSupportRatio(), where+"/minimum_support_ratio"); err != nil {
		return err
	}
	if group := item.StackingGroup(); group != nil {
		if err := stackingGroupName(*group, where+"/stacking_group"); err != nil {
			return err
		}
	}
	for index, name := range item.AcceptsStackingGroups().Sorted() {
		if err := stackingGroupName(name, where+domain.Pointer("accepts_stacking_groups", strconv.Itoa(index))); err != nil {
			return err
		}
	}
	return nil
}

// checkRoutesBesidePallets refuses a routed item beside a pallet that allows overhang: the
// JSON path refuses it as an unsupported combination, this one at the first routed item.
func checkRoutesBesidePallets(items []*domain.Item, containers []*domain.Container) error {
	pallets := false
	for _, container := range containers {
		pallets = pallets || container.PalletOverhangLimit() != nil
	}
	if !pallets {
		return nil
	}
	for index, item := range items {
		if item.StopIndex() != nil {
			return domain.NewInvalidRequestError("not_allowed", domain.Pointer("items", strconv.Itoa(index), "stop_index"),
				"cannot be combined with pallet_overhang_limit")
		}
	}
	return nil
}

func checkContainer(container *domain.Container, where string, currency *string) error {
	if err := checkIntegers([]boundedInteger{{container.Quantity(), "quantity", 1}}, where); err != nil {
		return err
	}
	if err := admission.Box(domain.Triple(container.InnerDimensions()), where+"/inner_dimensions"); err != nil {
		return err
	}
	if outer := container.OuterDimensions(); outer != nil {
		if err := admission.Box(domain.Triple(*outer), where+"/outer_dimensions"); err != nil {
			return err
		}
	}
	cost := container.CostMinor()
	if err := checkIntegers([]boundedInteger{
		{container.MaxItems(), "max_items", 1}, {&cost, "cost_minor", 0},
	}, where); err != nil {
		return err
	}
	if err := ratio(container.VoidFillReserveRatio(), where+"/void_fill_reserve_ratio"); err != nil {
		return err
	}
	for _, tag := range container.TagLimitNames() {
		limit, _ := container.TagLimit(tag)
		if err := integer(limit, where+domain.Pointer("tag_limits", tag), 1); err != nil {
			return err
		}
	}
	if table := container.RateTable(); table != nil {
		if err := checkRateTable(table, where+"/rate_table", currency); err != nil {
			return err
		}
	}
	if container.IsFlatBag() {
		if err := checkFlatBag(container, where); err != nil {
			return err
		}
	}
	if machine := container.MadeToMeasure(); machine != nil {
		if err := checkMadeToMeasure(container, machine, where); err != nil {
			return err
		}
	}
	return checkPalletOverhang(container, where)
}

// checkPalletOverhang holds both overhang axes to the length ceiling and the widened frame to
// the box ceiling. O(1).
func checkPalletOverhang(container *domain.Container, where string) error {
	limit := container.PalletOverhangLimit()
	if limit == nil {
		return nil
	}
	field := where + "/pallet_overhang_limit"
	overhangX, overhangY := big.NewInt(limit.Length().Ticks()), big.NewInt(limit.Width().Ticks())
	if err := admission.Length(overhangX, field+"/length"); err != nil {
		return err
	}
	if err := admission.Length(overhangY, field+"/width"); err != nil {
		return err
	}
	inner := domain.Triple(container.InnerDimensions())
	return admission.PalletFrame([3]*big.Int{big.NewInt(inner[0]), big.NewInt(inner[1]), big.NewInt(inner[2])},
		overhangX, overhangY, field)
}

func checkRateTable(table *domain.RateTable, where string, currency *string) error {
	for _, list := range []struct {
		name    string
		values  []int64
		minimum int64
	}{{"weight_brackets_g", table.WeightBracketsG(), 1}, {"prices_minor", table.PricesMinor(), 0}} {
		for index, value := range list.values {
			if err := integer(value, where+domain.Pointer(list.name, strconv.Itoa(index)), list.minimum); err != nil {
				return err
			}
		}
	}
	minimum, fuel := table.MinimumChargeMinor(), table.FuelSurchargePermille()
	if err := checkIntegers([]boundedInteger{{&minimum, "minimum_charge_minor", 0}, {&fuel, "fuel_surcharge_permille", 0}},
		where); err != nil {
		return err
	}
	if code := table.Currency(); code != nil {
		if err := admission.RateTableCurrency(*code, where+"/currency", currency); err != nil {
			return err
		}
	}
	return admission.TopBracketLanded(table.PricesMinor(), minimum, fuel, where)
}

// checkFlatBag names the first field a bag cannot carry, in the JSON rules' order. The
// constructor refuses all but the made-to-measure machine already, without a field.
func checkFlatBag(container *domain.Container, where string) error {
	if kind := container.DeformableBoundary(); kind != domain.FlatBag && kind != domain.GussetedBag {
		return domain.NewInvalidRequestError("not_allowed", where+"/deformable_boundary/kind",
			"must be one of "+canonicaljson.Spelling([]interface{}{domain.FlatBag, domain.GussetedBag}))
	}
	beside := []struct {
		name    string
		present bool
	}{
		{"obstacles", len(container.Obstacles()) > 0}, {"axles", container.Axles() != nil},
		{"access_directions", len(container.AccessDirections()) > 0},
		{"max_stack_density", container.MaxStackDensity() != nil},
		{"outer_dimensions", container.OuterDimensions() != nil},
		{"void_fill_reserve_ratio", container.VoidFillReserveRatio() > 0},
		{"made_to_measure", container.MadeToMeasure() != nil},
		{"pallet_overhang_limit", container.PalletOverhangLimit() != nil},
	}
	for _, field := range beside {
		if field.present {
			return domain.NewInvalidRequestError("not_allowed", where+domain.Pointer(field.name),
				"cannot be combined with deformable_boundary")
		}
	}
	return nil
}

func checkMadeToMeasure(container *domain.Container, machine *domain.MadeToMeasure, where string) error {
	field := where + "/made_to_measure"
	for _, step := range []struct {
		name  string
		sides [3]int64
	}{{"minimum", machine.Minimum()}, {"increment", machine.Increment()}, {"outer_allowance", machine.OuterAllowance()}} {
		if err := admission.Box(step.sides, field+domain.Pointer(step.name)); err != nil {
			return err
		}
	}
	price := field + "/cost_per_square_metre_minor"
	if err := integer(machine.CostPerSquareMetreMinor(), price, 0); err != nil {
		return err
	}
	if container.OuterDimensions() != nil {
		return domain.NewInvalidRequestError("not_allowed", where+"/outer_dimensions",
			"cannot be combined with made_to_measure")
	}
	largest := domain.BoxCostMinorFor(machine.CostPerSquareMetreMinor(), container.CostMinor(),
		domain.Triple(container.InnerDimensions()))
	if largest.Cmp(big.NewInt(canonicaljson.MaxExactMagnitude)) > 0 {
		return domain.NewInvalidRequestError("invalid_value", price,
			"prices the largest box above "+strconv.FormatInt(canonicaljson.MaxExactMagnitude, 10))
	}
	return nil
}

// checkFixedPlacement holds the fixed-placement shape rules an object can break, in their
// order and with their refusal; whether the set can hold is admitFixedPlacements' to say.
func checkFixedPlacement(placement domain.FixedPlacement, index int, hulls map[string]bool) error {
	where := "fixed_placements[" + strconv.Itoa(index) + "]"
	field := domain.Pointer("fixed_placements", strconv.Itoa(index))
	for _, name := range []struct{ json, value string }{
		{"item_type", placement.ItemID()}, {"container_type", placement.ContainerID()},
	} {
		if name.value == "" {
			return domain.NewFixedPlacementError("malformed", field+"/"+name.json, where+"."+name.json+" is a non-empty string")
		}
	}
	if placement.Rotation().TableIndex() < 0 {
		return domain.NewFixedPlacementError("malformed", field+"/orientation",
			where+".orientation "+pointshape.OrientationRule())
	}
	reason, detail := pointshape.OrientationRefusal(string(placement.Rotation()), hulls[placement.ItemID()],
		where+".orientation")
	if reason != "" {
		if reason == "not_allowed" {
			reason = "malformed"
		}
		return domain.NewFixedPlacementError(reason, field+"/orientation", detail)
	}
	if placement.ContainerInstance() < 1 || placement.ContainerInstance() > canonicaljson.MaxExactMagnitude {
		return domain.NewFixedPlacementError("malformed", field+"/container_instance",
			where+".container_instance counts from 1")
	}
	return checkStatedPlacementID(placement, where, field)
}

// checkStatedPlacementID holds a stated placement_id to the id the placement's result
// placement carries; a coordinate past 2^53 - 1 lies outside every container and is
// admission's to refuse. O(1).
func checkStatedPlacementID(placement domain.FixedPlacement, where, field string) error {
	stated := placement.PlacementID()
	if stated == nil {
		return nil
	}
	position := placement.Position()
	if ints.Max(position.X(), position.Y(), position.Z()) > canonicaljson.MaxExactMagnitude {
		return nil
	}
	if expected := placement.DerivedPlacementID(); *stated != expected {
		return domain.NewFixedPlacementError("invalid_value", field+"/placement_id",
			where+".placement_id must be "+canonicaljson.Spelling(expected))
	}
	return nil
}

// checkTotalWeight holds the items' weight times their quantities, plus the heaviest tare,
// to the weight ceiling. O(items + containers).
func checkTotalWeight(items []*domain.Item, containers []*domain.Container) error {
	total := new(big.Int)
	for _, item := range items {
		total.Add(total, new(big.Int).Mul(big.NewInt(item.Weight().Ticks()), big.NewInt(item.Quantity())))
	}
	heaviest := new(big.Int)
	for _, container := range containers {
		if tare := heaviestTare(container); tare.Cmp(heaviest) > 0 {
			heaviest = tare
		}
	}
	return admission.TotalWeight(total, heaviest)
}

// heaviestTare is the declared tare, or with a machine its largest box's, as the JSON rules
// read it. O(1).
func heaviestTare(container *domain.Container) *big.Int {
	declared, machine := container.TareWeight().Ticks(), container.MadeToMeasure()
	if machine == nil {
		return big.NewInt(declared)
	}
	return admission.LargestBoxTare(machine.TarePerSquareMetre(), declared, domain.Triple(container.InnerDimensions()))
}

// checkTotalMoney holds the most the containers the items can open could cost, then bill, to
// the money ceiling, as the JSON rules do. O(items + containers log containers + prices).
func checkTotalMoney(items []*domain.Item, containers []*domain.Container) error {
	count := new(big.Int)
	for _, item := range items {
		count.Add(count, big.NewInt(item.Quantity()))
	}
	money := make([]admission.ContainerMoney, len(containers))
	for index, container := range containers {
		money[index] = containerMoney(container)
	}
	return admission.TotalMoney(count, money)
}

// checkTotalBilledWeight holds the most weight a billing objective could sum to the weight
// ceiling, as the JSON rules do. O(items + containers log containers).
func checkTotalBilledWeight(cfg *config.PackingConfig, items []*domain.Item, containers []*domain.Container) error {
	divisor := cfg.DimensionalWeightDivisor()
	if !admission.BillsDimensionalWeight(cfg.Objective(), divisor) {
		return nil
	}
	terms := admission.BillingTerms{Divisor: *divisor, LengthUnit: cfg.DimensionalWeightLengthUnit(),
		WeightUnit: cfg.DimensionalWeightWeightUnit(), MaxContainers: cfg.MaxContainers()}
	count, weight := new(big.Int), new(big.Int)
	for _, item := range items {
		count.Add(count, big.NewInt(item.Quantity()))
		weight.Add(weight, new(big.Int).Mul(big.NewInt(item.Weight().Ticks()), big.NewInt(item.Quantity())))
	}
	billed := make([]admission.ContainerBilled, len(containers))
	for index, container := range containers {
		billed[index] = admission.ContainerBilled{Quantity: container.Quantity(),
			Inner: ticksOf(container.InnerDimensions()), Tare: heaviestTare(container).Int64()}
		if outer := container.OuterDimensions(); outer != nil {
			ticks := ticksOf(*outer)
			billed[index].Outer = &ticks
		}
		if limit := container.PalletOverhangLimit(); limit != nil {
			billed[index].OverhangLength, billed[index].OverhangWidth = limit.Length().Ticks(), limit.Width().Ticks()
		}
	}
	return admission.TotalBilledWeight(count, weight, terms, billed)
}

func ticksOf(box domain.Dimensions) [3]int64 {
	return [3]int64{box.Length().Ticks(), box.Width().Ticks(), box.Height().Ticks()}
}

// containerMoney is a container as the money ceiling reads it: its quantity, the price of its
// largest box (its fee alone without a machine) and the most its rate table bills one of it.
func containerMoney(container *domain.Container) admission.ContainerMoney {
	money := admission.ContainerMoney{Quantity: container.Quantity(), CostMinor: big.NewInt(container.CostMinor()),
		LandedMinor: new(big.Int)}
	if machine := container.MadeToMeasure(); machine != nil {
		money.CostMinor = domain.BoxCostMinorFor(machine.CostPerSquareMetreMinor(), container.CostMinor(),
			domain.Triple(container.InnerDimensions()))
	}
	if table := container.RateTable(); table != nil {
		money.LandedMinor = admission.TopBracketLandedMinor(table.PricesMinor(), table.MinimumChargeMinor(),
			table.FuelSurchargePermille())
	}
	return money
}

// integer is the JSON rules' integer floor over a typed value: a whole number past
// 2^53 - 1 is out of range, which way said. O(1).
func integer(value int64, field string, minimum int64) error {
	if value < minimum {
		return domain.NewInvalidRequestError("below_minimum", field, "must be at least "+strconv.FormatInt(minimum, 10))
	}
	if value > canonicaljson.MaxExactMagnitude {
		return domain.NewInvalidRequestError("above_maximum", field,
			"must be at most "+strconv.FormatInt(canonicaljson.MaxExactMagnitude, 10))
	}
	return nil
}

// ratio is the JSON rules' ratio: from 0 to 1 inclusive. A NaN never reaches it: every
// constructor that holds a ratio refuses one first.
func ratio(value float64, field string) error {
	if value < 0 {
		return domain.NewInvalidRequestError("below_minimum", field, "must be at least 0")
	}
	if value > 1 {
		return domain.NewInvalidRequestError("above_maximum", field, "must be at most 1")
	}
	return nil
}

func stackingGroupName(name, field string) error {
	if name == "" {
		return domain.NewInvalidRequestError("invalid_value", field, "must not be empty")
	}
	return nil
}

func requestItemIDs(items []*domain.Item) []string {
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = item.ID()
	}
	return ids
}

func requestContainerIDs(containers []*domain.Container) []string {
	ids := make([]string, len(containers))
	for index, container := range containers {
		ids[index] = container.ID()
	}
	return ids
}

// requireUniqueIDs names the later of two equal ids, as the JSON path does.
func requireUniqueIDs(ids []string, key string) error {
	seen := make(map[string]bool, len(ids))
	for index, id := range ids {
		if seen[id] {
			return domain.NewInvalidRequestError("duplicate_id", domain.Pointer(key, strconv.Itoa(index), "id"),
				"repeats the id "+canonicaljson.Spelling(id))
		}
		seen[id] = true
	}
	return nil
}
