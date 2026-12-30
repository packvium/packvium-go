// Package execution derives an execution plan from an already validated packing result.
//
// A packing result answers what goes where; an operator needs what to do first, and why
// this carton. This package turns the first into the second and is built so that it cannot
// do anything else: it imports no solver and no validator, holds no registry and reads no
// clock. Everything it emits is a function of the request and result it was handed, so the
// same pair yields the same plan forever, which is the only reason a plan can be printed,
// signed and audited.
//
// Authoritative facts and presentation text are separated in the output, not just in the
// prose. Anything the solver or validator decided appears under "facts"; anything a human
// reads appears under "presentation", and every entry there names the fields it was derived
// from in "cites". A downstream system that only ever reads "facts" loses nothing it is
// entitled to rely on.
//
// A placement is referenced by what the cross-language contract promises, not by its id.
// The cross-language projection drops "item_id" and the container's "id" as instance
// counts, and four engines need not number instances alike, so citing them would let two
// correct systems disagree about which box a label names. The reference is built from fields
// the projection keeps, and reads a position's exact "ticks" rather than its rendered
// "value".
//
// Results are taken in the decoded JSON form: what serialization.Pack returns, or a result
// document decoded with integers kept exact. Values the plan carries through unchanged
// (feasibility, optimality, status strings) are shared with the result, not copied.
//
// Operator locks, which re-solve a request with chosen placements pinned, are in package
// execution/locks. They call the engine; this package does not, and does not import them.
package execution

import (
	"fmt"
	"math"
	"math/big"
	"sort"

	"github.com/packvium/packvium-go/internal/canonicaljson"
	"github.com/packvium/packvium-go/internal/jsonvalue"
	"github.com/packvium/packvium-go/internal/pyrepr"
)

// Format is the plan's own format tag. It is not the packing schema's version and does not
// move with it: a result can gain fields without changing what a plan says.
const Format = "packvium-execution-plan/v1"

// unnamedAxis is how a score index is named. What an index means is a property of the
// request's objective, which the adapter does not know, and naming it would be inventing
// meaning.
const unnamedAxis = "unnamed objective axis"

// PlanError reports a result the adapter cannot describe, or a plan with no canonical
// spelling. Code is empty for the adapter's own refusals; for CanonicalPlanJSON's it is the
// RFC 8785 rule the plan broke: number_out_of_range, invalid_string or invalid_value.
type PlanError struct {
	Code    string
	Message string
}

func (err *PlanError) Error() string { return err.Message }

func planError(format string, arguments ...interface{}) error {
	return &PlanError{Message: fmt.Sprintf(format, arguments...)}
}

// PlacementReference is a reference two languages agree on, for one placement in one
// container. containerIndex is the container's position in the result, not its id, and the
// position is read from "ticks", never from "value".
func PlacementReference(containerIndex int, placement interface{}) (map[string]interface{}, error) {
	// Checked in the reference's order, so the same malformed placement names the same field:
	// the placement, position, item_type, orientation, then each axis and its ticks.
	fields, err := referenceObject(placement, "placement")
	if err != nil {
		return nil, err
	}
	position, err := referenceField(fields, "position", "position")
	if err != nil {
		return nil, err
	}
	axes, err := referenceObject(position, "position")
	if err != nil {
		return nil, err
	}
	reference := map[string]interface{}{"container_index": containerIndex}
	for _, key := range []string{"item_type", "orientation"} {
		value, err := referenceField(fields, key, key)
		if err != nil {
			return nil, err
		}
		reference[key] = value
	}
	ticks, err := positionTicks(axes)
	if err != nil {
		return nil, err
	}
	reference["position_ticks"] = ticks
	return reference, nil
}

func positionTicks(axes map[string]interface{}) (map[string]interface{}, error) {
	ticks := make(map[string]interface{}, 3)
	for _, axis := range []string{"x", "y", "z"} {
		path := "position." + axis
		value, err := referenceField(axes, axis, path)
		if err != nil {
			return nil, err
		}
		scalar, err := referenceObject(value, path)
		if err != nil {
			return nil, err
		}
		value, err = referenceField(scalar, "ticks", path+".ticks")
		if err != nil {
			return nil, err
		}
		integer, err := exactInteger(value, path+".ticks")
		if err != nil {
			return nil, err
		}
		ticks[axis] = integer
	}
	return ticks, nil
}

// referenceField is holder[key], refused by its path inside the placement when absent; a
// present null is returned. O(1).
func referenceField(holder map[string]interface{}, key, path string) (interface{}, error) {
	value, present := holder[key]
	if !present {
		return nil, missingField(path)
	}
	return value, nil
}

// referenceObject is value when it is a JSON object; a null or any other value is missing. O(1).
func referenceObject(value interface{}, path string) (map[string]interface{}, error) {
	fields, ok := value.(map[string]interface{})
	if !ok {
		return nil, missingField(path)
	}
	return fields, nil
}

func missingField(path string) error {
	return planError("placement is missing a field the reference is built from: %s", pyrepr.String(path))
}

// BuildPlan derives the execution plan for one validated result.
//
// loadingOrders maps a container's index to the engine-computed order its placements should
// be loaded in. It is optional and injected because the order is a statement about physics
// that the plan builder must not make for itself; see steps. request is accepted for the
// contract's signature and read for nothing today. O(p log p + a·s) for p placements and a
// alternatives with s score entries each.
func BuildPlan(request, result map[string]interface{}, loadingOrders map[int][]int) (map[string]interface{}, error) {
	if result["status"] == nil {
		return nil, planError("a result without a status is not a validated result")
	}
	containers, err := listOf(result["containers"], "containers")
	if err != nil {
		return nil, err
	}
	winnerScore, err := scores(result["score"])
	if err != nil {
		return nil, err
	}
	planContainers, err := buildContainers(containers, loadingOrders)
	if err != nil {
		return nil, err
	}
	unplaced, err := buildUnplaced(result["unpacked_items"])
	if err != nil {
		return nil, err
	}
	alternatives, err := buildAlternatives(winnerScore, result["alternatives"])
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"format":    Format,
		"objective": result["objective"],
		"facts": map[string]interface{}{
			"status": result["status"], "score": winnerScore, "feasibility": result["feasibility"],
			"optimality": result["optimality"], "container_count": len(containers),
		},
		"containers": planContainers,
		// Often empty, and not for one reason: the fast profile runs a single solver, the
		// start loop stops once the grid lattice packs everything, only one start
		// completed, or `alternatives: 1` -- the cap counts the winner. An empty list is
		// well-formed and is never an error.
		"alternatives": alternatives,
		"unplaced":     unplaced,
	}, nil
}

func buildContainers(containers []interface{}, loadingOrders map[int][]int) ([]interface{}, error) {
	planned := make([]interface{}, len(containers))
	for index, entry := range containers {
		container, ok := entry.(map[string]interface{})
		if !ok {
			return nil, planError("container %d is %T, not an object", index, entry)
		}
		placements, err := listOf(container["placements"], "placements")
		if err != nil {
			return nil, err
		}
		order, injected := loadingOrders[index]
		sequence, err := steps(index, placements, order, injected)
		if err != nil {
			return nil, err
		}
		sequence["container_index"] = index
		sequence["facts"] = map[string]interface{}{
			"container_type": container["container_type"], "placement_count": len(placements),
			"volume_utilization": container["volume_utilization"],
		}
		planned[index] = sequence
	}
	return planned, nil
}

// steps is the operator sequence for one container, or an honest absence of one.
//
// The engines compute a loading order under support and accessibility rules, from domain
// objects the plan builder never sees, so it is injected: a caller who has the order passes it,
// and one who does not gets no order at all. Falling back to the order placements happen to
// appear in would present an artifact of how the solver walked its candidates as if it were
// a safe order to lift boxes in.
func steps(containerIndex int, placements []interface{}, order []int, injected bool) (map[string]interface{}, error) {
	if !injected {
		listed := make([]interface{}, len(placements))
		for index, placement := range placements {
			reference, err := stepReference(containerIndex, placement)
			if err != nil {
				return nil, err
			}
			listed[index] = map[string]interface{}{"placement": reference}
		}
		return map[string]interface{}{"order": "unavailable", "steps": listed}, nil
	}
	if !isPermutation(order, len(placements)) {
		return nil, planError("loading order for container %d is not a permutation of its %d placements",
			containerIndex, len(placements))
	}
	numbered := make([]interface{}, len(order))
	for position, index := range order {
		reference, err := stepReference(containerIndex, placements[index])
		if err != nil {
			return nil, err
		}
		numbered[position] = map[string]interface{}{"sequence": position + 1, "placement": reference}
	}
	return map[string]interface{}{"order": "loading", "steps": numbered}, nil
}

// stepReference is PlacementReference plus the result placement's placement_id, copied
// rather than derived, when the result carries one. A canonical projection (a golden) has no
// ids, so its plan keeps the bytes it always had; the locks read the id from here.
func stepReference(containerIndex int, placement interface{}) (map[string]interface{}, error) {
	reference, err := PlacementReference(containerIndex, placement)
	if err != nil {
		return nil, err
	}
	identifier, present := placement.(map[string]interface{})["placement_id"]
	if !present {
		return reference, nil
	}
	if text, ok := identifier.(string); !ok || text == "" {
		return nil, planError("placement_id %s is not a non-empty string", jsonvalue.Repr(identifier))
	}
	reference["placement_id"] = identifier
	return reference, nil
}

// isPermutation is sorted(order) == range(count). O(n log n).
func isPermutation(order []int, count int) bool {
	if len(order) != count {
		return false
	}
	sorted := append([]int(nil), order...)
	sort.Ints(sorted)
	for index, value := range sorted {
		if value != index {
			return false
		}
	}
	return true
}

func buildUnplaced(value interface{}) ([]interface{}, error) {
	items, err := listOf(value, "unpacked_items")
	if err != nil {
		return nil, err
	}
	unplaced := make([]interface{}, len(items))
	for index, entry := range items {
		item, ok := entry.(map[string]interface{})
		if !ok {
			return nil, planError("unpacked item %d is %T, not an object", index, entry)
		}
		level, err := proofLevel(item["proof"])
		if err != nil {
			return nil, err
		}
		details, err := listOf(item["details"], "details")
		if err != nil {
			return nil, err
		}
		reason, err := text(item["reason"])
		if err != nil {
			return nil, err
		}
		levelText, err := text(level)
		if err != nil {
			return nil, err
		}
		unplaced[index] = map[string]interface{}{
			"facts": map[string]interface{}{
				"item_type": item["item_type"], "reason": item["reason"],
				// The proof's level is carried through unchanged. Softening "observed" into
				// "could not fit" would turn an honest limit into a false certainty.
				"proof_level": level, "details": details,
			},
			"presentation": map[string]interface{}{
				"summary": "Not packed: " + reason + " (" + levelText + ").",
				"cites":   []interface{}{"unpacked_items[].reason", "unpacked_items[].proof.level"},
			},
		}
	}
	return unplaced, nil
}

func proofLevel(proof interface{}) (interface{}, error) {
	if falsy(proof) {
		return nil, nil
	}
	fields, ok := proof.(map[string]interface{})
	if !ok {
		return nil, planError("an unpacked item's proof is %T, not an object", proof)
	}
	return fields["level"], nil
}

func buildAlternatives(winnerScore []interface{}, value interface{}) ([]interface{}, error) {
	entries, err := listOf(value, "alternatives")
	if err != nil {
		return nil, err
	}
	alternatives := make([]interface{}, len(entries))
	for index, entry := range entries {
		described, err := alternative(index, winnerScore, entry)
		if err != nil {
			return nil, err
		}
		alternatives[index] = described
	}
	return alternatives, nil
}

func alternative(index int, winnerScore []interface{}, entry interface{}) (map[string]interface{}, error) {
	fields, ok := entry.(map[string]interface{})
	if !ok {
		return nil, planError("alternative %d is %T, not an object", index, entry)
	}
	score, err := scores(fields["score"])
	if err != nil {
		return nil, err
	}
	difference, err := firstDifference(winnerScore, score)
	if err != nil {
		return nil, err
	}
	summary := "This option scored identically to the chosen one on every objective axis; " +
		"the score does not record why one was taken."
	facts := map[string]interface{}{
		"alternative_index": index, "score": score, "status": fields["status"], "first_difference": nil,
	}
	if difference != nil {
		facts["first_difference"] = difference
		summary = fmt.Sprintf("This option differs first at objective axis %d (%s): chosen %v, this %v.",
			difference["index"], unnamedAxis, difference["winner"], difference["alternative"])
	}
	return map[string]interface{}{
		"facts": facts,
		// Deliberately not "it lost because it is taller". The solver recorded a score, not a
		// cause; a sentence naming a cause would be a claim nothing in the result supports.
		"presentation": map[string]interface{}{
			"summary": summary, "cites": []interface{}{"score", "alternatives[].score"},
		},
	}, nil
}

// firstDifference is the first index at which two score vectors differ, and by how much.
//
// Never a blended number. The portfolio compared the vectors lexicographically, so the
// first differing index is the decision; summing or weighting them would replace a decision
// that was made with one that was not. O(s).
func firstDifference(winner, loser []interface{}) (map[string]interface{}, error) {
	for index := 0; index < len(winner) && index < len(loser); index++ {
		a, b := bigOf(winner[index]), bigOf(loser[index])
		if a.Cmp(b) != 0 {
			return map[string]interface{}{
				"index": index, "winner": winner[index], "alternative": loser[index],
				"difference": compactInteger(new(big.Int).Sub(b, a)),
			}, nil
		}
	}
	if len(winner) != len(loser) {
		return nil, planError("score vectors of different length cannot be compared lexicographically")
	}
	return nil, nil
}

// exactInteger is a score entry or a coordinate in ticks, refused unless it is an exact
// integer. The reference once took int() of it, which turned 12.7 into 12, "12.5" into an
// unwrapped error and true into 1, so a malformed result produced a different reference
// instead of a refusal. A whole float (12.0) is that integer, because
// JavaScript cannot tell the two apart once the text is parsed. The
// message quotes the reference's str() of the value, as its repr does: text for a scalar
// (nan and inf as Python spells them), the container notation otherwise. O(1).
func exactInteger(value interface{}, what string) (interface{}, error) {
	switch value.(type) {
	case int, int64, *big.Int:
		return value, nil
	case float64:
		if whole, ok := canonicaljson.Integer(value); ok {
			return whole, nil
		}
	}
	spelled, err := text(value)
	if err != nil {
		spelled = jsonvalue.Text(value)
	}
	return nil, planError("%s must be an exact integer, got %s", what, pyrepr.String(spelled))
}

// scores is a result's or an alternative's score: absent or null reads as empty, a list as its
// entries, each held to exactInteger, and anything else is refused rather than read. Unlike
// the other lists, an empty value such as 0 or "" is refused too, as the reference refuses it.
// O(s).
func scores(value interface{}) ([]interface{}, error) {
	if value == nil {
		return []interface{}{}, nil
	}
	list, ok := value.([]interface{})
	if !ok {
		return nil, planError("score must be a list of exact integers")
	}
	entries := make([]interface{}, len(list))
	for index, entry := range list {
		integer, err := exactInteger(entry, "score")
		if err != nil {
			return nil, err
		}
		entries[index] = integer
	}
	return entries, nil
}

// bigOf widens an entry exactInteger has already admitted.
func bigOf(value interface{}) *big.Int {
	switch typed := value.(type) {
	case int:
		return big.NewInt(int64(typed))
	case int64:
		return big.NewInt(typed)
	}
	return value.(*big.Int)
}

// compactInteger keeps an integer as int64 when it fits, the form decoded JSON uses.
func compactInteger(value *big.Int) interface{} {
	if value.IsInt64() {
		return value.Int64()
	}
	return value
}

// listOf is the reference's list(value or ()): absent and empty values are an empty list.
func listOf(value interface{}, field string) ([]interface{}, error) {
	if list, ok := value.([]interface{}); ok {
		return append([]interface{}(nil), list...), nil
	}
	if falsy(value) {
		return []interface{}{}, nil
	}
	return nil, planError("%s is %T, not a list", field, value)
}

// falsy is the reference's truth test for the values a decoded document holds.
func falsy(value interface{}) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case bool:
		return !typed
	case int:
		return typed == 0
	case int64:
		return typed == 0
	case *big.Int:
		return typed.Sign() == 0
	case float64:
		return typed == 0
	case string:
		return typed == ""
	case []interface{}:
		return len(typed) == 0
	case map[string]interface{}:
		return len(typed) == 0
	}
	return false
}

// text is the reference's str() of a scalar a sentence interpolates.
func text(value interface{}) (string, error) {
	switch typed := value.(type) {
	case nil:
		return "None", nil
	case string:
		return typed, nil
	case bool:
		if typed {
			return "True", nil
		}
		return "False", nil
	case int, int64, *big.Int:
		return fmt.Sprint(typed), nil
	case float64:
		switch {
		case math.IsNaN(typed):
			return "nan", nil
		case math.IsInf(typed, 1):
			return "inf", nil
		case math.IsInf(typed, -1):
			return "-inf", nil
		}
		return jsonvalue.FloatRepr(typed), nil
	}
	return "", planError("cannot render a value of type %T in a sentence", value)
}

// CanonicalPlanJSON is the one byte-comparable spelling of a plan. Cross-language equality is
// asserted on this string rather than on a parsed object, so key order and whitespace cannot
// make two identical plans look different. O(n log n) in the plan size, for the key sorts.
//
// The spelling is RFC 8785, shared with the operational artifact. Until 1.3.0 it was
// json.dumps(sort_keys=True), the same bytes for every plan an engine emits but not for a key
// outside the Basic Multilingual Plane or a float, where the engines disagreed. A plan
// carrying a number beyond 2^53 - 1 or a string that is not UTF-8 is refused.
func CanonicalPlanJSON(plan map[string]interface{}) (string, error) {
	text, err := canonicaljson.Marshal(plan)
	if refusal, ok := err.(*canonicaljson.Error); ok {
		return "", &PlanError{Code: refusal.Code, Message: refusal.Message}
	}
	return text, err
}
