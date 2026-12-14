// Stacking groups: which goods may rest directly on which.
//
// Run it from packvium-go/:
//
//	go run ./examples/stacking_groups
//
// A warehouse rule often reads "glass carries only glass or cartons, never drums". The older
// fields cannot say it. stackable false forbids everything on top. incompatible_tags keeps two
// items out of the same container, which is far stronger than "not on top of".
//
// Two item fields say it exactly. stacking_group names an item's class.
// accepts_stacking_groups lists the classes an item may carry directly on its top face. An
// empty list means anything may rest on it. A non-empty list is closed: an item with no class
// is in no list, so it is refused too.
//
// The scene is one loading bay with room for one crate on the floor and one on top. The same
// goods are packed without the rule and with it.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/packvium/packvium-go/serialization"
	"github.com/packvium/packvium-go/validation"
)

type object = map[string]interface{}

// crate is one 1200 x 800 x 500 mm crate: exactly the bay's floor, so a second one must
// stack. An empty group leaves the crate unclassified, and nil accepts leaves its top open.
func crate(id, group string, accepts []interface{}, onFloor bool) object {
	item := object{"id": id, "quantity": int64(1), "weight": "200 kg",
		"dimensions": object{"length": "1200", "width": "800", "height": "500"}}
	if group != "" {
		item["stacking_group"] = group
	}
	if accepts != nil {
		item["accepts_stacking_groups"] = accepts
	}
	if onFloor {
		item["must_be_on_floor"] = true
	}
	return item
}

// request is the goods in bays of the given height; bays of 0 leaves the stock unlimited.
func request(items []interface{}, bays int64, height string) object {
	bay := object{"id": "bay", "max_payload": "2000 kg",
		"inner_dimensions": object{"length": "1200", "width": "800", "height": height}}
	if bays > 0 {
		bay["quantity"] = bays
	}
	// Counted work decides where the search stops, so a busy host cannot change the answer.
	// The wall clock is only a safety fuse against a genuine hang.
	return object{"units": object{"length": "mm"},
		"configuration": object{"time_limit_ms": int64(60_000), "effort_budget": object{"max_restarts": int64(8)}},
		"items":         items, "containers": []interface{}{bay}}
}

// show prints each bay's stack from the floor up, then what was left behind and why.
func show(label string, packing object) object {
	result, err := serialization.Pack(packing)
	check(err)
	containers := result["containers"].([]interface{})
	fmt.Printf("%s: %d bay(s)\n", label, len(containers))
	for number, raw := range containers {
		stack := append([]interface{}(nil), raw.(object)["placements"].([]interface{})...)
		sort.SliceStable(stack, func(a, b int) bool { return height(stack[a]) < height(stack[b]) })
		names := make([]string, len(stack))
		for index, placement := range stack {
			names[index] = placement.(object)["item_type"].(string)
		}
		fmt.Printf("    bay %d, floor up: %s\n", number+1, strings.Join(names, ", "))
	}
	for _, raw := range result["unpacked_items"].([]interface{}) {
		unpacked := raw.(object)
		fmt.Printf("    left behind: %s (%s)\n", unpacked["item_id"], unpacked["reason"])
	}
	return result
}

// height is a placement's z in exact ticks.
func height(placement interface{}) int64 {
	return placement.(object)["position"].(object)["z"].(object)["ticks"].(int64)
}

func main() {
	// The glass crate must stand on the floor. Without that the solver would simply put the
	// drum underneath it: the rule judges only what rests on glass, and glass on a drum is
	// allowed. Pinning the glass down makes "drum on glass" the only way to fit both.
	glassFree := crate("glass", "A", nil, true)
	glassRuled := crate("glass", "A", []interface{}{"A", "B"}, true)
	drum := crate("drum", "C", nil, false)

	fmt.Println("one bay, glass on the floor, a drum to load")
	free := show("  without the rule", request([]interface{}{glassFree, drum}, 1, "1000"))
	show("  with the rule   ", request([]interface{}{glassRuled, drum}, 1, "1000"))

	// The drum is left behind, but its reason is not stacking_group_incompatible. The floor is
	// always a legal place as far as this rule goes, so the rule alone never proves an item
	// unplaceable. What left the drum out is that the one bay's floor was taken.
	//
	// The rule's own code appears where a plan is checked. Validate the first answer against
	// the request that carries the rule, and the drum resting on the glass is named.
	fmt.Println("\nthe first plan, checked against the rule")
	requestJSON, err := json.Marshal(request([]interface{}{glassRuled, drum}, 1, "1000"))
	check(err)
	resultJSON, err := json.Marshal(free)
	check(err)
	issues, err := validation.ValidateResult(requestJSON, resultJSON)
	check(err)
	for _, issue := range issues {
		fmt.Printf("  %s: %s\n", issue.Code, issue.Detail)
	}

	// With bays to spare the rule costs a bay instead of an item.
	fmt.Println("\nthe same rule, three other scenes")
	show("  unlimited bays, with the rule", request([]interface{}{glassRuled, drum}, 0, "1000"))

	// A non-empty list is closed. A pallet nobody classified has no group, so it is in no list
	// and the glass refuses it as it refused the drum. A forgotten classification fails closed,
	// never open. The two crates cannot share the bay, and either one fills it alone, so one of
	// them is left behind.
	show("  glass and an unclassified pallet", request([]interface{}{glassRuled, crate("pallet", "", nil, false)}, 1, "1000"))

	// The rule is direct, not transitive. A carton (group B) may rest on the glass, and the
	// carton has no list of its own, so the drum may rest on the carton. The glass's list says
	// nothing about what sits two levels up: the weight of the whole column is the job of
	// max_top_load, max_stacked_items and max_stack_density.
	show("  a taller bay with a carton between",
		request([]interface{}{glassRuled, crate("carton", "B", nil, false), drum}, 1, "1500"))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
