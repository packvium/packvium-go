package domain

import "fmt"

// FixedPlacement is an item already in a known place before the solve: loaded, or locked
// there. It is addressed by container type and instance rather than by a result's container
// index, which does not exist until the solve finishes. Position is the physical origin, as a
// result reports it, so a result placement can be fixed by quoting it.
type FixedPlacement struct {
	itemID            string
	containerID       string
	position          Point
	rotation          Rotation
	containerInstance int64
	// placementID optionally restates the id its result placement will carry; "" is absent.
	placementID *string
}

// NewFixedPlacement is a placement as given; it never fails. Every rule on its fields
// (instances count from 1, ids are non-empty) is checked where the placement sits in a request,
// by Packer.PackWithFixedPlacements, with the JSON path's refusal and pointer. The error stays
// so no 1.x caller breaks.
func NewFixedPlacement(itemID, containerID string, position Point, rotation Rotation,
	containerInstance int64) (FixedPlacement, error) {
	return FixedPlacement{itemID, containerID, position, rotation, containerInstance, nil}, nil
}

// WithPlacementID is the same fixed placement restating the placement_id its result placement
// will carry. The request refuses it unless it equals DerivedPlacementID, at its own pointer.
func (f FixedPlacement) WithPlacementID(id string) FixedPlacement {
	f.placementID = &id
	return f
}

// PlacementID is the restated id, or nil when the placement states none.
func (f FixedPlacement) PlacementID() *string { return copyString(f.placementID) }

// DerivedPlacementID is the id the placement's result placement carries.
func (f FixedPlacement) DerivedPlacementID() string {
	return PlacementID(f.PackedContainerID(), f.position, f.itemID, f.rotation)
}

func (f FixedPlacement) ItemID() string           { return f.itemID }
func (f FixedPlacement) ContainerID() string      { return f.containerID }
func (f FixedPlacement) Position() Point          { return f.position }
func (f FixedPlacement) Rotation() Rotation       { return f.rotation }
func (f FixedPlacement) ContainerInstance() int64 { return f.containerInstance }

// PackedContainerID is the id the packed container holding it reports, e.g. "box#1".
func (f FixedPlacement) PackedContainerID() string {
	return fmt.Sprintf("%s#%d", f.containerID, f.containerInstance)
}
