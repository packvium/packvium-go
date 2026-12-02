package domain

import (
	"fmt"
	"math/big"
	"sort"

	"github.com/packvium/packvium-go/compression"
	"github.com/packvium/packvium-go/internal/ints"
)

// IsValidNesting reports whether a and b are exactly the nested-column relationship
// nesting_height describes: the same item type, the same footprint, one sunk into the other
// by precisely the declared nesting height.
func IsValidNesting(a, b Placement) bool {
	if a.instance.item.ID() != b.instance.item.ID() || a.instance.item.spec.NestingHeight == nil {
		return false
	}
	nesting := a.instance.item.spec.NestingHeight.Ticks()
	boxA, boxB := a.EnvelopeBox(), b.EnvelopeBox()
	if boxA.origin.x != boxB.origin.x || boxA.origin.y != boxB.origin.y || boxA.X2() != boxB.X2() || boxA.Y2() != boxB.Y2() {
		return false
	}
	low, high := boxA, boxB
	if boxA.origin.z > boxB.origin.z {
		low, high = boxB, boxA
	}
	if low.origin.z == high.origin.z {
		return false
	}
	return low.Z2()-high.origin.z == nesting
}

// ColumnLayerZ is the bottom of layer `layer` in a column of identical envelopes `height` tall
// that each sink `nesting` into the one beneath. Only a directly adjacent pair may overlap, so
// once 2 x nesting passes the height a third copy sunk into the second would reach into the
// first: the column then nests in pairs, the second sinking into the first and the third
// resting on the pair. O(1).
func ColumnLayerZ(layer, height, nesting int64) int64 {
	if 2*nesting <= height {
		return layer * (height - nesting)
	}
	return layer/2*(2*height-nesting) + layer%2*(height-nesting)
}

// ColumnLayers is how many layers ColumnLayerZ fits under room. O(1).
func ColumnLayers(room, height, nesting int64) int64 {
	if room < height {
		return 0
	}
	if 2*nesting <= height {
		return (room-height)/(height-nesting) + 1
	}
	pairs, rest := room/(2*height-nesting), room%(2*height-nesting)
	if rest >= height {
		return 2*pairs + 1
	}
	return 2 * pairs
}

// NestedOverlap is the physical space a valid nesting pair shares. The envelopes sink by the
// nesting height, so under a clearance the items themselves overlap by twice the clearance
// less, over their own footprint rather than the envelope's; counting the envelope's overlap
// could pass a narrow item's own volume. Equal to nesting height x base area with no
// clearance. O(1).
func NestedOverlap(lower, upper Placement) *big.Int {
	a, b := lower.Box(), upper.Box()
	height := ints.Min(a.Z2(), b.Z2()) - ints.Max(a.origin.z, b.origin.z)
	if height <= 0 {
		return new(big.Int)
	}
	area := a.ExactOverlapAreaXY(b).Big()
	return area.Mul(area, big.NewInt(height))
}

// nestingOverlapVolume is the double-counted volume between adjacent nested layers. Grouped
// by (item, footprint) and checked only against the immediate z-neighbour: O(n log n).
func nestingOverlapVolume(placements []Placement) *big.Int {
	groups := map[string][]Placement{}
	var order []string
	for _, placement := range placements {
		if placement.instance.item.spec.NestingHeight == nil {
			continue
		}
		box := placement.EnvelopeBox()
		key := fmt.Sprintf("%s|%d,%d,%d,%d", placement.instance.item.ID(), box.origin.x, box.origin.y, box.X2(), box.Y2())
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], placement)
	}
	overlap := new(big.Int)
	for _, key := range order {
		group := groups[key]
		if len(group) < 2 {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool { return group[i].envelopeOrigin.z < group[j].envelopeOrigin.z })
		for index := 0; index+1 < len(group); index++ {
			lower := group[index]
			if IsValidNesting(lower, group[index+1]) {
				overlap.Add(overlap, NestedOverlap(lower, group[index+1]))
			}
		}
	}
	return overlap
}

// ItemOccupiedVolume is the volume OccupiedVolume counts for this item before it is placed,
// in any orientation: a hull its authored solid (a proper rotation keeps it, so one
// orientation answers for all six through the memoised shape, O(1) after the first call),
// anything else its declared box. A compressible item keeps its box: collision and support
// use the uncompressed box, so declared volumes stay additive.
func ItemOccupiedVolume(instance ItemInstance) *big.Int {
	item := instance.item
	if item.spec.ShapeType != ConvexHull {
		return item.spec.Dimensions.Volume()
	}
	shape, err := item.HullShape(LWH)
	if err != nil {
		panic(err)
	}
	return shape.Volume().Big()
}

// OccupiedVolume is the space one placement actually takes: its hull for a convex_hull item,
// its compressed height for a compressible one, otherwise its box.
func OccupiedVolume(placement Placement) *big.Int {
	item := placement.instance.item
	if item.spec.ShapeType == ConvexHull {
		shape, err := item.HullShape(placement.rotation)
		if err != nil {
			panic(err)
		}
		return shape.Volume().Big()
	}
	if item.spec.MaxCompressionPressureKPA == nil {
		return placement.dimensions.Volume()
	}
	limit := *item.spec.MaxCompressionPressureKPA
	dimensions := placement.dimensions
	footprint := dimensions.ExactBaseArea().Big()
	pressure, err := compression.AppliedPressure(placement.topLoad, footprint)
	if err != nil {
		panic(err)
	}
	// A crushed item has no meaningful occupied volume, and the arrangement is already
	// invalid; reporting the uncompressed figure keeps that a reported issue.
	if pressure.ExceedsKPA(limit) {
		return dimensions.Volume()
	}
	ratio := int64(0)
	if item.spec.CompressionRatioPPM != nil {
		ratio = *item.spec.CompressionRatioPPM
	}
	height, err := compression.EffectiveHeightTicks(dimensions.height.Ticks(), ratio, limit, pressure)
	if err != nil {
		panic(err)
	}
	return footprint.Mul(footprint, big.NewInt(height))
}

// UsedVolume is the physical volume occupied by placements, nesting overlap removed.
// O(n log n).
func UsedVolume(placements []Placement) *big.Int {
	total := new(big.Int)
	for _, placement := range placements {
		total.Add(total, OccupiedVolume(placement))
	}
	return total.Sub(total, nestingOverlapVolume(placements))
}

// UsedVolumeDelta is the exact volume added by appending placement: O(1) without nesting,
// one O(n) scan with it.
func UsedVolumeDelta(placements []Placement, placement Placement) *big.Int {
	if placement.instance.item.spec.NestingHeight == nil {
		return OccupiedVolume(placement)
	}
	overlap := new(big.Int)
	for _, existing := range placements {
		if IsValidNesting(existing, placement) {
			overlap.Add(overlap, NestedOverlap(existing, placement))
		}
	}
	return new(big.Int).Sub(placement.dimensions.Volume(), overlap)
}
