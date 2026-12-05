package domain

import "github.com/packvium/packvium-go/internal/canonicaljson"

// PlacementID is a placement's cross-language id: the RFC 8785 canonical JSON text of
// [container id, x, y, z, item type, orientation], with the physical position in ticks. Two
// valid placements never share that tuple, since the same solid in the same place would
// coincide, and canonical JSON spells any id with no grammar of its own to escape. A pure
// function of the placement, so a validator recomputes it. O(length of the ids).
func PlacementID(containerID string, position Point, itemType string, rotation Rotation) string {
	return canonicaljson.Identifier(containerID, position.x, position.y, position.z, itemType, string(rotation))
}

// PlacementID is the id this placement carries inside the packed container containerID.
func (p Placement) PlacementID(containerID string) string {
	return PlacementID(containerID, p.position, p.instance.item.ID(), p.rotation)
}
