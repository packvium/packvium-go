package serialization

import (
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/hull"
	"github.com/packvium/packvium-go/internal/admission"
	"github.com/packvium/packvium-go/internal/canonicaljson"
	"github.com/packvium/packvium-go/internal/orientation"
	"github.com/packvium/packvium-go/internal/pointshape"
	"github.com/packvium/packvium-go/units"
)

// checkRequest walks the request schema's rules over the raw JSON before any model is built
// and refuses the request with its first violation, in the order every engine follows:
// units, output, configuration, each item, item ids, each container, container ids, the total
// weight, the total money. O(size of the request).
func checkRequest(request map[string]interface{}) error {
	unit, err := checkUnits(request["units"])
	if err != nil {
		return err
	}
	if err := checkOutput(request["output"]); err != nil {
		return err
	}
	if err := optional(request, "currency", "", admission.CurrencyCode); err != nil {
		return err
	}
	var currency *string
	if code, ok := request["currency"].(string); ok {
		currency = &code
	}
	if err := checkConfiguration(request["configuration"], unit); err != nil {
		return err
	}
	items, err := requiredList(request, "items", "")
	if err != nil {
		return err
	}
	for index, raw := range items {
		if err := checkItem(raw, domain.Pointer("items", strconv.Itoa(index)), unit); err != nil {
			return err
		}
	}
	if err := requireUniqueIDs(items, "items"); err != nil {
		return err
	}
	containers, err := requiredList(request, "containers", "")
	if err != nil {
		return err
	}
	for index, raw := range containers {
		if err := checkContainer(raw, domain.Pointer("containers", strconv.Itoa(index)), unit, currency); err != nil {
			return err
		}
	}
	if err := requireUniqueIDs(containers, "containers"); err != nil {
		return err
	}
	if err := checkTotalWeight(items, containers, unit); err != nil {
		return err
	}
	if err := checkTotalMoney(items, containers, unit); err != nil {
		return err
	}
	if err := checkTotalItemUnits(items); err != nil {
		return err
	}
	return checkTotalBilledWeight(request["configuration"], items, containers, unit)
}

// checkTotalItemUnits holds the items' quantities in all to the units ceiling
// (admission.TotalItemUnits). Every quantity has passed its own rule. O(items).
func checkTotalItemUnits(items []interface{}) error {
	quantities := make([]int64, len(items))
	for index, raw := range items {
		quantity, ok := canonicaljson.Integer(raw.(map[string]interface{})["quantity"])
		if !ok {
			quantity = 1
		}
		quantities[index] = quantity
	}
	return admission.TotalItemUnits(quantities)
}

func refusal(reason, field, detail string) error {
	return domain.NewInvalidRequestError(reason, field, detail)
}

// ------------------------------------------------------------------------------ primitives

type rule func(value interface{}, field string) error

func atLeast(minimum int64) rule {
	return func(value interface{}, field string) error {
		number, ok := canonicaljson.Integer(value)
		if !ok {
			return refuseNonInteger(value, field, minimum)
		}
		if number < minimum {
			return refusal("below_minimum", field, "must be at least "+strconv.FormatInt(minimum, 10))
		}
		return nil
	}
}

// refuseNonInteger says which way a whole number past 2^53 - 1 is out of range rather than
// calling it mistyped.
func refuseNonInteger(value interface{}, field string, minimum int64) error {
	var sign int
	whole := false
	switch typed := value.(type) {
	case int64:
		whole, sign = true, compareInt64(typed, minimum)
	case *big.Int:
		whole, sign = true, typed.Cmp(big.NewInt(minimum))
	case float64:
		if typed == math.Trunc(typed) && !math.IsInf(typed, 0) {
			whole, sign = true, compareFloat(typed, float64(minimum))
		}
	}
	if whole && sign < 0 {
		return refusal("below_minimum", field, "must be at least "+strconv.FormatInt(minimum, 10))
	}
	if whole {
		return refusal("above_maximum", field, "must be at most "+strconv.FormatInt(canonicaljson.MaxExactMagnitude, 10))
	}
	return refusal("wrong_type", field, "must be an integer")
}

func compareInt64(left, right int64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	}
	return 0
}

func compareFloat(left, right float64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	}
	return 0
}

// ratio is a number from 0, bounded above by maximum unless it is nil.
func ratio(maximum *int64) rule {
	return func(value interface{}, field string) error {
		var number float64
		switch typed := value.(type) {
		case int64:
			number = float64(typed)
		case *big.Int:
			number = float64(typed.Sign()) * math.Inf(1)
		case float64:
			number = typed
		default:
			return refusal("wrong_type", field, "must be a number")
		}
		if number < 0 {
			return refusal("below_minimum", field, "must be at least 0")
		}
		if maximum != nil && number > float64(*maximum) {
			return refusal("above_maximum", field, "must be at most "+strconv.FormatInt(*maximum, 10))
		}
		return nil
	}
}

var one = int64(1)

func oneOf(allowed []string) rule {
	return func(value interface{}, field string) error {
		if text, ok := value.(string); ok {
			for _, candidate := range allowed {
				if text == candidate {
					return nil
				}
			}
		}
		spelled := make([]interface{}, len(allowed))
		for index, candidate := range allowed {
			spelled[index] = candidate
		}
		return refusal("not_allowed", field, "must be one of "+canonicaljson.Spelling(spelled))
	}
}

func objectAt(value interface{}, field string) (map[string]interface{}, error) {
	typed, ok := value.(map[string]interface{})
	if !ok {
		return nil, refusal("wrong_type", field, "must be an object")
	}
	return typed, nil
}

func listAt(value interface{}, field string) ([]interface{}, error) {
	typed, ok := value.([]interface{})
	if !ok {
		return nil, refusal("wrong_type", field, "must be a list")
	}
	return typed, nil
}

var maxExactInteger = big.NewInt(canonicaljson.MaxExactMagnitude)

// measureKind is a length or a weight: its unit table, its reader, its ceiling and how it
// refuses a JSON number past 2^53 - 1.
type measureKind struct {
	knownUnit   func(string) bool
	reader      tickReader
	ceiling     *big.Int
	beyondExact func(field string) error
}

var (
	lengthMeasure = measureKind{
		func(unit string) bool { _, err := units.LengthUnitTicks(unit); return err == nil },
		lengthTicks, admission.MaxLengthTicks,
		// Past 2^53 - 1 a JSON number is the same whole number to every engine however its
		// parser stored it, and its ticks are past the ceiling in every unit.
		func(field string) error { return admission.AboveCeiling(field, admission.MaxLengthTicks) },
	}
	weightMeasure = measureKind{
		func(unit string) bool { _, err := units.WeightUnitTicks(unit); return err == nil },
		weightTicks, admission.MaxWeightTicks,
		// Past 2^53 - 1 JavaScript has already rounded a JSON number before it reads it, so a
		// weight that large is written as a string, which every engine reads exactly.
		func(field string) error {
			return refusal("invalid_value", field, "must be written as a string past "+maxExactInteger.String())
		},
	}
)

// measure is an integer, a string or {value, unit}, never negative and never past its
// kind's ceiling.
func measure(kind measureKind, unit string) rule {
	return func(value interface{}, field string) error {
		_, err := measureTicks(kind, value, field, unit)
		return err
	}
}

// measureTicks checks one measure and returns its exact ticks: its shape, a JSON number past
// 2^53 - 1, its spelling, then its ceiling. O(digits).
func measureTicks(kind measureKind, value interface{}, field, unit string) (*big.Int, error) {
	if err := measureShape(kind, value, field, unit); err != nil {
		return nil, err
	}
	amount := value
	if object, ok := value.(map[string]interface{}); ok {
		amount = object["value"]
	}
	if sign := wholeBeyondExact(amount); sign != 0 {
		if sign < 0 {
			return nil, refusal("negative_measure", field, "cannot be negative")
		}
		return nil, kind.beyondExact(field)
	}
	ticks, err := kind.reader.Read(value, unit)
	if err != nil {
		if isNegative(err) {
			return nil, refusal("negative_measure", field, "cannot be negative")
		}
		return nil, refusal("wrong_type", field, "must be a measure")
	}
	if ticks.Cmp(kind.ceiling) > 0 {
		return nil, admission.AboveCeiling(field, kind.ceiling)
	}
	return ticks, nil
}

func measureShape(kind measureKind, value interface{}, field, unit string) error {
	switch typed := value.(type) {
	case int64, *big.Int, string:
	case float64:
		if _, ok := canonicaljson.Integer(typed); !ok && wholeBeyondExact(typed) == 0 {
			return refusal("wrong_type", field, "must be a measure")
		}
	case map[string]interface{}:
		if _, present := typed["value"]; !present {
			return refusal("wrong_type", field, "must be a measure")
		}
		stated, present := typed["unit"]
		if !present {
			stated = unit
		}
		if text, ok := stated.(string); !ok || !kind.knownUnit(text) {
			return refusal("invalid_unit", field, "has an unknown unit "+canonicaljson.Spelling(stated))
		}
	default:
		return refusal("wrong_type", field, "must be a measure")
	}
	return nil
}

// wholeBeyondExact is the sign of a JSON whole number past 2^53 - 1, or 0 for anything else.
func wholeBeyondExact(value interface{}) int {
	switch typed := value.(type) {
	case int64:
		if typed > canonicaljson.MaxExactMagnitude || typed < -canonicaljson.MaxExactMagnitude {
			return compareInt64(typed, 0)
		}
	case *big.Int:
		if new(big.Int).Abs(typed).Cmp(maxExactInteger) > 0 {
			return typed.Sign()
		}
	case float64:
		if typed == math.Trunc(typed) && !math.IsInf(typed, 0) && math.Abs(typed) > canonicaljson.MaxExactMagnitude {
			return compareFloat(typed, 0)
		}
	}
	return 0
}

// ------------------------------------------------------------------------------ the rules

var configurationIntegers = []struct {
	name    string
	minimum int64
}{
	{"time_limit_ms", 1}, {"alternatives", 1}, {"max_containers", 1}, {"exact_item_limit", 1},
	{"multi_start_orders", 1}, {"max_candidates_per_item", 1}, {"max_candidate_points", 16},
	{"container_plan_beam_width", 1}, {"container_plan_node_limit", 1}, {"dimensional_weight_divisor", 1},
	// D-5: a seed is any exact integer, so its floor is the range's own.
	{"seed", -canonicaljson.MaxExactMagnitude},
}

var effortLimits = []string{"max_candidates_evaluated", "max_placement_attempts", "max_search_nodes", "max_restarts"}

var solverProfiles = []string{"fast", "balanced", "quality", "exact_small"}

var objectives = []string{"default", "lowest_cost", "shipping_cost", "lowest_landed_cost", "open_dimension_height", "maximum_value",
	"maximum_volume"}

var accessDirections = []string{"+x", "-x", "+y", "-y", "+z", "-z"}

// The schema's other closed vocabularies, each refused as not_allowed at its own pointer.
var (
	solverNames         = []string{"grid", "extreme_points", "homogeneous_blocks", "layer", "maximal_spaces", "exact_small"}
	groundContactRules  = []string{"free", "covered", "single", "multiple"}
	shapeTypes          = []string{"rigid_cuboid", "convex_hull", "compressible"}
	lengthUnitCodes     = units.LengthUnitCodes()
	weightUnitCodes     = units.WeightUnitCodes()
	lengthUnitCodeRule  = oneOf(lengthUnitCodes)
	weightUnitCodeRule  = oneOf(weightUnitCodes)
	solverNamesRule     = eachOneOf(solverNames)
	groundContactRule   = oneOf(groundContactRules)
	shapeTypeRule       = oneOf(shapeTypes)
	accessDirectionRule = eachOneOf(accessDirections)
)

func eachOneOf(allowed []string) rule {
	member := oneOf(allowed)
	return func(raw interface{}, where string) error {
		values, err := listAt(raw, where)
		if err != nil {
			return err
		}
		for index, value := range values {
			if err := member(value, where+domain.Pointer(strconv.Itoa(index))); err != nil {
				return err
			}
		}
		return nil
	}
}

func checkOutput(raw interface{}) error {
	if raw == nil {
		return nil
	}
	output, err := objectAt(raw, "/output")
	if err != nil {
		return err
	}
	return checkFields(output, "/output", []fieldRule{{"length_unit", lengthUnitCodeRule}, {"weight_unit", weightUnitCodeRule}})
}

// configurationFields is every key the request schema's `configuration` declares; it sets
// `additionalProperties: false`.
var configurationFields = []string{"alternatives", "clearance", "container_plan_beam_width",
	"container_plan_node_limit", "dimensional_weight_divisor", "dimensional_weight_length_unit",
	"dimensional_weight_weight_unit", "effort_budget", "exact_item_limit", "max_candidate_points",
	"max_candidates_per_item", "max_containers", "minimum_support_ratio", "multi_start_orders",
	"objective", "require_placement_coordinates", "seed", "solver_profile", "solvers", "time_limit_ms"}

var sides = []string{"length", "width", "height"}

func checkUnits(raw interface{}) (string, error) {
	if raw == nil {
		return "mm", nil
	}
	block, err := objectAt(raw, "/units")
	if err != nil {
		return "", err
	}
	// {"length": "cm", "weight": "kg"} used to read every bare weight as grams.
	if err := knownFields(block, "/units", []string{"length"}); err != nil {
		return "", err
	}
	length := block["length"]
	if length == nil {
		return "mm", nil
	}
	if text, ok := length.(string); ok && lengthMeasure.knownUnit(text) {
		return text, nil
	}
	return "", refusal("invalid_unit", "/units/length", "has an unknown unit "+canonicaljson.Spelling(length))
}

func checkConfiguration(raw interface{}, unit string) error {
	if raw == nil {
		return nil
	}
	configuration, err := objectAt(raw, "/configuration")
	if err != nil {
		return err
	}
	where := "/configuration"
	if err := knownFields(configuration, where, configurationFields); err != nil {
		return err
	}
	if err := optional(configuration, "solver_profile", where, oneOf(solverProfiles)); err != nil {
		return err
	}
	if err := optional(configuration, "objective", where, oneOf(objectives)); err != nil {
		return err
	}
	if err := checkFields(configuration, where, []fieldRule{{"solvers", solverNamesRule},
		{"dimensional_weight_length_unit", lengthUnitCodeRule}, {"dimensional_weight_weight_unit", weightUnitCodeRule}}); err != nil {
		return err
	}
	for _, field := range configurationIntegers {
		if err := optional(configuration, field.name, where, atLeast(field.minimum)); err != nil {
			return err
		}
	}
	if err := optional(configuration, "minimum_support_ratio", where, ratio(&one)); err != nil {
		return err
	}
	if err := optional(configuration, "clearance", where, measure(lengthMeasure, unit)); err != nil {
		return err
	}
	if err := optional(configuration, "require_placement_coordinates", where, boolean); err != nil {
		return err
	}
	effort := configuration["effort_budget"]
	if effort == nil {
		return nil
	}
	budget, err := objectAt(effort, "/configuration/effort_budget")
	if err != nil {
		return err
	}
	if err := knownFields(budget, "/configuration/effort_budget", effortLimits); err != nil {
		return err
	}
	for _, name := range effortLimits {
		if err := optional(budget, name, "/configuration/effort_budget", atLeast(1)); err != nil {
			return err
		}
	}
	return nil
}

type fieldRule struct {
	name  string
	check rule
}

func checkFields(record map[string]interface{}, where string, rules []fieldRule) error {
	for _, field := range rules {
		if err := optional(record, field.name, where, field.check); err != nil {
			return err
		}
	}
	return nil
}

func checkItem(raw interface{}, where, unit string) error {
	item, err := objectAt(raw, where)
	if err != nil {
		return err
	}
	if err := requiredString(item, "id", where); err != nil {
		return err
	}
	if err := optional(item, "quantity", where, atLeast(1)); err != nil {
		return err
	}
	sides, err := required(item, "dimensions", where)
	if err != nil {
		return err
	}
	if _, err := dimensions(sides, where+"/dimensions", unit, true); err != nil {
		return err
	}
	if err := checkFields(item, where, []fieldRule{
		{"weight", measure(weightMeasure, weightUnit)}, {"max_top_load", measure(weightMeasure, weightUnit)},
		{"nesting_height", measure(lengthMeasure, unit)},
		{"nesting_height", func(value interface{}, field string) error { return nestingBelowHeight(value, field, sides, unit) }},
		{"max_stacked_items", atLeast(1)},
		{"stop_index", atLeast(0)}, {"value", atLeast(0)},
		{"max_compression_pressure_kpa", atLeast(0)}, {"minimum_support_ratio", ratio(&one)},
		{"compression_ratio", ratio(nil)}, {"stacking_group", stackingGroupName},
		{"accepts_stacking_groups", stackingGroupNames},
		{"allowed_rotations", func(value interface{}, field string) error { return allowedRotations(value, field, item) }},
		{"ground_contact_rule", groundContactRule}, {"shape_type", shapeTypeRule},
		{"hull_vertices", hullVertexCount},
		{"tags", tagList}, {"incompatible_tags", tagList}, {"eligible_container_tags", tagList},
		// The fields the request schema types boolean, in schema order.
		{"keep_upright", boolean}, {"stackable", boolean}, {"must_be_on_floor", boolean},
	}); err != nil {
		return err
	}
	return rotationAfterKeepUpright(item, where)
}

// hullVertexCount reads only the count: the cap exists so no per-vertex work runs on an
// oversized hull. O(1).
func hullVertexCount(raw interface{}, field string) error {
	vertices, err := listAt(raw, field)
	if err != nil {
		return err
	}
	if len(vertices) > hull.MaximumVertices {
		return refusal("above_maximum", field, "must have at most "+strconv.Itoa(hull.MaximumVertices)+" vertices")
	}
	return nil
}

// allowedRotations holds each code to the item's vocabulary: all 24 for a hull, the six legacy
// codes for anything else, where a signed code is a rule broken rather than an unknown word.
// The shape is read as written, so a shape no engine knows is not a hull. O(len(raw)).
func allowedRotations(raw interface{}, where string, item map[string]interface{}) error {
	values, err := listAt(raw, where)
	if err != nil {
		return err
	}
	hull := item["shape_type"] == "convex_hull"
	for index, value := range values {
		if reason, detail := pointshape.OrientationRefusal(value, hull, ""); reason != "" {
			return refusal(reason, where+domain.Pointer(strconv.Itoa(index)), detail)
		}
	}
	return nil
}

// rotationAfterKeepUpright refuses a listed rotation set keep_upright leaves empty. O(r).
func rotationAfterKeepUpright(item map[string]interface{}, where string) error {
	listed, ok := item["allowed_rotations"].([]interface{})
	if !ok {
		return nil
	}
	upright := item["keep_upright"] == true
	for _, code := range listed {
		if text, _ := code.(string); !upright || orientation.IsUpright(text) {
			return nil
		}
	}
	return refusal("invalid_value", where+"/allowed_rotations", "must allow at least one rotation after keep_upright")
}

// boolean admits only JSON true and false: a truthiness reading would pack "no" as yes. O(1).
func boolean(value interface{}, field string) error {
	if _, ok := value.(bool); !ok {
		return refusal("wrong_type", field, "must be a boolean")
	}
	return nil
}

// nestingBelowHeight holds a nested copy to sinking by less than its own height, or it would
// vanish into the one below; both measures have passed their own rules already. O(1).
func nestingBelowHeight(value interface{}, field string, sides interface{}, unit string) error {
	nesting, _ := parseLength(value, unit)
	height, _ := parseLength(sides.(map[string]interface{})["height"], unit)
	if nesting.Ticks() >= height.Ticks() {
		return refusal("invalid_value", field, "must be less than the item's height")
	}
	return nil
}

func stackingGroupName(value interface{}, field string) error {
	text, ok := value.(string)
	if !ok {
		return refusal("wrong_type", field, "must be a string")
	}
	if text == "" {
		return refusal("invalid_value", field, "must not be empty")
	}
	return nil
}

// tagList is a list of tags, each a string; an empty tag is a tag like any other. O(length).
func tagList(raw interface{}, where string) error {
	tags, err := listAt(raw, where)
	if err != nil {
		return err
	}
	for index, tag := range tags {
		if _, ok := tag.(string); !ok {
			return refusal("wrong_type", where+domain.Pointer(strconv.Itoa(index)), "must be a string")
		}
	}
	return nil
}

func stackingGroupNames(raw interface{}, where string) error {
	names, err := listAt(raw, where)
	if err != nil {
		return err
	}
	for index, name := range names {
		if err := stackingGroupName(name, where+domain.Pointer(strconv.Itoa(index))); err != nil {
			return err
		}
	}
	return nil
}

func checkContainer(raw interface{}, where, unit string, currency *string) error {
	container, err := objectAt(raw, where)
	if err != nil {
		return err
	}
	if err := requiredString(container, "id", where); err != nil {
		return err
	}
	if err := optional(container, "quantity", where, atLeast(1)); err != nil {
		return err
	}
	inner, err := required(container, "inner_dimensions", where)
	if err != nil {
		return err
	}
	room, err := dimensions(inner, where+"/inner_dimensions", unit, true)
	if err != nil {
		return err
	}
	return checkFields(container, where, []fieldRule{
		{"outer_dimensions", solidBox(unit)},
		{"tare_weight", measure(weightMeasure, weightUnit)}, {"max_payload", measure(weightMeasure, weightUnit)},
		{"max_stack_density", measure(weightMeasure, weightUnit)}, {"max_items", atLeast(1)},
		{"cost_minor", atLeast(0)}, {"void_fill_reserve_ratio", ratio(&one)},
		{"access_directions", accessDirectionRule},
		{"tag_limits", checkTagLimits},
		{"tags", tagList},
		{"rate_table", func(value interface{}, field string) error { return checkRateTable(value, field, currency) }},
		{"obstacles", func(value interface{}, field string) error { return checkObstacles(value, field, unit, room) }},
		{"deformable_boundary", func(value interface{}, field string) error {
			return checkDeformableBoundary(container, value, field, where, unit, room)
		}},
		{"made_to_measure", func(value interface{}, field string) error {
			return checkMadeToMeasure(container, value, field, where, unit)
		}},
		{"pallet_overhang_limit", func(value interface{}, field string) error {
			return checkPalletOverhangLimit(value, field, unit, room)
		}},
		// Last of the container fields, so an existing error always wins.
		{"axles", func(value interface{}, field string) error {
			return checkAxles(value, field, unit, room[0].Int64())
		}},
	})
}

// checkAxles checks the front and the rear axle, in that order, on the container's own length. O(1).
func checkAxles(raw interface{}, field, unit string, length int64) error {
	axles, err := listAt(raw, field)
	if err != nil {
		return err
	}
	if len(axles) != 2 {
		return refusal("invalid_value", field, "must list exactly the front and the rear axle")
	}
	var positions [2]int64
	for index, entry := range axles {
		at := field + domain.Pointer(strconv.Itoa(index))
		axle, err := objectAt(entry, at)
		if err != nil {
			return err
		}
		position, err := required(axle, "position", at)
		if err != nil {
			return err
		}
		ticks, err := measureTicks(lengthMeasure, position, at+domain.Pointer("position"), unit)
		if err != nil {
			return err
		}
		positions[index] = ticks.Int64()
		if err := optional(axle, "max_load", at, measure(weightMeasure, weightUnit)); err != nil {
			return err
		}
	}
	if positions[0] >= positions[1] {
		return refusal("invalid_value", field, "must place the front axle nearer the origin than the rear axle")
	}
	if positions[1] > length {
		return refusal("invalid_value", field, "must lie within inner_dimensions length")
	}
	return nil
}

// palletOverhangFields are the two axes pallet_overhang_limit requires, in checking order.
var palletOverhangFields = []string{"length", "width"}

// checkPalletOverhangLimit holds both axes, each a non-negative length, and a solving frame
// inside the admission ceiling. O(1).
func checkPalletOverhangLimit(raw interface{}, field, unit string, room [3]*big.Int) error {
	limit, err := objectAt(raw, field)
	if err != nil {
		return err
	}
	if err := knownFields(limit, field, palletOverhangFields); err != nil {
		return err
	}
	var overhang [2]*big.Int
	for index, axis := range palletOverhangFields {
		value, err := required(limit, axis, field)
		if err != nil {
			return err
		}
		if overhang[index], err = measureTicks(lengthMeasure, value, field+domain.Pointer(axis), unit); err != nil {
			return err
		}
	}
	return admission.PalletFrame(room, overhang[0], overhang[1], field)
}

// bagExclusions are the container fields a bag refuses, in reporting order.
var bagExclusions = []string{"obstacles", "axles", "access_directions", "max_stack_density",
	"outer_dimensions", "void_fill_reserve_ratio", "made_to_measure", "pallet_overhang_limit"}

// checkDeformableBoundary reads the boundary object top to bottom (kind, unknown keys, the
// gussets, the orientation), then the container fields a bag refuses. O(1).
func checkDeformableBoundary(container map[string]interface{}, raw interface{}, field, where, unit string,
	room [3]*big.Int) error {
	boundary, err := objectAt(raw, field)
	if err != nil {
		return err
	}
	kind, err := required(boundary, "kind", field)
	if err != nil {
		return err
	}
	if err := oneOf(domain.DeformableBoundaryKinds)(kind, field+domain.Pointer("kind")); err != nil {
		return err
	}
	gusseted := kind == domain.GussetedBag
	known := []string{"kind"}
	if gusseted {
		known = gussetedBagFields
	}
	if err := knownFields(boundary, field, known); err != nil {
		return err
	}
	if gusseted {
		if err := checkGussetedBag(boundary, field, unit, room); err != nil {
			return err
		}
	}
	for _, name := range bagExclusions {
		if setBesideABag(name, container[name]) {
			return refusal("not_allowed", where+domain.Pointer(name), "cannot be combined with deformable_boundary")
		}
	}
	return nil
}

// gussetedBagFields are the keys a gusseted bag's boundary may carry.
var gussetedBagFields = []string{"bottom_gusset_depth", "kind", "orientation", "side_gusset_depth"}

// checkGussetedBag holds the side gusset, then the bottom one, each a positive length within
// its fold; with neither, the side gusset is reported missing. Then the orientation, and a
// standing bag's bottom gusset. O(1).
func checkGussetedBag(boundary map[string]interface{}, field, unit string, room [3]*big.Int) error {
	side, bottom := boundary["side_gusset_depth"], boundary["bottom_gusset_depth"]
	if side == nil && bottom == nil {
		_, err := required(boundary, "side_gusset_depth", field)
		return err
	}
	if side != nil {
		if err := checkGussetDepth(side, field+"/side_gusset_depth", room[1], "exceeds inner_dimensions width", unit); err != nil {
			return err
		}
	}
	if bottom != nil {
		twiceLength := new(big.Int).Lsh(room[0], 1)
		if err := checkGussetDepth(bottom, field+"/bottom_gusset_depth", twiceLength,
			"exceeds twice inner_dimensions length", unit); err != nil {
			return err
		}
	}
	orientation := boundary["orientation"]
	if orientation == nil {
		return nil
	}
	if err := oneOf(domain.BagOrientations)(orientation, field+"/orientation"); err != nil {
		return err
	}
	if orientation == domain.BagStanding && bottom == nil {
		return refusal("missing_field", field+"/bottom_gusset_depth", "is required when orientation is standing")
	}
	return nil
}

// checkGussetDepth holds a gusset to a length, positive once read in ticks, and no deeper
// than its fold allows. O(1).
func checkGussetDepth(value interface{}, field string, deepest *big.Int, tooDeep, unit string) error {
	depth, err := measureTicks(lengthMeasure, value, field, unit)
	if err != nil {
		return err
	}
	if depth.Sign() == 0 {
		return refusal("invalid_value", field, "must be positive")
	}
	if depth.Cmp(deepest) > 0 {
		return refusal("invalid_value", field, tooDeep)
	}
	return nil
}

// setBesideABag reports whether a field is set in a way a bag refuses: an empty obstacle list
// and a zero reserve change nothing, so only they are let through. The field already passed
// its own rule.
func setBesideABag(name string, value interface{}) bool {
	switch name {
	case "obstacles":
		list, _ := value.([]interface{})
		return len(list) > 0
	case "void_fill_reserve_ratio":
		return positiveNumber(value)
	}
	return value != nil
}

func positiveNumber(value interface{}) bool {
	switch typed := value.(type) {
	case int64:
		return typed > 0
	case *big.Int:
		return typed.Sign() > 0
	case float64:
		return typed > 0
	}
	return false
}

// madeToMeasureFields is every key the request schema's made_to_measure declares; it sets
// additionalProperties: false.
var madeToMeasureFields = []string{"cost_per_square_metre_minor", "increment", "minimum", "outer_allowance",
	"tare_per_square_metre"}

// checkMadeToMeasure is the made-to-measure rules: shape top to bottom, then each
// axis, then the price. Run after every other container field, so an existing error always
// wins. O(1).
func checkMadeToMeasure(container map[string]interface{}, raw interface{}, field, where, unit string) error {
	machine, err := objectAt(raw, field)
	if err != nil {
		return err
	}
	if err := knownFields(machine, field, madeToMeasureFields); err != nil {
		return err
	}
	for _, name := range []string{"minimum", "increment"} {
		if _, err := required(machine, name, field); err != nil {
			return err
		}
	}
	box := func(value interface{}, at string) error {
		_, err := dimensions(value, at, unit, false)
		return err
	}
	if err := checkFields(machine, field, []fieldRule{{"minimum", box}, {"increment", box}, {"outer_allowance", box},
		{"cost_per_square_metre_minor", atLeast(0)}, {"tare_per_square_metre", measure(weightMeasure, weightUnit)},
	}); err != nil {
		return err
	}
	if container["outer_dimensions"] != nil {
		return refusal("not_allowed", where+"/outer_dimensions", "cannot be combined with made_to_measure")
	}
	inner, minimum, increment := sideTicks(container["inner_dimensions"], unit), sideTicks(machine["minimum"], unit),
		sideTicks(machine["increment"], unit)
	for axis, side := range sides {
		switch {
		case minimum[axis] == 0:
			return refusal("invalid_value", field+domain.Pointer("minimum", side), "must be positive")
		case increment[axis] == 0:
			return refusal("invalid_value", field+domain.Pointer("increment", side), "must be positive")
		case minimum[axis] > inner[axis]:
			return refusal("invalid_value", field+domain.Pointer("minimum", side), "exceeds inner_dimensions")
		case (inner[axis]-minimum[axis])%increment[axis] != 0:
			return refusal("invalid_value", field+domain.Pointer("increment", side),
				"does not divide inner_dimensions minus minimum")
		}
	}
	price, _ := canonicaljson.Integer(machine["cost_per_square_metre_minor"])
	fee, _ := canonicaljson.Integer(container["cost_minor"])
	if domain.BoxCostMinorFor(price, fee, inner).Cmp(big.NewInt(canonicaljson.MaxExactMagnitude)) > 0 {
		return refusal("invalid_value", field+"/cost_per_square_metre_minor",
			"prices the largest box above "+strconv.FormatInt(canonicaljson.MaxExactMagnitude, 10))
	}
	return nil
}

// sideTicks reads dimensions that already passed their rule.
func sideTicks(raw interface{}, unit string) [3]int64 {
	box := raw.(map[string]interface{})
	var ticks [3]int64
	for axis, side := range sides {
		length, _ := parseLength(box[side], unit)
		ticks[axis] = length.Ticks()
	}
	return ticks
}

// dimensions is a box's three sides, each a measure, then what they enclose; a box that holds
// or is something has no empty side, while a made-to-measure step states its own rule for
// zero (positive false). Returns the sides in ticks. O(1).
func dimensions(raw interface{}, where, unit string, positive bool) ([3]*big.Int, error) {
	var ticks [3]*big.Int
	box, err := objectAt(raw, where)
	if err != nil {
		return ticks, err
	}
	for axis, side := range sides {
		value, err := required(box, side, where)
		if err != nil {
			return ticks, err
		}
		field := where + domain.Pointer(side)
		if ticks[axis], err = measureTicks(lengthMeasure, value, field, unit); err != nil {
			return ticks, err
		}
		if positive && ticks[axis].Sign() == 0 {
			return ticks, refusal("invalid_value", field, "must be positive")
		}
	}
	return ticks, admission.Enclosure(ticks, where)
}

// solidBox is a rule for the dimensions of something that holds or is something.
func solidBox(unit string) rule {
	return func(value interface{}, field string) error {
		_, err := dimensions(value, field, unit, true)
		return err
	}
}

// knownFields refuses a key the schema does not name in a closed object, never ignoring it.
// The first unknown key in code point order is named, the order every engine can share; Go
// orders valid UTF-8 by bytes, which is code point order. O(k log k) for k keys.
func knownFields(record map[string]interface{}, where string, known []string) error {
	var unknown []string
	for name := range record {
		if !containsString(known, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return refusal("not_allowed", where+domain.Pointer(unknown[0]), "is not a known field")
}

// checkTagLimits walks tags in code point order, as every engine does: a JavaScript object
// puts integer-like keys first, so insertion order would name a different bad tag there.
func checkTagLimits(raw interface{}, where string) error {
	limits, err := objectAt(raw, where)
	if err != nil {
		return err
	}
	tags := make([]string, 0, len(limits))
	for tag := range limits {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		if err := atLeast(1)(limits[tag], where+domain.Pointer(tag)); err != nil {
			return err
		}
	}
	return nil
}

func checkRateTable(raw interface{}, where string, currency *string) error {
	table, err := objectAt(raw, where)
	if err != nil {
		return err
	}
	for _, list := range []struct {
		name    string
		minimum int64
	}{{"weight_brackets_g", 1}, {"prices_minor", 0}} {
		values := table[list.name]
		if values == nil {
			continue
		}
		entries, err := listAt(values, where+domain.Pointer(list.name))
		if err != nil {
			return err
		}
		for index, value := range entries {
			if err := atLeast(list.minimum)(value, where+domain.Pointer(list.name, strconv.Itoa(index))); err != nil {
				return err
			}
		}
	}
	if err := checkFields(table, where, []fieldRule{
		{"minimum_charge_minor", atLeast(0)}, {"fuel_surcharge_permille", atLeast(0)},
		{"currency", func(value interface{}, field string) error {
			return admission.RateTableCurrency(value, field, currency)
		}},
	}); err != nil {
		return err
	}
	prices, minimum, permille := rateTableTerms(table)
	return admission.TopBracketLanded(prices, minimum, permille, where)
}

// rateTableTerms is a rate table that passed its rules as its top bracket reads it: its
// prices, its minimum charge and its fuel surcharge, absent ones zero. O(prices).
func rateTableTerms(table map[string]interface{}) (prices []int64, minimum, permille int64) {
	listed, _ := table["prices_minor"].([]interface{})
	prices = make([]int64, len(listed))
	for index, price := range listed {
		prices[index], _ = canonicaljson.Integer(price)
	}
	minimum, _ = canonicaljson.Integer(table["minimum_charge_minor"])
	permille, _ = canonicaljson.Integer(table["fuel_surcharge_permille"])
	return prices, minimum, permille
}

// checkObstacles holds every obstacle, and each of its additional boxes, to the rules of a
// placed box inside the container. O(boxes).
func checkObstacles(raw interface{}, where, unit string, room [3]*big.Int) error {
	entries, err := listAt(raw, where)
	if err != nil {
		return err
	}
	for index, entry := range entries {
		at := where + domain.Pointer(strconv.Itoa(index))
		obstacle, err := objectAt(entry, at)
		if err != nil {
			return err
		}
		if err := placedBox(obstacle, at, unit, room); err != nil {
			return err
		}
		extra := obstacle["additional_boxes"]
		if extra == nil {
			continue
		}
		boxes := at + "/additional_boxes"
		parts, err := listAt(extra, boxes)
		if err != nil {
			return err
		}
		for position, part := range parts {
			partAt := boxes + domain.Pointer(strconv.Itoa(position))
			box, err := objectAt(part, partAt)
			if err != nil {
				return err
			}
			if err := placedBox(box, partAt, unit, room); err != nil {
				return err
			}
		}
	}
	return nil
}

// placedBox is an optional origin and required dimensions, read in the request's unit like
// every other length, lying inside the container; a null origin or coordinate is zero.
func placedBox(box map[string]interface{}, at, unit string, room [3]*big.Int) error {
	var origin map[string]interface{}
	if raw := box["origin"]; raw != nil {
		point, err := objectAt(raw, at+"/origin")
		if err != nil {
			return err
		}
		origin = point
	}
	var start [3]*big.Int
	for axis, name := range []string{"x", "y", "z"} {
		start[axis] = new(big.Int)
		if value := origin[name]; value != nil {
			ticks, err := measureTicks(lengthMeasure, value, at+"/origin"+domain.Pointer(name), unit)
			if err != nil {
				return err
			}
			start[axis] = ticks
		}
	}
	sidesRaw, err := required(box, "dimensions", at)
	if err != nil {
		return err
	}
	extent, err := dimensions(sidesRaw, at+"/dimensions", unit, true)
	if err != nil {
		return err
	}
	for axis := range start {
		if new(big.Int).Add(start[axis], extent[axis]).Cmp(room[axis]) > 0 {
			return refusal("invalid_value", at, "lies outside inner_dimensions")
		}
	}
	return nil
}

// checkTotalWeight holds every item's weight times its quantity, plus the heaviest tare, to
// the weight ceiling: no container's gross weight can pass it. Every field has passed its
// own rule. O(items + containers).
func checkTotalWeight(items, containers []interface{}, unit string) error {
	total := new(big.Int)
	for _, raw := range items {
		item := raw.(map[string]interface{})
		count := int64(1)
		if quantity, ok := canonicaljson.Integer(item["quantity"]); ok {
			count = quantity
		}
		weight := weightOf(item, "weight")
		total.Add(total, weight.Mul(weight, big.NewInt(count)))
	}
	heaviest := new(big.Int)
	for _, raw := range containers {
		if tare := heaviestTare(raw.(map[string]interface{}), unit); tare.Cmp(heaviest) > 0 {
			heaviest = tare
		}
	}
	return admission.TotalWeight(total, heaviest)
}

// checkTotalMoney holds the most the containers the items can open could cost, then bill, to
// the money ceiling (admission.TotalMoney). Every field has passed its own rule. O(items +
// containers log containers + prices).
func checkTotalMoney(items, containers []interface{}, unit string) error {
	count := new(big.Int)
	for _, raw := range items {
		quantity, ok := canonicaljson.Integer(raw.(map[string]interface{})["quantity"])
		if !ok {
			quantity = 1
		}
		count.Add(count, big.NewInt(quantity))
	}
	money := make([]admission.ContainerMoney, len(containers))
	for index, raw := range containers {
		money[index] = containerMoney(raw.(map[string]interface{}), unit)
	}
	return admission.TotalMoney(count, money)
}

// checkTotalBilledWeight holds the most weight a billing objective could sum to the weight
// ceiling (admission.TotalBilledWeight). Every field has passed its own rule. O(items +
// containers log containers).
func checkTotalBilledWeight(rawConfiguration interface{}, items, containers []interface{}, unit string) error {
	configuration, _ := rawConfiguration.(map[string]interface{})
	objective, _ := configuration["objective"].(string)
	divisor, hasDivisor := canonicaljson.Integer(configuration["dimensional_weight_divisor"])
	if !hasDivisor || !admission.BillsDimensionalWeight(objective, &divisor) {
		return nil
	}
	terms := admission.BillingTerms{Divisor: divisor, LengthUnit: unitOrDefault(configuration, "dimensional_weight_length_unit", "in"),
		WeightUnit: unitOrDefault(configuration, "dimensional_weight_weight_unit", "lb")}
	if limit, ok := canonicaljson.Integer(configuration["max_containers"]); ok {
		terms.MaxContainers = &limit
	}
	count, weight := new(big.Int), new(big.Int)
	for _, raw := range items {
		item := raw.(map[string]interface{})
		quantity, ok := canonicaljson.Integer(item["quantity"])
		if !ok {
			quantity = 1
		}
		count.Add(count, big.NewInt(quantity))
		weight.Add(weight, new(big.Int).Mul(weightOf(item, "weight"), big.NewInt(quantity)))
	}
	billed := make([]admission.ContainerBilled, len(containers))
	for index, raw := range containers {
		billed[index] = containerBilled(raw.(map[string]interface{}), unit)
	}
	return admission.TotalBilledWeight(count, weight, terms, billed)
}

// unitOrDefault is a unit code a configuration field names; absent or null is the default.
func unitOrDefault(configuration map[string]interface{}, name, fallback string) string {
	if code, ok := configuration[name].(string); ok {
		return code
	}
	return fallback
}

// containerBilled is a container that passed its rules as the billed weight ceiling reads it.
// O(1).
func containerBilled(container map[string]interface{}, unit string) admission.ContainerBilled {
	billed := admission.ContainerBilled{Inner: sideTicks(container["inner_dimensions"], unit)}
	if quantity, ok := canonicaljson.Integer(container["quantity"]); ok {
		billed.Quantity = &quantity
	}
	if container["outer_dimensions"] != nil {
		outer := sideTicks(container["outer_dimensions"], unit)
		billed.Outer = &outer
	}
	if limit, ok := container["pallet_overhang_limit"].(map[string]interface{}); ok {
		length, _ := parseLength(limit["length"], unit)
		width, _ := parseLength(limit["width"], unit)
		billed.OverhangLength, billed.OverhangWidth = length.Ticks(), width.Ticks()
	}
	billed.Tare = heaviestTare(container, unit).Int64()
	return billed
}

// heaviestTare is the most one container of this type can weigh empty, in ticks: its declared
// tare, and with a machine the board of its largest box as well. O(1).
func heaviestTare(container map[string]interface{}, unit string) *big.Int {
	declared := weightOf(container, "tare_weight")
	machine, ok := container["made_to_measure"].(map[string]interface{})
	if !ok {
		return declared
	}
	return admission.LargestBoxTare(weightOf(machine, "tare_per_square_metre").Int64(), declared.Int64(),
		sideTicks(container["inner_dimensions"], unit))
}

// containerMoney is a container that passed its rules as the money ceiling reads it: its
// quantity, the price of its largest box (its fee alone without a machine) and the most its
// rate table bills one of it. O(prices).
func containerMoney(container map[string]interface{}, unit string) admission.ContainerMoney {
	var money admission.ContainerMoney
	if quantity, ok := canonicaljson.Integer(container["quantity"]); ok {
		money.Quantity = &quantity
	}
	fee, _ := canonicaljson.Integer(container["cost_minor"])
	money.CostMinor = big.NewInt(fee)
	if machine, ok := container["made_to_measure"].(map[string]interface{}); ok {
		price, _ := canonicaljson.Integer(machine["cost_per_square_metre_minor"])
		money.CostMinor = domain.BoxCostMinorFor(price, fee, sideTicks(container["inner_dimensions"], unit))
	}
	table, _ := container["rate_table"].(map[string]interface{})
	money.LandedMinor = admission.TopBracketLandedMinor(rateTableTerms(table))
	return money
}

// weightOf is a weight field that passed its rule, in ticks; absent or null is zero.
func weightOf(record map[string]interface{}, name string) *big.Int {
	value := record[name]
	if value == nil {
		return new(big.Int)
	}
	ticks, _ := weightTicks.Read(value, weightUnit)
	return ticks
}

// ------------------------------------------------------------------------------ plumbing

// optional is an optional field: absent and null are the default; anything else must pass.
func optional(record map[string]interface{}, name, where string, check rule) error {
	value := record[name]
	if value == nil {
		return nil
	}
	return check(value, where+domain.Pointer(name))
}

func required(record map[string]interface{}, name, where string) (interface{}, error) {
	value := record[name]
	if value == nil {
		return nil, refusal("missing_field", where+domain.Pointer(name), "is required")
	}
	return value, nil
}

func requiredList(record map[string]interface{}, name, where string) ([]interface{}, error) {
	value, err := required(record, name, where)
	if err != nil {
		return nil, err
	}
	return listAt(value, where+domain.Pointer(name))
}

func requiredString(record map[string]interface{}, name, where string) error {
	value, err := required(record, name, where)
	if err != nil {
		return err
	}
	if _, ok := value.(string); !ok {
		return refusal("wrong_type", where+domain.Pointer(name), "must be a string")
	}
	return nil
}

// requireUniqueIDs runs once every entry is well formed, so the later of two equal ids is
// the one named.
func requireUniqueIDs(entries []interface{}, key string) error {
	seen := map[string]bool{}
	for index, entry := range entries {
		id := entry.(map[string]interface{})["id"].(string)
		if seen[id] {
			return refusal("duplicate_id", domain.Pointer(key, strconv.Itoa(index), "id"),
				"repeats the id "+canonicaljson.Spelling(id))
		}
		seen[id] = true
	}
	return nil
}

func isNegative(err error) bool { return strings.Contains(err.Error(), "cannot be negative") }
