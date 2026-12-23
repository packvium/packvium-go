package validation

import (
	"math/big"
	"sort"
)

// The request, read independently of the engine's own model.

var exitDirections = []string{"+x", "-x", "+y", "-y", "+z", "-z"}

// boxRotations are the six legacy orientation codes: every box a cuboid can make, and an
// item's default list.
var boxRotations = []string{"LWH", "LHW", "WLH", "WHL", "HLW", "HWL"}

// rotationEntry is one of the 24 proper rotations: the declared side each container axis
// takes its extent from, and the sign it carries.
type rotationEntry struct {
	code  string
	axes  [3]int
	signs [3]int64
}

// rotationTable is every proper rotation in canonical table order, written out rather than
// derived, so this table is a second statement of the contract and not a copy of an engine's.
// The legacy codes negate x exactly when their permutation is odd.
var rotationTable = []rotationEntry{
	{"LWH", [3]int{0, 1, 2}, [3]int64{1, 1, 1}}, {"LHW", [3]int{0, 2, 1}, [3]int64{-1, 1, 1}},
	{"WLH", [3]int{1, 0, 2}, [3]int64{-1, 1, 1}}, {"WHL", [3]int{1, 2, 0}, [3]int64{1, 1, 1}},
	{"HLW", [3]int{2, 0, 1}, [3]int64{1, 1, 1}}, {"HWL", [3]int{2, 1, 0}, [3]int64{-1, 1, 1}},
	{"+L-W-H", [3]int{0, 1, 2}, [3]int64{1, -1, -1}}, {"-L+W-H", [3]int{0, 1, 2}, [3]int64{-1, 1, -1}},
	{"-L-W+H", [3]int{0, 1, 2}, [3]int64{-1, -1, 1}},
	{"+L-H+W", [3]int{0, 2, 1}, [3]int64{1, -1, 1}}, {"+L+H-W", [3]int{0, 2, 1}, [3]int64{1, 1, -1}},
	{"-L-H-W", [3]int{0, 2, 1}, [3]int64{-1, -1, -1}},
	{"+W-L+H", [3]int{1, 0, 2}, [3]int64{1, -1, 1}}, {"+W+L-H", [3]int{1, 0, 2}, [3]int64{1, 1, -1}},
	{"-W-L-H", [3]int{1, 0, 2}, [3]int64{-1, -1, -1}},
	{"+W-H-L", [3]int{1, 2, 0}, [3]int64{1, -1, -1}}, {"-W+H-L", [3]int{1, 2, 0}, [3]int64{-1, 1, -1}},
	{"-W-H+L", [3]int{1, 2, 0}, [3]int64{-1, -1, 1}},
	{"+H-L-W", [3]int{2, 0, 1}, [3]int64{1, -1, -1}}, {"-H+L-W", [3]int{2, 0, 1}, [3]int64{-1, 1, -1}},
	{"-H-L+W", [3]int{2, 0, 1}, [3]int64{-1, -1, 1}},
	{"+H-W+L", [3]int{2, 1, 0}, [3]int64{1, -1, 1}}, {"+H+W-L", [3]int{2, 1, 0}, [3]int64{1, 1, -1}},
	{"-H-W-L", [3]int{2, 1, 0}, [3]int64{-1, -1, -1}},
}

// rotationByCode indexes the table; uprightRotations are the codes that keep the item's own
// height vertical and pointing up (z takes +H), in table order.
var rotationByCode, uprightRotations = indexRotations()

func indexRotations() (map[string]rotationEntry, []string) {
	byCode := make(map[string]rotationEntry, len(rotationTable))
	var upright []string
	for _, entry := range rotationTable {
		byCode[entry.code] = entry
		if entry.axes[2] == 2 && entry.signs[2] == 1 {
			upright = append(upright, entry.code)
		}
	}
	return byCode, upright
}

// tagSet is a frozenset of the request's tag strings.
type tagSet map[string]bool

func (s tagSet) intersects(other tagSet) bool {
	for tag := range s {
		if other[tag] {
			return true
		}
	}
	return false
}

func (s tagSet) sorted() []string {
	tags := make([]string, 0, len(s))
	for tag := range s {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags
}

// holds is `value in tags`; an unhashable value is the reference's TypeError.
func (s tagSet) holds(value interface{}) bool {
	hashKey(value)
	typed, ok := value.(string)
	return ok && s[typed]
}

type itemSpec struct {
	id                    string
	dimensions            [3]*big.Int
	weight                *big.Int
	quantity              interface{}
	allowedRotations      []interface{}
	stackable             bool
	mustBeOnFloor         bool
	maxTopLoad            *big.Int
	minimumSupportRatio   *big.Rat
	tags                  tagSet
	eligibleContainerTags tagSet
	maxStackedItems       *big.Int
	groundContactRule     interface{}
	nestingHeight         *big.Int
	incompatibleTags      tagSet
	stopIndex             *big.Int
	value                 interface{}
	shapeType             interface{}
	hullVertices          [][3]*big.Int
	compressionRatioPPM   *big.Int
	maxCompressionKPA     *big.Int
	stackingGroup         interface{}
	acceptsStackingGroups tagSet
}

func (s *itemSpec) allows(orientation interface{}) bool {
	for _, allowed := range s.allowedRotations {
		if equals(allowed, orientation) {
			return true
		}
	}
	return false
}

func (s *itemSpec) isConvexHull() bool { return isText(s.shapeType, "convex_hull") }

func (s *itemSpec) rotated(orientation string) []*big.Int {
	axes := axesOf(orientation)
	return []*big.Int{s.dimensions[axes[0]], s.dimensions[axes[1]], s.dimensions[axes[2]]}
}

func (s *itemSpec) nominalVolume() *big.Int {
	return mul(mul(s.dimensions[0], s.dimensions[1]), s.dimensions[2])
}

type machineSpec struct {
	minimum, increment, allowance [3]*big.Int
	pricePerSquareMetreMinor      *big.Int
	tarePerSquareMetre            *big.Int
}

type axleSpec struct {
	position *big.Int
	limit    *big.Int
}

type containerSpec struct {
	id                    interface{}
	inner                 [3]*big.Int
	outer                 *[3]*big.Int
	costMinor             *big.Int
	maxPayload            *big.Int
	maxItems              *big.Int
	quantity              *big.Int
	obstacles             []cuboid
	tags                  tagSet
	tagLimits             []tagLimit
	voidFillReserveRatio  *big.Rat
	tareWeight            *big.Int
	axles                 []axleSpec
	hasAxles              bool
	maxStackDensity       *big.Int
	rateTable             interface{}
	accessDirections      []string
	flatBag               bool
	reportsAchievedExtent bool
	madeToMeasure         *machineSpec
	// sideGusset is a gusseted bag's side gusset depth G in ticks, which widens the width
	// girth to b + c <= W + G; 0 for a flat bag and every rigid container.
	sideGusset *big.Int
	// bottomGusset is a gusseted bag's bottom gusset depth K in ticks, which lengthens the
	// length girth to 2(a + c) <= 2L + K; 0 where none is declared.
	bottomGusset *big.Int
	// standing marks a bag standing on its bottom gusset, whose inner is then the W x H x L
	// frame it is packed in.
	standing bool
	// deck is the weight-bearing deck (x, y, length, width) inside a pallet's solving frame,
	// which inner then is; nil for every other container.
	deck *[4]*big.Int
}

type tagLimit struct {
	tag   string
	limit *big.Int
}

func (c *containerSpec) volume() *big.Int { return mul(mul(c.inner[0], c.inner[1]), c.inner[2]) }

func axesOf(orientation string) [3]int { return rotationOf(orientation).axes }

func rotationOf(orientation string) rotationEntry {
	entry, known := rotationByCode[orientation]
	if !known {
		panic(shapeRefusal("unknown orientation " + pyRepr(orientation)))
	}
	return entry
}

// isRotation is `orientation in ROTATIONS` for any JSON value; an unhashable one is the
// reference's TypeError.
func isRotation(orientation interface{}) bool {
	hashKey(orientation)
	typed, ok := orientation.(string)
	if !ok {
		return false
	}
	_, known := rotationByCode[typed]
	return known
}

func parseItems(request interface{}, unit string) *orderedMap {
	specs := newOrderedMap()
	for index, raw := range items(member(request, "items"), "request.items") {
		where := "items[" + bi(int64(index)).String() + "]"
		keepUpright := flag(raw, "keep_upright", false, where)
		stackable := flag(raw, "stackable", true, where)
		mustBeOnFloor := flag(raw, "must_be_on_floor", false, where)
		rotations := allowedRotations(raw, keepUpright)
		if len(rotations) == 0 {
			panic(contractRefusal(where + ".allowed_rotations must allow at least one rotation after keep_upright"))
		}
		id := member(raw, "id")
		spec := &itemSpec{
			id:                    text(id, "an item id"),
			dimensions:            dimensionsOf(member(raw, "dimensions"), unit),
			weight:                toTicks(field(raw, "weight", bi(0)), "g", weightTicks),
			quantity:              wholeField(raw, "quantity", bi(1), where),
			allowedRotations:      rotations,
			stackable:             stackable,
			mustBeOnFloor:         mustBeOnFloor,
			maxTopLoad:            measured(raw, "max_top_load", "g", weightTicks),
			minimumSupportRatio:   ratioOf(field(raw, "minimum_support_ratio", bi(0))),
			tags:                  tagsOf(field(raw, "tags", []interface{}{}), "tags"),
			eligibleContainerTags: tagsOf(field(raw, "eligible_container_tags", []interface{}{}), "eligible_container_tags"),
			maxStackedItems:       bigOrNil(wholeField(raw, "max_stacked_items", nil, where)),
			groundContactRule:     get(raw, "ground_contact_rule", nil),
			nestingHeight:         measured(raw, "nesting_height", unit, lengthTicks),
			incompatibleTags:      tagsOf(field(raw, "incompatible_tags", []interface{}{}), "incompatible_tags"),
			stopIndex:             bigOrNil(wholeField(raw, "stop_index", nil, where)),
			value:                 wholeField(raw, "value", nil, where),
			shapeType:             get(raw, "shape_type", "rigid_cuboid"),
			hullVertices:          hullOf(raw, unit),
			maxCompressionKPA: optionalInteger(get(raw, "max_compression_pressure_kpa", nil),
				"max_compression_pressure_kpa"),
			stackingGroup:         get(raw, "stacking_group", nil),
			acceptsStackingGroups: tagSet{},
		}
		if ratio := get(raw, "compression_ratio", nil); ratio != nil {
			// The solvers' ratio rule, applied once so nothing downstream sees a float.
			spec.compressionRatioPPM = bi(ratioPPM(ratioOf(ratio)))
		}
		if accepted := get(raw, "accepts_stacking_groups", nil); truthy(accepted) {
			spec.acceptsStackingGroups = tagsOf(accepted, "accepts_stacking_groups")
		}
		specs.set(id, spec)
	}
	return specs
}

// allowedRotations is the codes an item may be placed in: its list, or the six legacy codes,
// narrowed to the upright ones under keep_upright. A signed code counts only on a hull -- the
// engines refuse it anywhere else -- so a box placed in one reads as a forbidden rotation.
func allowedRotations(raw interface{}, keepUpright bool) []interface{} {
	rotations := stringValues(boxRotations)
	if listed := get(raw, "allowed_rotations", nil); listed != nil {
		rotations = items(listed, "allowed_rotations")
	}
	if !isText(get(raw, "shape_type", nil), "convex_hull") {
		rotations = keepCodes(rotations, boxRotations)
	}
	if keepUpright {
		rotations = keepCodes(rotations, uprightRotations)
	}
	return rotations
}

// keepCodes keeps the values equal to one of codes, in order.
func keepCodes(values []interface{}, codes []string) []interface{} {
	kept := []interface{}{}
	for _, value := range values {
		if among(value, codes) {
			kept = append(kept, value)
		}
	}
	return kept
}

func stringValues(texts []string) []interface{} {
	values := make([]interface{}, len(texts))
	for index, value := range texts {
		values[index] = value
	}
	return values
}

func parseContainers(request interface{}, unit string) *orderedMap {
	specs := newOrderedMap()
	for _, raw := range items(member(request, "containers"), "request.containers") {
		boundary := get(raw, "deformable_boundary", nil)
		standing := boundary != nil && get(boundary, "orientation", nil) == "standing"
		declared := dimensionsOf(member(raw, "inner_dimensions"), unit)
		if standing {
			declared = [3]*big.Int{declared[1], declared[2], declared[0]}
		}
		inner, deck := frameAndDeck(declared, get(raw, "pallet_overhang_limit", nil), unit)
		spec := &containerSpec{
			id:                   member(raw, "id"),
			inner:                inner,
			accessDirections:     accessDirectionsOf(raw),
			costMinor:            bigOrNil(wholeField(raw, "cost_minor", bi(0), "container")),
			maxPayload:           measured(raw, "max_payload", "g", weightTicks),
			maxItems:             bigOrNil(wholeField(raw, "max_items", nil, "container")),
			quantity:             bigOrNil(wholeField(raw, "quantity", nil, "container")),
			obstacles:            obstaclesOf(raw, unit),
			tags:                 tagsOf(field(raw, "tags", []interface{}{}), "tags"),
			tagLimits:            tagLimitsOf(raw),
			voidFillReserveRatio: ratioOf(field(raw, "void_fill_reserve_ratio", bi(0))),
			tareWeight:           toTicks(field(raw, "tare_weight", bi(0)), "g", weightTicks),
			maxStackDensity:      measured(raw, "max_stack_density", "g", weightTicks),
			rateTable:            get(raw, "rate_table", nil),
			flatBag:              boundary != nil,
			sideGusset:           gussetOf(boundary, "side_gusset_depth", unit),
			bottomGusset:         gussetOf(boundary, "bottom_gusset_depth", unit),
			standing:             standing,
			deck:                 deck,
		}
		if outer := get(raw, "outer_dimensions", nil); outer != nil {
			sides := dimensionsOf(outer, unit)
			spec.outer = &sides
		}
		spec.axles, spec.hasAxles = axlesOf(raw, unit)
		machine := get(raw, "made_to_measure", nil)
		spec.reportsAchievedExtent = spec.flatBag || machine != nil || deck != nil
		if machine != nil {
			spec.madeToMeasure = machineOf(machine, unit)
		}
		specs.set(spec.id, spec)
	}
	return specs
}

// gussetOf is a gusseted bag's side or bottom gusset depth in ticks, else 0.
func gussetOf(boundary interface{}, name, unit string) *big.Int {
	if boundary == nil {
		return bi(0)
	}
	depth := get(boundary, name, nil)
	if depth == nil {
		return bi(0)
	}
	return toTicks(depth, unit, lengthTicks)
}

// frameAndDeck is a pallet's solving frame and the deck inside it, else the declared size.
func frameAndDeck(declared [3]*big.Int, limit interface{}, unit string) ([3]*big.Int, *[4]*big.Int) {
	if limit == nil {
		return declared, nil
	}
	overhangX := toTicks(member(limit, "length"), unit, lengthTicks)
	overhangY := toTicks(member(limit, "width"), unit, lengthTicks)
	frame := [3]*big.Int{add(declared[0], mul(bi(2), overhangX)), add(declared[1], mul(bi(2), overhangY)), declared[2]}
	return frame, &[4]*big.Int{overhangX, overhangY, declared[0], declared[1]}
}

// measured is None when the key is absent or null, else the measure in ticks.
func measured(raw interface{}, key, unit string, table unitTable) *big.Int {
	value := get(raw, key, nil)
	if value == nil {
		return nil
	}
	return toTicks(value, unit, table)
}

func tagsOf(value interface{}, what string) tagSet {
	tags := tagSet{}
	for _, tag := range items(value, what) {
		tags[text(tag, what)] = true
	}
	return tags
}

func hullOf(raw interface{}, unit string) [][3]*big.Int {
	declared := get(raw, "hull_vertices", nil)
	if declared == nil {
		return nil
	}
	vertices := [][3]*big.Int{}
	for _, vertex := range items(declared, "hull_vertices") {
		vertices = append(vertices, [3]*big.Int{
			toTicks(member(vertex, "x"), unit, lengthTicks), toTicks(member(vertex, "y"), unit, lengthTicks),
			toTicks(member(vertex, "z"), unit, lengthTicks),
		})
	}
	return vertices
}

func accessDirectionsOf(raw interface{}) []string {
	declared := items(field(raw, "access_directions", []interface{}{}), "access_directions")
	for _, direction := range declared {
		hashKey(direction)
	}
	var directions []string
	for _, direction := range exitDirections {
		for _, named := range declared {
			if isText(named, direction) {
				directions = append(directions, direction)
				break
			}
		}
	}
	return directions
}

func obstaclesOf(raw interface{}, unit string) []cuboid {
	var boxes []cuboid
	for _, obstacle := range items(field(raw, "obstacles", []interface{}{}), "obstacles") {
		components := append([]interface{}{obstacle},
			items(field(obstacle, "additional_boxes", []interface{}{}), "additional_boxes")...)
		for _, component := range components {
			origin := get(component, "origin", newJSONObject())
			sides := dimensionsOf(member(component, "dimensions"), unit)
			boxes = append(boxes, newCuboid(
				toTicks(get(origin, "x", bi(0)), unit, lengthTicks), toTicks(get(origin, "y", bi(0)), unit, lengthTicks),
				toTicks(get(origin, "z", bi(0)), unit, lengthTicks), sides[0], sides[1], sides[2]))
		}
	}
	return boxes
}

// tagLimitsOf is {str(tag): int(limit)}, in tag order as the reference walks them.
func tagLimitsOf(raw interface{}) []tagLimit {
	declared, ok := field(raw, "tag_limits", newJSONObject()).(*jsonObject)
	if !ok {
		panic(shapeRefusal("tag_limits must be an object"))
	}
	limits := make([]tagLimit, 0, len(declared.keys))
	for _, tag := range declared.keys {
		limits = append(limits, tagLimit{tag, pyInt(declared.values[tag], "tag_limits")})
	}
	sort.SliceStable(limits, func(left, right int) bool { return limits[left].tag < limits[right].tag })
	return limits
}

func axlesOf(raw interface{}, unit string) ([]axleSpec, bool) {
	declared := get(raw, "axles", nil)
	if declared == nil {
		return nil, false
	}
	var axles []axleSpec
	for _, axle := range items(declared, "axles") {
		axles = append(axles, axleSpec{toTicks(member(axle, "position"), unit, lengthTicks),
			measured(axle, "max_load", "g", weightTicks)})
	}
	return axles, true
}

func machineOf(raw interface{}, unit string) *machineSpec {
	sides := func(name string) [3]*big.Int {
		value := get(raw, name, nil)
		if value == nil {
			return [3]*big.Int{bi(0), bi(0), bi(0)}
		}
		return dimensionsOf(value, unit)
	}
	machine := &machineSpec{minimum: sides("minimum"), increment: sides("increment"),
		allowance: sides("outer_allowance"), pricePerSquareMetreMinor: bi(0), tarePerSquareMetre: bi(0)}
	if price := get(raw, "cost_per_square_metre_minor", nil); truthy(price) {
		machine.pricePerSquareMetreMinor = integer(price, "cost_per_square_metre_minor")
	}
	if tare := get(raw, "tare_per_square_metre", nil); tare != nil {
		machine.tarePerSquareMetre = toTicks(tare, "g", weightTicks)
	}
	return machine
}
