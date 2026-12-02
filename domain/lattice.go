package domain

import (
	"errors"
	"math/big"

	"github.com/packvium/packvium-go/internal/ints"
)

// LatticeSummary is the compact, O(1)-to-build description of one regular-lattice run. Expand
// reconstructs the exact placements the per-item loop would have built, so the compact form
// never loses information. Only used for items without a nesting height.
type LatticeSummary struct {
	ItemType       string
	Rotation       Rotation
	Physical       Dimensions
	Envelope       Dimensions
	NX, NY         int64
	LayerStep      int64
	ClearanceTicks int64
	Count          int64
	WeightTicks    int64
}

// NewLatticeSummary refuses an empty or zero-capacity lattice.
func NewLatticeSummary(summary LatticeSummary) (*LatticeSummary, error) {
	if summary.Count <= 0 {
		return nil, errors.New("a lattice summary must describe at least one placed instance")
	}
	if summary.NX <= 0 || summary.NY <= 0 {
		return nil, errors.New("a lattice summary requires positive per-axis capacity")
	}
	return &summary, nil
}

// perLayer is NX x NY, exactly: 1-tick items under a kilometre floor give more cells per
// layer than an int64 counts.
func (l *LatticeSummary) perLayer() *big.Int {
	return new(big.Int).Mul(big.NewInt(l.NX), big.NewInt(l.NY))
}

// FullLayers is how many layers the lattice fills completely.
func (l *LatticeSummary) FullLayers() int64 {
	return new(big.Int).Quo(big.NewInt(l.Count), l.perLayer()).Int64()
}

// Remainder is how many items the partial top layer holds.
func (l *LatticeSummary) Remainder() int64 {
	return new(big.Int).Rem(big.NewInt(l.Count), l.perLayer()).Int64()
}

// LayersUsed counts a partial top layer as one.
func (l *LatticeSummary) LayersUsed() int64 {
	if l.Remainder() > 0 {
		return l.FullLayers() + 1
	}
	return l.FullLayers()
}

// TotalWeightTicks is the lattice's weight; the request's weight ceiling keeps it an int64.
func (l *LatticeSummary) TotalWeightTicks() int64 { return ints.MulExact(l.Count, l.WeightTicks) }

// UsedVolume is a plain per-item volume sum: no nesting term applies.
func (l *LatticeSummary) UsedVolume() *big.Int {
	return new(big.Int).Mul(big.NewInt(l.Count), l.Physical.Volume())
}

// MaxZTicks is the topmost placed item's envelope z2.
func (l *LatticeSummary) MaxZTicks() int64 {
	return ints.AddExact(ints.MulExact(l.LayersUsed()-1, l.LayerStep), l.Envelope.height.Ticks())
}

// triangular is n(n - 1)/2, exactly.
func triangular(n int64) *big.Int {
	product := new(big.Int).Mul(big.NewInt(n), big.NewInt(n-1))
	return product.Rsh(product, 1)
}

// CentreOfMassOffsetPPM is the closed form of CentreOfMassOffsetPPM for a uniform lattice that
// fills x fastest, then y, then z, in exact integers: the index sums of a wide lattice pass
// 64 bits long before its coordinates do. O(1).
func (l *LatticeSummary) CentreOfMassOffsetPPM(innerLength, innerWidth int64) int64 {
	if l.WeightTicks == 0 || l.Count == 0 {
		return 0
	}
	fullLayers, remainder := big.NewInt(l.FullLayers()), l.Remainder()
	rowsInPartial, extraColumns := big.NewInt(remainder/l.NX), big.NewInt(remainder%l.NX)
	nx, ny := big.NewInt(l.NX), big.NewInt(l.NY)
	sumX := bigSum(bigProduct(fullLayers, ny, triangular(l.NX)), bigProduct(rowsInPartial, triangular(l.NX)),
		triangular(remainder%l.NX))
	sumY := bigSum(bigProduct(fullLayers, nx, triangular(l.NY)), bigProduct(nx, triangular(remainder/l.NX)),
		bigProduct(extraColumns, rowsInPartial))
	weight := big.NewInt(l.WeightTicks)
	doubledX := bigProduct(weight, l.doubledAxisSum(l.Envelope.length.Ticks(), sumX, l.Physical.length.Ticks()))
	doubledY := bigProduct(weight, l.doubledAxisSum(l.Envelope.width.Ticks(), sumY, l.Physical.width.Ticks()))
	total := big.NewInt(l.TotalWeightTicks())
	return ints.Max(axisOffsetPPM(doubledX, total, innerLength), axisOffsetPPM(doubledY, total, innerWidth))
}

// doubledAxisSum is 2 x step x indexSum + count x (2 x clearance + dimension).
func (l *LatticeSummary) doubledAxisSum(step int64, indexSum *big.Int, dimension int64) *big.Int {
	return bigSum(bigProduct(big.NewInt(2), big.NewInt(step), indexSum),
		bigProduct(big.NewInt(l.Count), big.NewInt(2*l.ClearanceTicks+dimension)))
}

func bigProduct(first *big.Int, rest ...*big.Int) *big.Int {
	product := new(big.Int).Set(first)
	for _, factor := range rest {
		product.Mul(product, factor)
	}
	return product
}

func bigSum(first *big.Int, rest ...*big.Int) *big.Int {
	sum := new(big.Int).Set(first)
	for _, term := range rest {
		sum.Add(sum, term)
	}
	return sum
}

// Expand is the exact placement list the per-item loop would have produced from
// items[0:count]. O(count).
func (l *LatticeSummary) Expand(items []ItemInstance) []Placement {
	out := make([]Placement, 0, l.Count)
	for index := int64(0); index < l.Count; index++ {
		x, y, z := index%l.NX, (index/l.NX)%l.NY, LatticeLayer(index, l.NX, l.NY)
		point := Point{x * l.Envelope.length.Ticks(), y * l.Envelope.width.Ticks(), z * l.LayerStep}
		position := Point{point.x + l.ClearanceTicks, point.y + l.ClearanceTicks, point.z + l.ClearanceTicks}
		out = append(out, NewPlacement(items[index], position, l.Rotation, l.Physical, point, l.Envelope, 1.0))
	}
	return out
}

// LatticeLayer is index / (nx x ny) without a product past int64: index is an item count, so a
// layer wider than it puts the item in layer 0. O(1).
func LatticeLayer(index, nx, ny int64) int64 {
	if nx > index/ny {
		return 0
	}
	return index / (nx * ny)
}
