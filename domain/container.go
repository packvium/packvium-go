package domain

import (
	"fmt"
	"math/big"
	"sort"

	"github.com/packvium/packvium-go/internal/ints"
	"github.com/packvium/packvium-go/internal/pyrepr"
	"github.com/packvium/packvium-go/internal/refusal"
	"github.com/packvium/packvium-go/units"
)

// Obstacle is an excluded zone: a union of exact boxes, so a non-rectangular shape such as
// a wheel arch stays integral.
type Obstacle struct {
	id    string
	boxes []Box
}

// NewObstacle is the box plus any additional boxes making up the zone.
func NewObstacle(id string, box Box, additional []Box) Obstacle {
	return Obstacle{id: id, boxes: append([]Box{box}, additional...)}
}

func (o Obstacle) ID() string { return o.id }

// Boxes returns the primary box followed by the additional ones.
func (o Obstacle) Boxes() []Box { return append([]Box(nil), o.boxes...) }

// Axle is one axle's position along the container's length and its own limit.
type Axle struct {
	position units.Length
	maxLoad  *units.Weight
}

// NewAxle builds an axle; maxLoad may be nil for no limit.
func NewAxle(position units.Length, maxLoad *units.Weight) Axle {
	return Axle{position: position, maxLoad: copyWeight(maxLoad)}
}

func (a Axle) Position() units.Length { return a.position }
func (a Axle) MaxLoad() *units.Weight { return copyWeight(a.maxLoad) }

// RateTable is a carrier rate card carried by the request. The price charged is the one at
// the first bracket at or above the billed weight; everything is an exact integer.
type RateTable struct {
	weightBracketsG       []int64
	pricesMinor           []int64
	minimumChargeMinor    int64
	fuelSurchargePermille int64
	currency              *string
}

// NewRateTable validates a rate card in the reference order.
func NewRateTable(weightBracketsG, pricesMinor []int64, minimumChargeMinor, fuelSurchargePermille int64) (*RateTable, error) {
	switch {
	case len(weightBracketsG) == 0:
		return nil, refusal.New("invalid_value", "rate_table requires at least one weight bracket")
	case len(weightBracketsG) != len(pricesMinor):
		return nil, refusal.New("invalid_value", "rate_table weight_brackets_g and prices_minor must be the same length")
	case anyAtMost(weightBracketsG, 0):
		return nil, refusal.New("below_minimum", "rate_table weight brackets must be positive")
	case !strictlyAscending(weightBracketsG):
		return nil, refusal.New("invalid_value", "rate_table weight brackets must be strictly ascending")
	case anyAtMost(pricesMinor, -1):
		return nil, refusal.New("below_minimum", "rate_table prices cannot be negative")
	case minimumChargeMinor < 0:
		return nil, refusal.New("below_minimum", "rate_table minimum_charge_minor cannot be negative")
	case fuelSurchargePermille < 0:
		return nil, refusal.New("below_minimum", "rate_table fuel_surcharge_permille cannot be negative")
	}
	return &RateTable{append([]int64(nil), weightBracketsG...), append([]int64(nil), pricesMinor...), minimumChargeMinor,
		fuelSurchargePermille, nil}, nil
}

// WithCurrency is the same rate card priced in an ISO 4217 currency. Where the table sits in
// a request it must equal the request's currency, checked by Packer.PackWithCurrency.
func (r *RateTable) WithCurrency(code string) *RateTable {
	priced := *r
	priced.currency = &code
	return &priced
}

// Currency is the code the prices are in, or nil for the request's own.
func (r *RateTable) Currency() *string { return copyString(r.currency) }

func strictlyAscending(values []int64) bool {
	for index := 1; index < len(values); index++ {
		if values[index] <= values[index-1] {
			return false
		}
	}
	return true
}

func (r *RateTable) WeightBracketsG() []int64     { return append([]int64(nil), r.weightBracketsG...) }
func (r *RateTable) PricesMinor() []int64         { return append([]int64(nil), r.pricesMinor...) }
func (r *RateTable) MinimumChargeMinor() int64    { return r.minimumChargeMinor }
func (r *RateTable) FuelSurchargePermille() int64 { return r.fuelSurchargePermille }

// ChargeMinorOrNone is the landed cost at this billed weight, or false when the table does
// not price it. O(b) in the bracket count.
func (r *RateTable) ChargeMinorOrNone(billedWeightG int64) (int64, bool) {
	for index, bound := range r.weightBracketsG {
		if billedWeightG <= bound {
			base := ints.Max(r.pricesMinor[index], r.minimumChargeMinor)
			// Ceiling division, never a float: rounding down would let revenue vanish.
			surcharge := ceilDiv(base*r.fuelSurchargePermille, 1000)
			return base + surcharge, true
		}
	}
	return 0, false
}

// UnratedWeightError is a billed weight the rate table does not price.
type UnratedWeightError struct{ message string }

func (e *UnratedWeightError) Error() string { return e.message }

// ChargeMinor is ChargeMinorOrNone for callers that want the refusal.
func (r *RateTable) ChargeMinor(billedWeightG int64) (int64, error) {
	charge, ok := r.ChargeMinorOrNone(billedWeightG)
	if !ok {
		return 0, &UnratedWeightError{fmt.Sprintf(
			"billed weight %d g is above the rate table's last bracket (%d g); the shipment has no published price",
			billedWeightG, r.weightBracketsG[len(r.weightBracketsG)-1])}
	}
	return charge, nil
}

func ceilDiv(numerator, denominator int64) int64 {
	quotient := numerator / denominator
	if numerator%denominator != 0 && (numerator < 0) == (denominator < 0) {
		quotient++
	}
	return quotient
}

// ContainerSpec is the caller's description of a container type.
type ContainerSpec struct {
	ID                   string
	InnerDimensions      Dimensions
	OuterDimensions      *Dimensions
	TareWeight           units.Weight
	MaxPayload           *units.Weight
	CostMinor            int64
	RateTable            *RateTable
	Quantity             *int64
	Obstacles            []Obstacle
	Tags                 []string
	MaxItems             *int64
	VoidFillReserveRatio float64
	TagLimits            map[string]int64
	Metadata             interface{}
	MaxStackDensity      *units.Weight
	Axles                *[2]Axle
	// AccessDirections are the walls the container can be unloaded through. Empty means the
	// horizontal half of route order is not enforced for it, not that it is sealed: six
	// doors would be a different nearly-vacuous rule and would change answers for every
	// caller who never set the field.
	AccessDirections []string
	// DeformableBoundary "flat_bag" makes this a flexible bag whose package conforms to its
	// contents; empty is a rigid container.
	DeformableBoundary string
	// MadeToMeasure cuts the container to measure on an on-demand box machine whose largest
	// box is InnerDimensions. A packed result carries the fabricated box instead.
	MadeToMeasure *MadeToMeasure
	// PalletOverhangLimit lets a load pass this pallet's deck, InnerDimensions, by its length
	// at each end and its width at each side; only the deck bears weight.
	PalletOverhangLimit *OverhangLimit
	// SideGussetDepth is a "gusseted_bag"'s side gusset depth G: its width girth is W + G.
	// A gusseted bag declares it, BottomGussetDepth or both; every other container refuses it.
	SideGussetDepth *units.Length
	// BottomGussetDepth is a "gusseted_bag"'s bottom gusset depth K: its length girth is
	// 2L + K. Refused for every other container.
	BottomGussetDepth *units.Length
	// BagOrientation is BagFlat (the default, also spelt "") or BagStanding: a gusseted bag
	// with a bottom gusset may stand on it.
	BagOrientation string
}

// Container is one validated, immutable container type.
type Container struct {
	spec          ContainerSpec
	tags          TagSet
	tagLimitNames []string
	// preloaded are items already in this one container instance before search starts. Only
	// the orchestrator sets them, on the instance a request's fixed placements name, so every
	// solver's state starts from them without knowing they exist; base is the request's own
	// container, which a packed result carries instead.
	preloaded []Placement
	base      *Container
	// deck is the weight-bearing deck inside a solving frame; only SolvingFrame sets it.
	deck *Deck
	// upright marks a standing bag's solving frame, whose inner dimensions are the W x H x L
	// frame DeclaredInner turns back; only SolvingFrame sets it, so a frame is never turned
	// twice.
	upright bool
}

// NewContainer validates a spec in the reference order.
func NewContainer(spec ContainerSpec) (*Container, error) {
	if err := validateContainer(spec); err != nil {
		return nil, err
	}
	frozen := spec
	frozen.OuterDimensions, frozen.MaxPayload, frozen.Quantity = copyDimensions(spec.OuterDimensions), copyWeight(spec.MaxPayload), copyInt64(spec.Quantity)
	frozen.MaxItems, frozen.MaxStackDensity, frozen.Axles = copyInt64(spec.MaxItems), copyWeight(spec.MaxStackDensity), copyAxles(spec.Axles)
	frozen.Obstacles, frozen.Tags = append([]Obstacle(nil), spec.Obstacles...), nil
	frozen.TagLimits = make(map[string]int64, len(spec.TagLimits))
	names := make([]string, 0, len(spec.TagLimits))
	for name, limit := range spec.TagLimits {
		frozen.TagLimits[name] = limit
		names = append(names, name)
	}
	sort.Strings(names)
	frozen.AccessDirections = CanonicalDirections(spec.AccessDirections)
	frozen.SideGussetDepth = copyLength(spec.SideGussetDepth)
	frozen.BottomGussetDepth = copyLength(spec.BottomGussetDepth)
	if frozen.BagOrientation == "" {
		frozen.BagOrientation = BagFlat
	}
	if spec.PalletOverhangLimit != nil {
		limit := *spec.PalletOverhangLimit
		frozen.PalletOverhangLimit = &limit
	}
	return &Container{spec: frozen, tags: NewTagSet(spec.Tags), tagLimitNames: names}, nil
}

func validateContainer(spec ContainerSpec) error {
	switch {
	case spec.ID == "":
		return refusal.New("invalid_value", "container id is required")
	}
	if spec.DeformableBoundary != "" {
		if err := requireBagFields(spec); err != nil {
			return err
		}
	} else if err := refuseGussetFields(spec); err != nil {
		return err
	}
	if spec.PalletOverhangLimit != nil {
		if err := requirePalletFields(spec); err != nil {
			return err
		}
	}
	if spec.MadeToMeasure != nil {
		if err := spec.MadeToMeasure.admits(Triple(spec.InnerDimensions)); err != nil {
			return err
		}
	}
	switch {
	case spec.Quantity != nil && *spec.Quantity <= 0:
		return refusal.New("below_minimum", "container quantity must be positive")
	case spec.CostMinor < 0:
		return refusal.New("below_minimum", "container cost cannot be negative")
	case !(spec.VoidFillReserveRatio >= 0 && spec.VoidFillReserveRatio <= 1):
		return refusal.Ratio(spec.VoidFillReserveRatio, "void_fill_reserve_ratio must be between 0 and 1")
	}
	if err := validateAxles(spec); err != nil {
		return err
	}
	for _, limit := range spec.TagLimits {
		if limit < 1 {
			return refusal.New("below_minimum", "tag_limits must be at least 1")
		}
	}
	if spec.MaxItems != nil && *spec.MaxItems < 1 {
		return refusal.New("below_minimum", "container max_items must be at least 1")
	}
	if err := ValidateDirections(spec.AccessDirections); err != nil {
		return err
	}
	if spec.OuterDimensions != nil && !spec.InnerDimensions.FitsInside(*spec.OuterDimensions) {
		return refusal.New("invalid_value", "outer dimensions cannot be smaller than inner dimensions")
	}
	boundary := NewBox(Point{}, spec.InnerDimensions)
	for _, obstacle := range spec.Obstacles {
		for _, box := range obstacle.boxes {
			if !boundary.Contains(box) {
				return refusal.New("invalid_value", fmt.Sprintf("obstacle %s lies outside container", obstacle.id))
			}
		}
	}
	return nil
}

// requireBagFields refuses the wall-anchored fields a bag has no walls, floor plan or chassis
// for, in the reference's order.
func requireBagFields(spec ContainerSpec) error {
	if !containsString(DeformableBoundaryKinds, spec.DeformableBoundary) {
		return refusal.New("not_allowed", "unknown deformable_boundary kind "+pyrepr.String(spec.DeformableBoundary))
	}
	if err := requireGussetRule(spec); err != nil {
		return err
	}
	return firstRefused("deformable_boundary", []namedPresence{
		{"obstacles", len(spec.Obstacles) > 0}, {"axles", spec.Axles != nil},
		{"access_directions", len(spec.AccessDirections) > 0}, {"max_stack_density", spec.MaxStackDensity != nil},
		{"outer_dimensions", spec.OuterDimensions != nil}, {"void_fill_reserve_ratio", spec.VoidFillReserveRatio > 0},
		{"pallet_overhang_limit", spec.PalletOverhangLimit != nil},
	})
}

type namedPresence struct {
	name    string
	present bool
}

// firstRefused refuses the first present field as one that cannot sit beside owner.
func firstRefused(owner string, fields []namedPresence) error {
	for _, field := range fields {
		if field.present {
			return refusal.New("not_allowed", field.name+" cannot be combined with "+owner)
		}
	}
	return nil
}

// refuseGussetFields: gusset depths and a standing orientation describe a gusseted bag and
// nothing else. O(1).
func refuseGussetFields(spec ContainerSpec) error {
	for _, field := range []namedPresence{
		{"side_gusset_depth", spec.SideGussetDepth != nil},
		{"bottom_gusset_depth", spec.BottomGussetDepth != nil},
		{"orientation", spec.BagOrientation != "" && spec.BagOrientation != BagFlat},
	} {
		if field.present {
			return refusal.New("not_allowed", field.name+" requires deformable_boundary gusseted_bag")
		}
	}
	return nil
}

// requireGussetRule: a gusseted bag declares a side gusset, a bottom gusset or both, each
// positive. A side gusset is no deeper than the bag is wide and a bottom one no deeper than
// twice its length: a deeper fold would have no flat sheet left to fold from. Standing needs a
// bottom gusset to stand on. A flat bag takes none of them. O(1).
func requireGussetRule(spec ContainerSpec) error {
	if spec.DeformableBoundary != GussetedBag {
		return refuseGussetFields(spec)
	}
	if spec.SideGussetDepth == nil && spec.BottomGussetDepth == nil {
		return refusal.New("missing_field", "a gusseted_bag requires side_gusset_depth")
	}
	inner := spec.InnerDimensions
	for _, gusset := range []struct {
		name  string
		depth *units.Length
		limit int64
		what  string
	}{
		{"side_gusset_depth", spec.SideGussetDepth, inner.Width().Ticks(), "inner_dimensions width"},
		{"bottom_gusset_depth", spec.BottomGussetDepth, 2 * inner.Length().Ticks(), "twice inner_dimensions length"},
	} {
		if gusset.depth == nil {
			continue
		}
		if gusset.depth.Ticks() <= 0 {
			return refusal.New("invalid_value", gusset.name+" must be positive")
		}
		if gusset.depth.Ticks() > gusset.limit {
			return refusal.New("invalid_value", gusset.name+" exceeds "+gusset.what)
		}
	}
	if spec.BagOrientation != "" && !containsString(BagOrientations, spec.BagOrientation) {
		return refusal.New("not_allowed", "orientation must be one of "+pyrepr.StringList(BagOrientations))
	}
	if spec.BagOrientation == BagStanding && spec.BottomGussetDepth == nil {
		return refusal.New("missing_field", "bottom_gusset_depth is required when orientation is standing")
	}
	return nil
}

// requirePalletFields refuses the fields a pallet with an overhang limit cannot carry: each
// reads the declared frame or a wall the widened frame moves.
func requirePalletFields(spec ContainerSpec) error {
	return firstRefused("pallet_overhang_limit", []namedPresence{
		{"obstacles", len(spec.Obstacles) > 0}, {"axles", spec.Axles != nil},
		{"access_directions", len(spec.AccessDirections) > 0}, {"void_fill_reserve_ratio", spec.VoidFillReserveRatio > 0},
		{"made_to_measure", spec.MadeToMeasure != nil},
	})
}

func validateAxles(spec ContainerSpec) error {
	if spec.Axles == nil {
		return nil
	}
	front, rear := spec.Axles[0], spec.Axles[1]
	if front.position.Ticks() >= rear.position.Ticks() {
		return refusal.New("invalid_value", "the front axle must be strictly nearer the origin than the rear axle")
	}
	if rear.position.Ticks() > spec.InnerDimensions.Length().Ticks() {
		return refusal.New("invalid_value", "axle positions must lie within the container's length")
	}
	return nil
}

func (c *Container) ID() string                     { return c.spec.ID }
func (c *Container) InnerDimensions() Dimensions    { return c.spec.InnerDimensions }
func (c *Container) OuterDimensions() *Dimensions   { return copyDimensions(c.spec.OuterDimensions) }
func (c *Container) TareWeight() units.Weight       { return c.spec.TareWeight }
func (c *Container) MaxPayload() *units.Weight      { return copyWeight(c.spec.MaxPayload) }
func (c *Container) CostMinor() int64               { return c.spec.CostMinor }
func (c *Container) RateTable() *RateTable          { return c.spec.RateTable }
func (c *Container) Quantity() *int64               { return copyInt64(c.spec.Quantity) }
func (c *Container) Obstacles() []Obstacle          { return append([]Obstacle(nil), c.spec.Obstacles...) }
func (c *Container) Tags() TagSet                   { return c.tags }
func (c *Container) MaxItems() *int64               { return copyInt64(c.spec.MaxItems) }
func (c *Container) VoidFillReserveRatio() float64  { return c.spec.VoidFillReserveRatio }
func (c *Container) Metadata() interface{}          { return c.spec.Metadata }
func (c *Container) MaxStackDensity() *units.Weight { return copyWeight(c.spec.MaxStackDensity) }
func (c *Container) Axles() *[2]Axle                { return copyAxles(c.spec.Axles) }

// IsFlatBag reports whether the container is a flat bag.
func (c *Container) IsFlatBag() bool { return c.spec.DeformableBoundary != "" }

// DeformableBoundary is the boundary kind, empty for a rigid container.
func (c *Container) DeformableBoundary() string { return c.spec.DeformableBoundary }

// MadeToMeasure is the box machine, or nil for a declared container.
func (c *Container) MadeToMeasure() *MadeToMeasure { return c.spec.MadeToMeasure }

// WithEnvelope is this machine's container solved inside one rung: same id, everything else
// unchanged. O(1).
func (c *Container) WithEnvelope(rung [3]int64) *Container {
	solved := *c
	solved.spec.InnerDimensions = MustDimensions(rung[0], rung[1], rung[2])
	return &solved
}

// Fabricate is the box cut for an achieved extent: this container with its size, outer size,
// price and tare replaced. Every placement lies inside achieved and grid never rounds below it
// or past the maximum, so containment needs no check. O(1).
func (c *Container) Fabricate(achieved [3]int64) *Container {
	machine := c.spec.MadeToMeasure
	var sides, outer [3]int64
	for axis := range sides {
		sides[axis] = machine.grid(axis, achieved[axis])
		outer[axis] = sides[axis] + machine.outerAllowance[axis]
	}
	area := SurfaceArea(sides)
	cost := BoxCostMinorFor(machine.costPerSquareMetreMinor, c.spec.CostMinor, sides)
	tare := PerSquareMetre(machine.tarePerSquareMetre, area)
	tare.Add(tare, big.NewInt(c.spec.TareWeight.Ticks()))
	fabricated := *c
	fabricated.spec.InnerDimensions = MustDimensions(sides[0], sides[1], sides[2])
	outerDimensions := MustDimensions(outer[0], outer[1], outer[2])
	fabricated.spec.OuterDimensions = &outerDimensions
	fabricated.spec.CostMinor = exactInt64(cost)
	fabricated.spec.TareWeight = units.MustWeight(exactInt64(tare))
	return &fabricated
}

func exactInt64(value *big.Int) int64 {
	if !value.IsInt64() {
		panic(ints.Overflow{Operation: "narrowing"})
	}
	return value.Int64()
}

// AccessDirections are the container's doors in canonical order; empty when none are stated.
func (c *Container) AccessDirections() []string {
	return append([]string(nil), c.spec.AccessDirections...)
}

// WithPreloaded is this container seeded with placements already inside it. O(p).
func (c *Container) WithPreloaded(placements []Placement) *Container {
	seeded := *c
	seeded.preloaded = append([]Placement(nil), placements...)
	seeded.base = c.WithoutPreloaded()
	return &seeded
}

// WithoutPreloaded is the request's container this one was seeded from, or itself.
func (c *Container) WithoutPreloaded() *Container {
	if c.base != nil {
		return c.base
	}
	return c
}

// Preloaded are the placements the container starts with; empty unless seeded.
func (c *Container) Preloaded() []Placement { return append([]Placement(nil), c.preloaded...) }

// HasPreloaded reports whether the container starts with placements.
func (c *Container) HasPreloaded() bool { return len(c.preloaded) > 0 }

// TagLimitNames are the limited tags in ascending order.
func (c *Container) TagLimitNames() []string { return append([]string(nil), c.tagLimitNames...) }

// TagLimit is the limit for a tag, if one is set.
func (c *Container) TagLimit(tag string) (int64, bool) {
	limit, ok := c.spec.TagLimits[tag]
	return limit, ok
}

// EffectiveOuterDimensions is the outer box, or the inner one when none was declared.
func (c *Container) EffectiveOuterDimensions() Dimensions {
	if c.spec.OuterDimensions != nil {
		return *c.spec.OuterDimensions
	}
	return c.spec.InnerDimensions
}
