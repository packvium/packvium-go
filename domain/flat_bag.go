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
// b + c <= W + G, and G = 0 is the flat bag.
//
// A bottom gusset is one panel of depth K folded into the closed end: the loop along the bag
// runs front, bottom, back, 2L + K, so the length sum becomes 2(a + c) <= 2L + K, doubled to
// stay in integers. A gusseted bag with a bottom gusset may stand on it (orientation
// "standing"): the solving frame is then W x H x L, the floor is the opened bottom, and the
// same two loops go round other axes, a + b <= W + G across and 2(b + c) <= 2L + K along.
// Girth holds the two loops for either frame.

// FlatBag is the flat deformable boundary kind.
const FlatBag = "flat_bag"

// GussetedBag is the deformable boundary kind with side gussets.
const GussetedBag = "gusseted_bag"

// DeformableBoundaryKinds are the kinds a container may declare.
var DeformableBoundaryKinds = []string{FlatBag, GussetedBag}

// BagFlat and BagStanding are the orientations a gusseted bag may declare; BagFlat is the
// default, and only a bag with a bottom gusset may stand.
const (
	BagFlat     = "flat"
	BagStanding = "standing"
)

// BagOrientations are the orientations a gusseted bag may declare.
var BagOrientations = []string{BagFlat, BagStanding}

// Girth is the two loops of film round a bag's package, as axis pairs of the solving frame.
// Along is the loop down the length (2L + K, compared against the doubled sum of its two
// extents), Across the loop round the width (W + G, against their plain sum). Lying flat they
// are (x, z) and (y, z); standing, (y, z) and (x, y).
type Girth struct {
	Along       [2]int
	AlongLimit  int64
	Across      [2]int
	AcrossLimit int64
}

// GirthFor is the loops of a bag declared length x width with the two gusset depths, 0 where
// none is declared, in its flat or standing frame. O(1).
func GirthFor(length, width, sideGusset, bottomGusset int64, standing bool) Girth {
	if standing {
		return Girth{[2]int{1, 2}, 2*length + bottomGusset, [2]int{0, 1}, width + sideGusset}
	}
	return Girth{[2]int{0, 2}, 2*length + bottomGusset, [2]int{1, 2}, width + sideGusset}
}

// Admits reports whether a package of extents (a, b, c) passes both loops. The rigid boundary
// is the caller's own check. O(1); the extents lie inside the admitted frame, so no sum
// overflows.
func (g Girth) Admits(extent [3]int64) bool {
	return 2*(extent[g.Along[0]]+extent[g.Along[1]]) <= g.AlongLimit &&
		extent[g.Across[0]]+extent[g.Across[1]] <= g.AcrossLimit
}

// FitsGirthAlone reports whether one box of these dimensions, alone at the origin of the
// frame inner, fits a bag with these loops. O(1).
func FitsGirthAlone(inner, dimensions Dimensions, girth Girth) bool {
	return dimensions.FitsInside(inner) && girth.Admits(Triple(dimensions))
}

// GirthAdmits reports whether a package of extents (a, b, c) passes both girth inequalities
// of a flat bag. The rigid boundary is the caller's own check. O(1); a, b and c lie inside
// the bag, so the sums cannot overflow.
func GirthAdmits(inner Dimensions, a, b, c int64) bool {
	return GirthAdmitsWithGusset(inner, a, b, c, 0)
}

// GirthAdmitsWithGusset is GirthAdmits for a bag whose side gusset is gusset ticks deep, 0
// for a flat bag: the width sum is b + c <= W + G. O(1); G is at most W, so no sum overflows.
func GirthAdmitsWithGusset(inner Dimensions, a, b, c, gusset int64) bool {
	return GirthFor(inner.Length().Ticks(), inner.Width().Ticks(), gusset, 0, false).Admits([3]int64{a, b, c})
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
