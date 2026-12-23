package validation

import (
	"fmt"
	"strings"
)

// The result's identities, read as reported: the currency it echoes and each placement's id.

// checkCurrency: the result echoes the request's currency, and states none the request did not
// declare. A null is the field left out, on either side. O(1).
func checkCurrency(request, result interface{}, issues *[]ResultIssue) {
	requested, reported := get(request, "currency", nil), get(result, "currency", nil)
	if !equals(reported, requested) {
		*issues = append(*issues, ResultIssue{"currency_mismatch",
			"reported " + pyRepr(reported) + ", requested " + pyRepr(requested)})
	}
}

// checkContainerIDs: no two containers carry one id, or a group split over two of them would
// read as together. One that states none is judged as before, by the ids of its placements.
// O(containers).
func checkContainerIDs(result interface{}, issues *[]ResultIssue) {
	seen := map[string]bool{}
	for _, container := range items(member(result, "containers"), "result.containers") {
		id, named := get(container, "id", nil).(string)
		if !named {
			continue
		}
		if seen[id] {
			*issues = append(*issues, ResultIssue{"duplicate_container_id", id})
		}
		seen[id] = true
	}
}

// checkPlacementIDs: every reported placement carries its placement_id, the canonical JSON of
// [container id, x, y, z, item type, orientation] with the position in ticks, and no two carry
// the same one. Read from the result as reported: a lattice summary has no placement objects,
// so it has no ids to check. O(placements).
func checkPlacementIDs(result interface{}, issues *[]ResultIssue) {
	seen := map[string]bool{}
	for _, container := range items(member(result, "containers"), "result.containers") {
		containerID := get(container, "id", "")
		for _, placement := range items(member(container, "placements"), "placements") {
			expected := expectedPlacementID(containerID, placement)
			where := pyStr(member(placement, "item_id")) + " in " + pyStr(containerID)
			reported, isText := get(placement, "placement_id", nil).(string)
			if !isText {
				*issues = append(*issues, ResultIssue{"placement_id_mismatch", where + ": no placement_id, expected " + expected})
				continue
			}
			if reported != expected {
				*issues = append(*issues, ResultIssue{"placement_id_mismatch",
					where + ": reported " + reported + ", expected " + expected})
			}
			if seen[reported] {
				*issues = append(*issues, ResultIssue{"duplicate_placement_id", reported})
			}
			seen[reported] = true
		}
	}
}

// expectedPlacementID is written here rather than imported, so the validator shares no code
// with the engine.
func expectedPlacementID(containerID, placement interface{}) string {
	position := member(placement, "position")
	parts := []string{idString(pyStr(containerID))}
	for _, axis := range []string{"x", "y", "z"} {
		parts = append(parts, pyStr(member(member(position, axis), "ticks")))
	}
	parts = append(parts, idString(pyStr(member(placement, "item_type"))), idString(pyStr(member(placement, "orientation"))))
	return "[" + strings.Join(parts, ",") + "]"
}

// idEscapes is how a placement id spells a string's characters: RFC 8785's escapes.
var idEscapes = map[rune]string{'"': `\"`, '\\': `\\`, '\b': `\b`, '\t': `\t`, '\n': `\n`, '\f': `\f`, '\r': `\r`}

func idString(text string) string {
	var spelled strings.Builder
	spelled.WriteByte('"')
	for _, character := range text {
		switch escape, named := idEscapes[character]; {
		case named:
			spelled.WriteString(escape)
		case character < 0x20:
			spelled.WriteString(fmt.Sprintf("\\u%04x", character))
		default:
			spelled.WriteRune(character)
		}
	}
	spelled.WriteByte('"')
	return spelled.String()
}
