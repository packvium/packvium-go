package domain

import (
	"github.com/packvium/packvium-go/internal/ints"
	"github.com/packvium/packvium-go/units"
)

// Pallet overhang. A container with an OverhangLimit (l, w) is a deck L x W, its inner
// dimensions, that a load may overhang by at most l past each end and w past each side. Every
// solver packs the solving frame (L + 2l) x (W + 2w) x H, whose origin is the corner of the
// overhang zone, so the deck lies on [l, l + L] x [w, w + W] and every coordinate stays
// non-negative. Only the deck carries weight: a placement on the floor rests on its overlap
// with the deck, which minimum_support_ratio and the centre-of-gravity rule judge exactly as
// they judge a supporting box. The packed pallet is billed and handed up at the size it
// reached. Exact integers throughout.

// OverhangLimit is how far a load may pass the deck edge, per end along the length and per
// side along the width. Zero forbids overhang on that axis; it is not the field being absent.
type OverhangLimit struct {
	length, width units.Length
}

// NewOverhangLimit is a limit of length past each end and width past each side.
func NewOverhangLimit(length, width units.Length) OverhangLimit {
	return OverhangLimit{length, width}
}

func (o OverhangLimit) Length() units.Length { return o.length }
func (o OverhangLimit) Width() units.Length  { return o.width }

// Deck is the weight-bearing footprint inside a solving frame, in frame ticks.
type Deck struct {
	X, Y, Length, Width int64
}

// X2 is the deck's far edge along the length.
func (d Deck) X2() int64 { return d.X + d.Length }

// Y2 is the deck's far edge along the width.
func (d Deck) Y2() int64 { return d.Y + d.Width }

// AsBox is the deck as a one-tick slab under the floor: only its footprint is ever read.
func (d Deck) AsBox() Box {
	return NewBox(Point{d.X, d.Y, 0}, MustDimensions(d.Length, d.Width, 1))
}

// ContactArea is the area of a floor placement's footprint that rests on the deck. O(1).
func (d Deck) ContactArea(box Box) Area {
	dx := ints.Min(box.X2(), d.X2()) - ints.Max(box.Origin().X(), d.X)
	dy := ints.Min(box.Y2(), d.Y2()) - ints.Max(box.Origin().Y(), d.Y)
	if dx <= 0 || dy <= 0 {
		return AreaOf(0, 0)
	}
	return AreaOf(dx, dy)
}

// FloorSupportRatio is the support ratio a placement on the floor reports: whole without a
// deck, else the share of its base on the deck.
func FloorSupportRatio(deck *Deck, box Box) float64 {
	if deck == nil {
		return 1
	}
	return deck.ContactArea(box).Ratio(box.Dimensions().ExactBaseArea())
}

// OverhangUsed is how far the boxes pass the deck in total along each axis: both ends, then
// both sides. O(p); (0, 0) for none.
func (d Deck) OverhangUsed(boxes []Box) (int64, int64) {
	lowX, lowY, highX, highY := d.X, d.Y, d.X2(), d.Y2()
	for _, box := range boxes {
		lowX, lowY = ints.Min(lowX, box.Origin().X()), ints.Min(lowY, box.Origin().Y())
		highX, highY = ints.Max(highX, box.X2()), ints.Max(highY, box.Y2())
	}
	return (d.X - lowX) + (highX - d.X2()), (d.Y - lowY) + (highY - d.Y2())
}

// CentringOffset is the shift that seats a frame trial's load with the least overhang. Per
// axis: flush with the deck's near edge when the load is no longer than the deck, else
// centred on the deck with an odd tick past the far edge. The load stays inside the frame,
// since its span is at most the deck plus both allowances. O(p); (0, 0) for none.
func (d Deck) CentringOffset(boxes []Box) (int64, int64) {
	if len(boxes) == 0 {
		return 0, 0
	}
	lowX, lowY, highX, highY := boxes[0].Origin().X(), boxes[0].Origin().Y(), boxes[0].X2(), boxes[0].Y2()
	for _, box := range boxes[1:] {
		lowX, lowY = ints.Min(lowX, box.Origin().X()), ints.Min(lowY, box.Origin().Y())
		highX, highY = ints.Max(highX, box.X2()), ints.Max(highY, box.Y2())
	}
	return seat(d.X, d.Length, lowX, highX), seat(d.Y, d.Width, lowY, highY)
}

func seat(start, length, low, high int64) int64 {
	span := high - low
	target := start
	if span > length {
		target = start - (span-length)/2
	}
	return target - low
}

// palletAchieved is the deck grown by the overhang used, at the load's height. O(p).
func palletAchieved(deck Deck, boxes []Box) Dimensions {
	overX, overY := deck.OverhangUsed(boxes)
	height := int64(0)
	for _, box := range boxes {
		height = ints.Max(height, box.Z2())
	}
	return MustDimensions(deck.Length+overX, deck.Width+overY, height)
}

// PalletBilledDimensions is, per horizontal axis, the larger of the declared footprint (outer
// if stated) and the deck grown by the overhang used; the declared height. An outer margin is
// not positioned against the deck, so it is never added to the overhang. O(p).
func PalletBilledDimensions(container *Container, deck Deck, boxes []Box) Dimensions {
	base := MustDimensions(deck.Length, deck.Width, container.spec.InnerDimensions.Height().Ticks())
	if container.spec.OuterDimensions != nil {
		base = *container.spec.OuterDimensions
	}
	overX, overY := deck.OverhangUsed(boxes)
	return MustDimensions(ints.Max(base.Length().Ticks(), deck.Length+overX),
		ints.Max(base.Width().Ticks(), deck.Width+overY), base.Height().Ticks())
}

// SolvingFrame is the container every solver packs: a standing bag turned to its W x H x L
// frame, a pallet with a limit widened to the frame carrying its deck, else itself. A frame
// is marked as one, so a second call returns it unchanged. O(1).
func (c *Container) SolvingFrame() *Container {
	if c.spec.BagOrientation == BagStanding && !c.upright {
		inner := c.spec.InnerDimensions
		frame := *c
		frame.spec.InnerDimensions = MustDimensions(inner.Width().Ticks(), inner.Height().Ticks(), inner.Length().Ticks())
		frame.upright = true
		return &frame
	}
	limit := c.spec.PalletOverhangLimit
	if limit == nil {
		return c
	}
	inner := c.spec.InnerDimensions
	overX, overY := limit.length.Ticks(), limit.width.Ticks()
	frame := *c
	frame.spec.InnerDimensions = MustDimensions(inner.Length().Ticks()+2*overX, inner.Width().Ticks()+2*overY,
		inner.Height().Ticks())
	frame.spec.PalletOverhangLimit = nil
	frame.deck = &Deck{overX, overY, inner.Length().Ticks(), inner.Width().Ticks()}
	return &frame
}

// DeckAlone is a solving frame's container as declared, without the overhang zone: the rung
// a pallet trial packs first. O(1).
func (c *Container) DeckAlone() *Container {
	alone := *c
	alone.spec.InnerDimensions = MustDimensions(c.deck.Length, c.deck.Width, c.spec.InnerDimensions.Height().Ticks())
	alone.deck = nil
	return &alone
}

// Deck is the weight-bearing deck inside a solving frame, or nil for any other container.
func (c *Container) Deck() *Deck {
	if c.deck == nil {
		return nil
	}
	deck := *c.deck
	return &deck
}

// PalletOverhangLimit is how far a load may pass the deck, or nil when the container states
// no limit (a solving frame states none).
func (c *Container) PalletOverhangLimit() *OverhangLimit {
	if c.spec.PalletOverhangLimit == nil {
		return nil
	}
	limit := *c.spec.PalletOverhangLimit
	return &limit
}

// DeclaredInner is the inner size the caller declared: a solving frame's deck, a standing
// bag's frame turned back to L x W x H, else the inner dimensions.
func (c *Container) DeclaredInner() Dimensions {
	if c.upright {
		inner := c.spec.InnerDimensions
		return MustDimensions(inner.Height().Ticks(), inner.Length().Ticks(), inner.Width().Ticks())
	}
	if c.deck == nil {
		return c.spec.InnerDimensions
	}
	return MustDimensions(c.deck.Length, c.deck.Width, c.spec.InnerDimensions.Height().Ticks())
}

// SideGussetDepth is a gusseted bag's side gusset depth, or nil for any other container.
func (c *Container) SideGussetDepth() *units.Length { return copyLength(c.spec.SideGussetDepth) }

// SideGussetTicks is the gusset depth G in ticks; 0 for a flat bag and every rigid container.
func (c *Container) SideGussetTicks() int64 {
	if c.spec.SideGussetDepth == nil {
		return 0
	}
	return c.spec.SideGussetDepth.Ticks()
}

// BottomGussetDepth is a gusseted bag's bottom gusset depth, or nil where none is declared.
func (c *Container) BottomGussetDepth() *units.Length { return copyLength(c.spec.BottomGussetDepth) }

// BottomGussetTicks is the bottom gusset depth K in ticks; 0 where none is declared.
func (c *Container) BottomGussetTicks() int64 {
	if c.spec.BottomGussetDepth == nil {
		return 0
	}
	return c.spec.BottomGussetDepth.Ticks()
}

// BagOrientation is BagFlat or BagStanding; BagFlat for every container but a standing bag.
func (c *Container) BagOrientation() string { return c.spec.BagOrientation }

// IsUprightFrame reports whether this is a standing bag's solving frame, whose inner
// dimensions are the W x H x L frame.
func (c *Container) IsUprightFrame() bool { return c.upright }

// Girth is a bag's two loops in the frame it is packed in; nil for a rigid container. O(1).
func (c *Container) Girth() *Girth {
	if c.spec.DeformableBoundary == "" {
		return nil
	}
	declared := c.DeclaredInner()
	girth := GirthFor(declared.Length().Ticks(), declared.Width().Ticks(), c.SideGussetTicks(),
		c.BottomGussetTicks(), c.upright)
	return &girth
}
