package serialization

import (
	"math/big"
	"strconv"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/canonicaljson"
	"github.com/packvium/packvium-go/internal/pointshape"
)

var (
	fixedRequired = []string{"item_type", "container_type", "orientation"}
	fixedFields   = []string{"item_type", "container_type", "orientation", "container_instance", "position", "placement_id"}
)

func malformed(detail, field string) error {
	return domain.NewFixedPlacementError("malformed", field, detail)
}

// decodeFixedPlacements reads the request's fixed placements, or refuses the first entry that
// is not the schema's shape. Nothing is coerced: "1" and true are not instances, and a list is
// not a position. An absent or null field is no fixed placements. hulls names the item types
// that are convex hulls, the only ones a signed orientation may fix. O(f).
func decodeFixedPlacements(raw interface{}, unit string, hulls map[string]bool) ([]domain.FixedPlacement, error) {
	if raw == nil {
		return nil, nil
	}
	entries, ok := raw.([]interface{})
	if !ok {
		return nil, malformed("fixed_placements is a list", "/fixed_placements")
	}
	for index, entry := range entries {
		where := "fixed_placements[" + strconv.Itoa(index) + "]"
		if err := requireFixedShape(entry, where, domain.Pointer("fixed_placements", strconv.Itoa(index)), unit, hulls); err != nil {
			return nil, err
		}
	}
	fixed := make([]domain.FixedPlacement, len(entries))
	for index, entry := range entries {
		placement, err := buildFixedPlacement(entry.(map[string]interface{}), unit)
		if err != nil {
			return nil, err
		}
		fixed[index] = placement
	}
	return fixed, nil
}

func requireFixedShape(raw interface{}, where, field, unit string, hulls map[string]bool) error {
	entry, ok := raw.(map[string]interface{})
	if !ok {
		return malformed(where+" is an object", field)
	}
	if unknown := pointshape.UnknownKeys(entry, fixedFields); len(unknown) > 0 {
		return malformed(where+" cannot carry "+canonicaljson.Spelling(unknown), field)
	}
	var missing []interface{}
	for _, name := range fixedRequired {
		if _, present := entry[name]; !present {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return malformed(where+" needs "+canonicaljson.Spelling(missing), field)
	}
	for _, name := range []string{"item_type", "container_type"} {
		if text, ok := entry[name].(string); !ok || text == "" {
			return malformed(where+"."+name+" is a non-empty string", field+"/"+name)
		}
	}
	if err := requireOrientation(entry["orientation"], hulls[entry["item_type"].(string)], where, field+"/orientation"); err != nil {
		return err
	}
	instance, ok := containerInstance(entry)
	if !ok || instance < 1 {
		return malformed(where+".container_instance counts from 1", field+"/container_instance")
	}
	position := positionOf(entry)
	if err := pointshape.RequirePoint(position, where+".position", field+"/position", malformed); err != nil {
		return err
	}
	point := position.(map[string]interface{})
	for _, axis := range pointshape.Axes {
		value, present := point[axis]
		if !present {
			continue
		}
		ticks, err := coordinateTicks(value, unit)
		if err != nil && !isNegative(err) {
			return malformed(where+".position."+axis+" is a measure", field+"/position/"+axis)
		}
		if err != nil || ticks < 0 {
			return malformed(where+".position."+axis+" cannot be negative", field+"/position/"+axis)
		}
	}
	return requireStatedPlacementID(entry, point, unit, instance, where, field)
}

// requireOrientation holds a fixed orientation to its item's vocabulary: an unknown code is
// malformed with the vocabulary listed (six codes for a box), and a signed code fixing a
// non-hull is invalid_value. Whether the item allows it is admission's rule. O(1).
func requireOrientation(value interface{}, hull bool, where, field string) error {
	reason, detail := pointshape.OrientationRefusal(value, hull, where+".orientation")
	switch reason {
	case "":
		return nil
	case "not_allowed":
		reason = "malformed"
	}
	return domain.NewFixedPlacementError(reason, field, detail)
}

// requireStatedPlacementID holds an entry's optional placement_id to the id its result
// placement will carry, the canonical JSON of [<container_type>#<container_instance>, x, y,
// z, <item_type>, <orientation>] with the position in ticks; null is absent. A non-string is
// malformed; a string naming another placement is invalid_value. A coordinate past 2^53 - 1
// has no canonical spelling and lies outside every container, which admission refuses, so the
// id is not judged then. O(1).
func requireStatedPlacementID(entry, point map[string]interface{}, unit string, instance int64, where, field string) error {
	value := entry["placement_id"]
	if value == nil {
		return nil
	}
	stated, ok := value.(string)
	if !ok {
		return malformed(where+".placement_id is a string", field+"/placement_id")
	}
	var ticks [3]int64
	for index, axis := range pointshape.Axes {
		raw, present := point[axis]
		if !present {
			continue
		}
		coordinate, err := coordinateTicks(raw, unit)
		if err != nil || coordinate > canonicaljson.MaxExactMagnitude {
			return nil
		}
		ticks[index] = coordinate
	}
	position, _ := domain.NewPoint(ticks[0], ticks[1], ticks[2])
	containerID := entry["container_type"].(string) + "#" + strconv.FormatInt(instance, 10)
	expected := domain.PlacementID(containerID, position, entry["item_type"].(string),
		domain.Rotation(entry["orientation"].(string)))
	if stated != expected {
		return domain.NewFixedPlacementError("invalid_value", field+"/placement_id",
			where+".placement_id must be "+canonicaljson.Spelling(expected))
	}
	return nil
}

// beyondExactTicks is where a coordinate past 2^53 - 1 ticks is read. Every container is at
// most 2^53 - 1 ticks on a side, so admission finds the entry outside its container, as the
// reference does with its exact integers (docs/ERRORS.md), and no sum of a position and a side
// overflows.
const beyondExactTicks = canonicaljson.MaxExactMagnitude + 1

// coordinateTicks is a coordinate's ticks, at most beyondExactTicks. A whole number past
// 2^53 - 1, or a measure past an int64, is still a length; a negative whole one reads as -1.
func coordinateTicks(value interface{}, unit string) (int64, error) {
	if sign := wholeBeyondExact(value); sign != 0 {
		if sign < 0 {
			return -1, nil
		}
		return beyondExactTicks, nil
	}
	length, err := parseLength(value, unit)
	if err == nil {
		if length.Ticks() > beyondExactTicks {
			return beyondExactTicks, nil
		}
		return length.Ticks(), nil
	}
	if isNegative(err) {
		return 0, err
	}
	exact, exactErr := lengthTicks.Read(value, unit)
	if exactErr != nil || exact.Cmp(big.NewInt(beyondExactTicks)) <= 0 {
		return 0, err
	}
	return beyondExactTicks, nil
}

// containerInstance and positionOf read a null instance or position as the default, as for
// every optional field (docs/ERRORS.md).
func containerInstance(entry map[string]interface{}) (int64, bool) {
	value, present := entry["container_instance"]
	if !present || value == nil {
		return 1, true
	}
	return canonicaljson.Integer(value)
}

func positionOf(entry map[string]interface{}) interface{} {
	position, present := entry["position"]
	if !present || position == nil {
		return map[string]interface{}{}
	}
	return position
}

func buildFixedPlacement(entry map[string]interface{}, unit string) (domain.FixedPlacement, error) {
	point := positionOf(entry).(map[string]interface{})
	var ticks [3]int64
	for index, axis := range pointshape.Axes {
		value, present := point[axis]
		if !present {
			continue
		}
		coordinate, err := coordinateTicks(value, unit)
		if err != nil {
			return domain.FixedPlacement{}, err
		}
		ticks[index] = coordinate
	}
	position, err := domain.NewPoint(ticks[0], ticks[1], ticks[2])
	if err != nil {
		return domain.FixedPlacement{}, err
	}
	rotation, err := domain.ParseRotation(entry["orientation"].(string))
	if err != nil {
		return domain.FixedPlacement{}, err
	}
	instance, _ := containerInstance(entry)
	fixed, err := domain.NewFixedPlacement(entry["item_type"].(string), entry["container_type"].(string), position,
		rotation, instance)
	if stated, ok := entry["placement_id"].(string); ok && err == nil {
		fixed = fixed.WithPlacementID(stated)
	}
	return fixed, err
}
