// Policy rules: eligibility that carries a name, a version and a site.
//
// Run it from packvium-go/:
//
//	go run ./examples/policy
//
// Tags already say "these two never share a box" (incompatible_tags) and "this item needs
// that kind of box" (eligible_container_tags). A compliance team needs more than the rule.
// It needs to know which rule refused an item, which version of it, and that a rule written
// for one warehouse does not fire in another.
//
// The request's policy carries that. Each rule has an id, a version, an effective_at and a
// priority, and names exactly one form. This example uses two:
//
//   - separate_tags: no container may hold both tags.
//   - require_container_tag: an item with item_tag may only enter a container with
//     container_tag.
//
// A rule may be scoped with applies_to, here to one facility. The request says which
// facility it ships from in policy.shipment.
//
// This is not the commerce EvaluatePolicy that examples/fulfilment uses. That one answers a
// question about a shipment (may this order fly?) before any packing. This one is part of the
// packing request and constrains every placement.
package main

import (
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/packvium/packvium-go/serialization"
)

type object = map[string]interface{}

// configuration lets counted work decide where the search stops, so a busy host cannot
// change the answer. The wall clock is only a safety fuse against a genuine hang.
// lowest_cost makes the cheap carton the natural choice, so any move into the dearer box is
// the policy's doing.
func configuration() object {
	return object{"objective": "lowest_cost", "time_limit_ms": int64(60_000),
		"effort_budget": object{"max_restarts": int64(8)}}
}

func items() []interface{} {
	return []interface{}{
		object{"id": "power-bank", "quantity": int64(1), "weight": "400 g", "tags": []interface{}{"lithium"},
			"dimensions": object{"length": "150", "width": "80", "height": "30"}},
		object{"id": "bleach", "quantity": int64(1), "weight": "1100 g", "tags": []interface{}{"chemical"},
			"dimensions": object{"length": "90", "width": "90", "height": "250"}},
		object{"id": "coffee", "quantity": int64(2), "weight": "1 kg", "tags": []interface{}{"food"},
			"dimensions": object{"length": "120", "width": "80", "height": "220"}},
	}
}

func carton() object {
	return object{"id": "carton", "cost_minor": int64(80), "max_payload": "15 kg",
		"inner_dimensions": object{"length": "400", "width": "300", "height": "300"}}
}

func dangerousGoodsBox() object {
	return object{"id": "dg-box", "cost_minor": int64(450), "max_payload": "10 kg", "tags": []interface{}{"dangerous_goods"},
		"inner_dimensions": object{"length": "300", "width": "200", "height": "200"}}
}

func rules() []interface{} {
	return []interface{}{
		object{"id": "chemicals-apart-from-food", "version": int64(1), "effective_at": int64(0), "priority": int64(10),
			"separate_tags": object{"tag": "chemical", "from_tag": "food"}},
		// Only the Hamburg site's carrier insists on a rated box for lithium cells.
		object{"id": "lithium-in-dg-box", "version": int64(1), "effective_at": int64(0), "priority": int64(20),
			"applies_to":            object{"facility": "hamburg"},
			"require_container_tag": object{"item_tag": "lithium", "container_tag": "dangerous_goods"}},
	}
}

// pack sends one order with the given rule set; a nil shipment states no facility.
func pack(shipment object, containers []interface{}, ruleSet []interface{}) object {
	// as_of is request data, never the host clock: reading a clock would let one request
	// pack differently on different days.
	policy := object{"as_of": int64(0), "rules": ruleSet}
	if shipment != nil {
		policy["shipment"] = shipment
	}
	result, err := serialization.Pack(object{"units": object{"length": "mm"}, "configuration": configuration(),
		"items": items(), "containers": containers, "policy": policy})
	if err != nil {
		log.Fatal(err)
	}
	return result
}

func show(label string, result object) {
	fmt.Printf("%s: cost %v\n", label, result["score"].([]interface{})[1])
	for _, raw := range result["containers"].([]interface{}) {
		container := raw.(object)
		var contents []string
		for _, placement := range container["placements"].([]interface{}) {
			contents = append(contents, placement.(object)["item_type"].(string))
		}
		sort.Strings(contents)
		fmt.Printf("    %-7s %s\n", container["container_type"], strings.Join(contents, ", "))
	}
	for _, raw := range result["unpacked_items"].([]interface{}) {
		unpacked := raw.(object)
		fmt.Printf("    left behind: %s (%s, %s)\n", unpacked["item_id"], unpacked["reason"], unpacked["proof"].(object)["level"])
		for _, detail := range unpacked["details"].([]interface{}) {
			fmt.Printf("      %s\n", detail)
		}
	}
}

func main() {
	both := []interface{}{carton(), dangerousGoodsBox()}
	hamburg, munich := object{"facility": "hamburg"}, object{"facility": "munich"}

	fmt.Println("one order, packed four ways")
	show("  no rules at all", pack(nil, both, []interface{}{}))
	show("  from hamburg", pack(hamburg, both, rules()))
	show("  from munich", pack(munich, both, rules()))
	show("  facility not stated", pack(nil, both, rules()))

	// Without rules everything shares one carton. separate_tags applies everywhere, so the
	// bleach always gets a carton of its own. require_container_tag applies only in Hamburg,
	// where the power bank moves into the dearer rated box.
	//
	// A facility nobody stated is not a wildcard. A rule that names a facility never takes
	// part in a shipment that does not declare one, so a missing fact cannot quietly switch a
	// site's rule on everywhere.

	// When no offered container can ever satisfy a rule, the refusal is proven from the
	// request alone and cites the rule as id@version. Hamburg without its rated box:
	fmt.Println("\nhamburg, no dangerous-goods box in stock")
	show("  carton only", pack(hamburg, []interface{}{carton()}, rules()))

	// A segregation rule never proves an item unplaceable: whether the bleach fits depends on
	// what else was packed. With one carton left in stock the bleach is left behind, and its
	// reason is the stock that ran out, inferred rather than proven. Only a rule no offered
	// container can ever satisfy is cited on the item itself.
	lastCarton := carton()
	lastCarton["quantity"] = int64(1)
	fmt.Println("\none carton left in stock")
	show("  from munich", pack(munich, []interface{}{lastCarton}, rules()))
}
