package domain

// The flat-bag girth rule.
//
// A flat_bag container is two sheets of usable flat size L x W filled to at most thickness H,
// its inner dimensions. With a, b and c the largest envelope x2, y2 and z2 over its
// placements, measured from the container origin, a packing is admitted only when the
// ordinary boundary holds and a + c <= L and b + c <= W: a loop of film round the package's
// cross-section is at least as long as that section's perimeter. The extents only grow as
// boxes are added, so a verdict reached for a candidate never flips when more items follow.
//
// A gusseted_bag has side gussets of depth G folded into each long edge: the tube round the
// package's y-z section is 2(W + G) long instead of 2W, so the width sum becomes
// b + c <= W + G. The length sum is unchanged, and G = 0 is the flat bag.

// FlatBag is the flat deformable boundary kind.
const FlatBag = "flat_bag"

// GussetedBag is the deformable boundary kind with side gussets.
const GussetedBag = "gusseted_bag"

// DeformableBoundaryKinds are the kinds a container may declare.
var DeformableBoundaryKinds = []string{FlatBag, GussetedBag}

// GirthAdmits reports whether a package of extents (a, b, c) passes both girth inequalities
// of a flat bag. The rigid boundary is the caller's own check. O(1); a, b and c lie inside
// the bag, so the sums cannot overflow.
func GirthAdmits(inner Dimensions, a, b, c int64) bool {
	return GirthAdmitsWithGusset(inner, a, b, c, 0)
}

// GirthAdmitsWithGusset is GirthAdmits for a bag whose side gusset is gusset ticks deep, 0
// for a flat bag: the width sum is b + c <= W + G. O(1); G is at most W, so no sum overflows.
func GirthAdmitsWithGusset(inner Dimensions, a, b, c, gusset int64) bool {
	return a+c <= inner.Length().Ticks() && b+c <= inner.Width().Ticks()+gusset
}

// FitsFlatBagAlone reports whether one box of these dimensions, alone at the origin, fits a
// flat bag.
func FitsFlatBagAlone(inner, dimensions Dimensions) bool {
	return FitsBagAlone(inner, dimensions, 0)
}

// FitsBagAlone is FitsFlatBagAlone for a bag whose side gusset is gusset ticks deep.
func FitsBagAlone(inner, dimensions Dimensions, gusset int64) bool {
	return dimensions.FitsInside(inner) && GirthAdmitsWithGusset(inner, dimensions.Length().Ticks(),
		dimensions.Width().Ticks(), dimensions.Height().Ticks(), gusset)
}

// Extent is (max x2, max y2, max z2) over the envelopes of placements, zero for none. O(p).
func Extent(placements []Placement) [3]int64 {
	var extent [3]int64
	for _, placement := range placements {
		box := placement.EnvelopeBox()
		if box.X2() > extent[0] {
			extent[0] = box.X2()
		}
		if box.Y2() > extent[1] {
			extent[1] = box.Y2()
		}
		if box.Z2() > extent[2] {
			extent[2] = box.Z2()
		}
	}
	return extent
}
