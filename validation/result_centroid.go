package validation

import (
	"math/big"
	"sort"
)

// planePoint is a point of the base plane, in doubled ticks.
type planePoint [2]*big.Int

// hullCross is the z component of (a - o) x (b - o): positive for a left turn.
func hullCross(o, a, b planePoint) *big.Int {
	return sub(mul(sub(a[0], o[0]), sub(b[1], o[1])), mul(sub(a[1], o[1]), sub(b[0], o[0])))
}

// contactCorners are the corners of each surface's overlap with the envelope's base, doubled so
// the centroid is an integer for odd extents, without repeats and in (x, y) order.
func contactCorners(envelope cuboid, surfaces []cuboid) []planePoint {
	seen := map[string]bool{}
	var points []planePoint
	for _, surface := range surfaces {
		for _, x := range []*big.Int{maxInt(envelope.x, surface.x), minInt(envelope.x2, surface.x2)} {
			for _, y := range []*big.Int{maxInt(envelope.y, surface.y), minInt(envelope.y2, surface.y2)} {
				point := planePoint{mul(bi(2), x), mul(bi(2), y)}
				if key := point[0].String() + "," + point[1].String(); !seen[key] {
					seen[key] = true
					points = append(points, point)
				}
			}
		}
	}
	sort.Slice(points, func(i, j int) bool {
		if order := points[i][0].Cmp(points[j][0]); order != 0 {
			return order < 0
		}
		return points[i][1].Cmp(points[j][1]) < 0
	})
	return points
}

// monotoneChain is one chain of Andrew's monotone chain over points in the order given.
func monotoneChain(points []planePoint) []planePoint {
	var chain []planePoint
	for _, point := range points {
		for len(chain) >= 2 && hullCross(chain[len(chain)-2], chain[len(chain)-1], point).Sign() <= 0 {
			chain = chain[:len(chain)-1]
		}
		chain = append(chain, point)
	}
	return chain
}

// centroidSupported is whether the base centroid lies in the convex hull of the contact areas:
// the rule the searches apply once a support ratio is enforced, reached only at or below half
// the base, where it can refuse. The corners come four to a positive-area overlap, so the hull
// is empty or has at least three vertices. O(s log s) time and O(s) space for s supporters.
func centroidSupported(envelope cuboid, surfaces []cuboid) bool {
	points := contactCorners(envelope, surfaces)
	reversed := make([]planePoint, len(points))
	for index, point := range points {
		reversed[len(points)-1-index] = point
	}
	lower, upper := monotoneChain(points), monotoneChain(reversed)
	if len(lower) == 0 {
		return false
	}
	hull := append(append([]planePoint{}, lower[:len(lower)-1]...), upper[:len(upper)-1]...)
	if len(hull) == 0 {
		return false
	}
	centroid := planePoint{add(envelope.x, envelope.x2), add(envelope.y, envelope.y2)}
	for index := range hull {
		if hullCross(hull[index], hull[(index+1)%len(hull)], centroid).Sign() < 0 {
			return false
		}
	}
	return true
}
