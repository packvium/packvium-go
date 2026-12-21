package revisions

import (
	"fmt"
	"math/big"
	"sort"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/canonicaljson"
	"github.com/packvium/packvium-go/internal/measure"
)

var boxAxes = [3]string{"length", "width", "height"}

// StockCutBoxes is request with every made-to-measure box that holds a fixed placement made a
// stock container. The box was cut for the approved plan, so a replan cannot recut it:
// instance n of made-to-measure type T, the n-th container of type T in the artifact in
// result order, becomes container T@<revision>#<n>, a copy of T without made_to_measure,
// quantity 1, at the cut inner and outer size, price and tare, each in ticks; it follows T in
// the container list. Its fixed placements move to its instance 1 and T's own quantity, if
// stated, loses the boxes taken (T is dropped at zero). New boxes are still cut to measure.
// Pure; O(C + F + A) for containers, fixed placements and the artifact's containers.
func StockCutBoxes(request, approvedArtifact interface{}, revision int64) (map[string]interface{}, error) {
	source, _ := request.(map[string]interface{})
	derived := copyObject(source)
	fixed, fixedIsList := derived["fixed_placements"].([]interface{})
	containers, containersIsList := derived["containers"].([]interface{})
	if !fixedIsList || !containersIsList {
		return derived, nil
	}
	machines := madeToMeasureTypes(containers)
	stocked := map[string][]interface{}{}
	named := map[string]bool{}
	var cuts map[string][]interface{}
	for _, raw := range fixed {
		entry, ok := raw.(map[string]interface{})
		machineID, isText := entry["container_type"].(string)
		if !ok || !isText || machines[machineID] == nil {
			continue
		}
		instance, known := placementInstance(entry)
		stockID := fmt.Sprintf("%s@%d#%s", machineID, revision, instanceText(instance, known))
		if !named[stockID] {
			if cuts == nil {
				cuts = cutBoxes(approvedArtifact)
			}
			inner, err := cutInner(cuts, machineID, instance, known)
			if err != nil {
				return nil, err
			}
			box, err := stockBox(derived, machines[machineID], stockID, inner)
			if err != nil {
				return nil, err
			}
			named[stockID] = true
			stocked[machineID] = append(stocked[machineID], box)
		}
		entry["container_type"] = stockID
		entry["container_instance"] = int64(1)
		// A stated id named the cut box's instance of the machine, which this request no
		// longer has; admission would refuse it as a mismatch.
		delete(entry, "placement_id")
	}
	if len(named) == 0 {
		return derived, nil
	}
	if clash, found := firstClash(named, containers); found {
		return nil, refuse("event_conflict", "a container is already named %s", canonicaljson.Spelling(clash))
	}
	derived["containers"] = withStockBoxes(containers, stocked)
	return derived, nil
}

// madeToMeasureTypes are the container types cut to measure, by id; a later duplicate id wins.
func madeToMeasureTypes(containers []interface{}) map[string]map[string]interface{} {
	machines := map[string]map[string]interface{}{}
	for _, raw := range containers {
		entry, ok := raw.(map[string]interface{})
		id, isText := entry["id"].(string)
		if ok && isText && entry["made_to_measure"] != nil {
			machines[id] = entry
		}
	}
	return machines
}

func placementInstance(entry map[string]interface{}) (int64, bool) {
	raw, present := entry["container_instance"]
	if !present || raw == nil {
		return 1, true
	}
	return canonicaljson.Integer(raw)
}

func instanceText(instance int64, known bool) string {
	if !known {
		return "None"
	}
	return fmt.Sprint(instance)
}

func firstClash(named map[string]bool, containers []interface{}) (string, bool) {
	var clashes []string
	for _, raw := range containers {
		entry, _ := raw.(map[string]interface{})
		if id, ok := entry["id"].(string); ok && named[id] {
			clashes = append(clashes, id)
		}
	}
	if len(clashes) == 0 {
		return "", false
	}
	sort.Strings(clashes)
	return clashes[0], true
}

func withStockBoxes(containers []interface{}, stocked map[string][]interface{}) []interface{} {
	rebuilt := make([]interface{}, 0, len(containers))
	for _, raw := range containers {
		container, _ := raw.(map[string]interface{})
		id, _ := container["id"].(string)
		boxes := stocked[id]
		if container == nil || len(boxes) == 0 {
			rebuilt = append(rebuilt, raw)
			continue
		}
		stated, hasQuantity := container["quantity"]
		quantity, known := canonicaljson.Integer(stated)
		keep := !hasQuantity || stated == nil || !known || quantity > int64(len(boxes))
		if keep && known && hasQuantity && stated != nil {
			container["quantity"] = quantity - int64(len(boxes))
		}
		if keep {
			rebuilt = append(rebuilt, container)
		}
		rebuilt = append(rebuilt, boxes...)
	}
	return rebuilt
}

// cutBoxes indexes the artifact's raw container shapes by type, in artifact order; a shape is
// parsed only when it is stocked. O(A).
func cutBoxes(artifact interface{}) map[string][]interface{} {
	document, _ := artifact.(map[string]interface{})
	work, _ := document["work_order"].(map[string]interface{})
	geometry, _ := document["geometry"].(map[string]interface{})
	orders, ordersIsList := work["containers"].([]interface{})
	shapes, shapesIsList := geometry["containers"].([]interface{})
	cuts := map[string][]interface{}{}
	if !ordersIsList || !shapesIsList {
		return cuts
	}
	for index := 0; index < len(orders) && index < len(shapes); index++ {
		order, _ := orders[index].(map[string]interface{})
		if machineID, ok := order["container_type"].(string); ok {
			cuts[machineID] = append(cuts[machineID], shapes[index])
		}
	}
	return cuts
}

func cutInner(cuts map[string][]interface{}, machineID string, instance int64, known bool) ([3]int64, error) {
	shapes := cuts[machineID]
	if !known || instance < 1 || instance > int64(len(shapes)) {
		spelling := "null"
		if known {
			spelling = canonicaljson.Spelling(instance)
		}
		return [3]int64{}, refuse("invalid_artifact", "the approved plan holds no %s instance %s", machineID, spelling)
	}
	var inner [3]int64
	for index, axis := range boxAxes {
		ticks, err := artifactTicks(shapes[instance-1], axis)
		if err != nil {
			return inner, err
		}
		inner[index] = ticks
	}
	return inner, nil
}

func artifactTicks(shape interface{}, axis string) (int64, error) {
	fields, _ := shape.(map[string]interface{})
	sides, _ := fields["inner_dimensions"].(map[string]interface{})
	text, _ := sides[axis].(string)
	if ticks, ok := digitsInteger(text); ok {
		return ticks, nil
	}
	return 0, refuse("invalid_artifact", "a cut box's %s is not a tick count", axis)
}

// digitsInteger reads a non-empty run of ASCII digits within the exact integer range.
func digitsInteger(text string) (int64, bool) {
	if text == "" {
		return 0, false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return 0, false
		}
	}
	value, ok := new(big.Int).SetString(text, 10)
	if !ok {
		return 0, false
	}
	return canonicaljson.Integer(value)
}

// stockBox is the stock container a cut box becomes, priced as made-to-measure fabrication
// prices it.
func stockBox(request, machine map[string]interface{}, stockID string, inner [3]int64) (map[string]interface{}, error) {
	units, err := stockObject(request["units"], "units", true)
	if err != nil {
		return nil, err
	}
	unit := interface{}("mm")
	if units["length"] != nil {
		unit = units["length"]
	}
	lengthUnit, ok := unit.(string)
	if !ok {
		return nil, refuse("invalid_revision", "a made-to-measure container's units.length is not a string")
	}
	spec, err := stockObject(machine["made_to_measure"], "made_to_measure", false)
	if err != nil {
		return nil, err
	}
	outer, err := stockOuter(spec, inner, lengthUnit)
	if err != nil {
		return nil, err
	}
	area := domain.SurfaceArea(inner)
	price, err := stockInteger(spec["cost_per_square_metre_minor"], "cost_per_square_metre_minor")
	if err != nil {
		return nil, err
	}
	tareRate, err := optionalWeight(spec["tare_per_square_metre"], "tare_per_square_metre")
	if err != nil {
		return nil, err
	}
	declaredTare, err := optionalWeight(machine["tare_weight"], "tare_weight")
	if err != nil {
		return nil, err
	}
	fee, err := stockInteger(machine["cost_minor"], "cost_minor")
	if err != nil {
		return nil, err
	}
	box := map[string]interface{}{}
	for key, value := range machine {
		if key != "made_to_measure" {
			box[key] = deepCopy(value)
		}
	}
	innerTicks := [3]*big.Int{big.NewInt(inner[0]), big.NewInt(inner[1]), big.NewInt(inner[2])}
	tare := domain.PerSquareMetre(tareRate, area)
	box["id"] = stockID
	box["quantity"] = int64(1)
	box["inner_dimensions"] = tickBox(innerTicks)
	box["outer_dimensions"] = tickBox(outer)
	cost := domain.PerSquareMetre(price, area)
	cost.Add(cost, big.NewInt(fee))
	// A cut box larger than its machine's own declared size can pass 2^53 - 1, which
	// JavaScript cannot hold exactly; refused in the wording of the admission rule.
	if cost.Cmp(big.NewInt(canonicaljson.MaxExactMagnitude)) > 0 {
		return nil, refuse("invalid_revision",
			"a made-to-measure container's cost_per_square_metre_minor prices the largest box above %d",
			canonicaljson.MaxExactMagnitude)
	}
	box["cost_minor"] = cost
	box["tare_weight"] = map[string]interface{}{"value": tare.Add(tare, big.NewInt(declaredTare)).String(), "unit": "ticks"}
	return box, nil
}

func stockOuter(spec map[string]interface{}, inner [3]int64, unit string) ([3]*big.Int, error) {
	var outer [3]*big.Int
	allowance, err := stockObject(spec["outer_allowance"], "outer_allowance", true)
	if err != nil {
		return outer, err
	}
	for index, axis := range boxAxes {
		outer[index] = big.NewInt(inner[index])
		if allowance[axis] == nil {
			continue
		}
		extra, err := measure.Lengths.Read(allowance[axis], unit)
		if err != nil {
			return outer, notAMeasure("outer_allowance")
		}
		outer[index].Add(outer[index], extra)
	}
	return outer, nil
}

func optionalWeight(value interface{}, name string) (int64, error) {
	if value == nil {
		return 0, nil
	}
	ticks, err := measure.Weights.Native(value, "g")
	if err != nil {
		return 0, notAMeasure(name)
	}
	return ticks, nil
}

func notAMeasure(name string) *Error {
	return refuse("invalid_revision", "a made-to-measure container's %s is not a measure", name)
}

func stockObject(value interface{}, name string, optional bool) (map[string]interface{}, error) {
	if value == nil && optional {
		return map[string]interface{}{}, nil
	}
	object, ok := value.(map[string]interface{})
	if !ok {
		return nil, refuse("invalid_revision", "a made-to-measure container's %s is not an object", name)
	}
	return object, nil
}

func stockInteger(value interface{}, name string) (int64, error) {
	if value == nil {
		return 0, nil
	}
	integer, ok := canonicaljson.Integer(value)
	if !ok {
		return 0, refuse("invalid_revision", "a made-to-measure container's %s is not an integer", name)
	}
	return integer, nil
}

func tickBox(sides [3]*big.Int) map[string]interface{} {
	box := map[string]interface{}{}
	for index, axis := range boxAxes {
		box[axis] = map[string]interface{}{"value": sides[index].String(), "unit": "ticks"}
	}
	return box
}

// holdsCutBoxes reports whether a fixed placement names a made-to-measure container type.
func holdsCutBoxes(request map[string]interface{}) bool {
	containers, containersIsList := request["containers"].([]interface{})
	fixed, fixedIsList := request["fixed_placements"].([]interface{})
	if !containersIsList || !fixedIsList {
		return false
	}
	machines := map[string]bool{}
	for _, raw := range containers {
		entry, _ := raw.(map[string]interface{})
		if id, ok := entry["id"].(string); ok && entry["made_to_measure"] != nil {
			machines[id] = true
		}
	}
	for _, raw := range fixed {
		entry, _ := raw.(map[string]interface{})
		if id, ok := entry["container_type"].(string); ok && machines[id] {
			return true
		}
	}
	return false
}
