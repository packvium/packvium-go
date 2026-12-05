package serialization

import (
	"fmt"
	"sort"
	"strings"
)

// UnsupportedFields names public request fields an engine has not implemented, by the scope
// they appear in. The decoder reads the keys it knows and ignores the rest, so without this
// guard an unimplemented field would get an answer computed as if it had never been sent.
type UnsupportedFields struct {
	Request       []string
	Configuration []string
	Item          []string
	Container     []string
	ShapeTypes    []string
}

// CurrentlyUnsupported is what this engine still refuses by field: nothing, since
// container.pallet_overhang_limit, reserved by the 1.1.0 contract, is implemented. The
// combinations no engine answers are refused whatever this holds.
var CurrentlyUnsupported = UnsupportedFields{}

// Empty reports whether the engine refuses nothing.
func (u UnsupportedFields) Empty() bool {
	return len(u.Request)+len(u.Configuration)+len(u.Item)+len(u.Container)+len(u.ShapeTypes) == 0
}

// UnsupportedFeatureError refuses a request that uses an unimplemented public field.
type UnsupportedFeatureError struct{ message string }

func (e *UnsupportedFeatureError) Error() string { return e.message }

// RejectUnsupported refuses request if it uses any field in unsupported, naming each one
// once, sorted. O(fields x entries).
func RejectUnsupported(request map[string]interface{}, unsupported UnsupportedFields) error {
	found := map[string]bool{}
	for _, key := range unsupported.Request {
		if _, ok := request[key]; ok {
			found[key] = true
		}
	}
	if configuration, ok := request["configuration"].(map[string]interface{}); ok {
		for _, key := range unsupported.Configuration {
			if _, ok := configuration[key]; ok {
				found["configuration."+key] = true
			}
		}
	}
	collect(request["items"], "item", unsupported.Item, found)
	collect(request["containers"], "container", unsupported.Container, found)
	if items, ok := request["items"].([]interface{}); ok {
		for _, entry := range items {
			item, _ := entry.(map[string]interface{})
			if shape, ok := item["shape_type"].(string); ok && containsString(unsupported.ShapeTypes, shape) {
				found["item.shape_type="+shape] = true
			}
		}
	}
	for _, combination := range madeToMeasureCombinations(request) {
		found[combination] = true
	}
	for _, combination := range palletOverhangCombinations(request) {
		found[combination] = true
	}
	if len(found) == 0 {
		return nil
	}
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return &UnsupportedFeatureError{fmt.Sprintf("unsupported_feature: the Go engine does not yet implement %s; "+
		"the request was rejected instead of silently ignoring public fields", strings.Join(names, ", "))}
}

// madeToMeasureCombinations are the made-to-measure combinations still refused. Each reads a
// container dimension or position the fabricated box does not keep; a void-fill reserve is
// kept since 1.10, cut larger when the tight box would break it. Checked on the raw request, before any request error.
// O(containers + fixed placements).
func madeToMeasureCombinations(request map[string]interface{}) []string {
	var found []string
	measured := map[string]bool{}
	containers, _ := request["containers"].([]interface{})
	for _, entry := range containers {
		container, ok := entry.(map[string]interface{})
		if !ok || container["made_to_measure"] == nil {
			continue
		}
		if id, ok := container["id"].(string); ok {
			measured[id] = true
		}
		if container["axles"] != nil {
			found = append(found, "container.made_to_measure+axles")
		}
		if obstacles, ok := container["obstacles"].([]interface{}); ok && len(obstacles) > 0 {
			found = append(found, "container.made_to_measure+obstacles")
		}
	}
	fixed, _ := request["fixed_placements"].([]interface{})
	if len(measured) == 0 {
		return found
	}
	for _, entry := range fixed {
		placement, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		if containerType, ok := placement["container_type"].(string); ok && measured[containerType] {
			return append(found, "fixed_placements+container.made_to_measure")
		}
	}
	return found
}

// palletOverhangCombinations are the combinations a pallet with an overhang limit refuses.
// Obstacles and axles are positioned in the declared frame the widened frame moves; doors and
// route corridors would need a wall the overhang crosses; a reserve is a share of a volume the
// limit leaves undefined; a made-to-measure box has no deck. A flat bag beside it is a request
// error instead. O(items + containers).
func palletOverhangCombinations(request map[string]interface{}) []string {
	var found []string
	pallets := false
	containers, _ := request["containers"].([]interface{})
	for _, entry := range containers {
		container, ok := entry.(map[string]interface{})
		if !ok || container["pallet_overhang_limit"] == nil {
			continue
		}
		pallets = true
		directions, _ := container["access_directions"].([]interface{})
		obstacles, _ := container["obstacles"].([]interface{})
		for _, combination := range []struct {
			name    string
			present bool
		}{
			{"access_directions", len(directions) > 0}, {"axles", container["axles"] != nil},
			{"made_to_measure", container["made_to_measure"] != nil}, {"obstacles", len(obstacles) > 0},
			{"void_fill_reserve_ratio", positiveNumber(container["void_fill_reserve_ratio"])},
		} {
			if combination.present {
				found = append(found, "container.pallet_overhang_limit+"+combination.name)
			}
		}
	}
	if !pallets {
		return found
	}
	items, _ := request["items"].([]interface{})
	for _, entry := range items {
		if item, ok := entry.(map[string]interface{}); ok && item["stop_index"] != nil {
			return append(found, "container.pallet_overhang_limit+item.stop_index")
		}
	}
	return found
}

func collect(entries interface{}, scope string, keys []string, found map[string]bool) {
	list, _ := entries.([]interface{})
	for _, entry := range list {
		object, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		for _, key := range keys {
			if _, ok := object[key]; ok {
				found[scope+"."+key] = true
			}
		}
	}
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
