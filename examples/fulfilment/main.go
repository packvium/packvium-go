// Fulfilment: from a paid order to labelled parcels -- eligibility, packing, a second
// opinion, a price.
//
// Run it from packvium-go/:
//
//	go run ./examples/fulfilment
//
// examples/checkout maps a cart onto a request and reads the parcels back. A warehouse needs
// more around that call, and this example wires the pieces in the order a fulfilment job runs
// them:
//
//  1. commerce.EvaluatePolicy decides which carrier service the order may use at all.
//  2. serialization.Pack packs it, under the rules the goods come with.
//  3. validation.ValidateResult checks the plan against the request with code that shares
//     nothing with the solver, so a parcel is never labelled on the solver's word alone.
//  4. commerce.Quote prices every parcel from the tariff version you pinned.
//
// Two kinds of trouble are kept apart on purpose. A request that is wrong (a quantity of zero
// from a bad import) returns a *domain.InvalidRequestError, and the job puts the order on
// hold. An item that fits no carton is not an error: the rest of the order ships and the item
// is handed to freight.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"sort"
	"strings"

	"github.com/packvium/packvium-go/commerce"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/serialization"
	"github.com/packvium/packvium-go/validation"
)

type object = map[string]interface{}
type list = []interface{}

// Results carry exact integers: 16 000 length ticks to the millimetre, 8 000 000 weight ticks
// to the gram. A carrier bills whole millimetres and grams, rounded up.
const (
	ticksPerMM   = 16000
	ticksPerGram = 8000000
)

// document is what you publish: one tariff per carrier service, and the rules that say what
// may ship how. You would load this from your own storage; a version's number is its position
// in the list, so `tariff_version: 1` below always means the same prices.
var document = object{
	"tariffs": list{
		object{
			"carrier_id": "postway", "service_id": "air",
			"versions": list{object{
				"effective_at":                  0,
				"dimensional_weight_divisor":    5000,
				"cost_per_dimensional_kg_minor": object{"domestic": 520, "eu": 890},
				"minimum_charge_minor":          950,
				"fuel_surcharge_permille":       140,
				"accessorials":                  list{},
			}},
		},
		object{
			"carrier_id": "postway", "service_id": "ground",
			"versions": list{object{
				"effective_at":                  0,
				"dimensional_weight_divisor":    6000,
				"cost_per_dimensional_kg_minor": object{"domestic": 210, "eu": 380},
				"minimum_charge_minor":          590,
				"fuel_surcharge_permille":       90,
				"accessorials":                  list{},
			}},
		},
	},
	"policy_rules": list{
		object{
			"rule_id": "lithium-stays-on-the-ground",
			"versions": list{object{
				"scope": "service", "action": "reject", "priority": 10, "effective_at": 0,
				"reason": "lithium batteries do not fly with this carrier",
				"predicates": list{
					object{"scope": "service", "field": "service", "operator": "equals", "value": "air"},
					object{"scope": "service", "field": "battery", "operator": "equals", "value": "lithium"},
				},
			}},
		},
	},
	"catalogs": list{},
}

// product is one SKU. rules holds only the rules a product actually has; an absent field
// means "no rule".
type product struct {
	mm      [3]int64
	grams   int64
	battery string
	rules   object
}

var products = map[string]product{
	"laptop":  {[3]int64{360, 250, 30}, 2100, "lithium", object{}},
	"monitor": {[3]int64{680, 430, 140}, 5400, "", object{"keep_upright": true, "stackable": false}},
	"bleach": {[3]int64{90, 90, 280}, 1100, "", object{"keep_upright": true,
		"tags": list{"chemical"}, "incompatible_tags": list{"food"}}},
	"coffee": {[3]int64{120, 80, 220}, 1000, "", object{"tags": list{"food"}}},
	"desk":   {[3]int64{1600, 800, 60}, 28000, "", object{}},
}

type box struct {
	id        string
	mm        [3]int64
	tareGrams int64
	maxKG     int64
	costMinor int64
}

var boxes = []box{
	{"S", [3]int64{300, 200, 300}, 180, 8, 50},
	{"M", [3]int64{400, 300, 300}, 260, 15, 85},
	{"L", [3]int64{700, 450, 450}, 520, 25, 160},
}

type orderLine struct {
	sku      string
	quantity int64
}

type order struct {
	id, zone, service string
	lines             []orderLine
}

func measures(edges [3]int64) object {
	return object{"length": fmt.Sprint(edges[0]), "width": fmt.Sprint(edges[1]), "height": fmt.Sprint(edges[2])}
}

// allowedService is the service the customer chose, or ground when a rule forbids it, and why.
func allowedService(placed order) (string, string) {
	for _, line := range placed.lines {
		battery := products[line.sku].battery
		if battery == "" {
			battery = "none"
		}
		result, err := commerce.EvaluatePolicy(document, object{
			"scope":   "service",
			"context": object{"service": placed.service, "battery": battery},
			"as_of":   0,
		})
		check(err)
		if allowed, _ := member(result, "decision", "allowed").(bool); !allowed {
			return "ground", fmt.Sprintf("%s: %v", line.sku, member(result, "decision", "citation", "reason"))
		}
	}
	return placed.service, ""
}

func packingRequest(placed order) object {
	items := list{}
	for _, line := range placed.lines {
		sku := products[line.sku]
		item := object{"id": line.sku, "quantity": line.quantity, "weight": fmt.Sprintf("%d g", sku.grams),
			"dimensions": measures(sku.mm)}
		for rule, value := range sku.rules {
			item[rule] = value
		}
		items = append(items, item)
	}
	containers := list{}
	for _, carton := range boxes {
		containers = append(containers, object{"id": carton.id, "inner_dimensions": measures(carton.mm),
			"cost_minor": carton.costMinor, "tare_weight": fmt.Sprintf("%d g", carton.tareGrams),
			"max_payload": fmt.Sprintf("%d kg", carton.maxKG)})
	}
	return object{
		"units": object{"length": "mm"},
		"configuration": object{
			"objective": "lowest_cost",
			// Nothing may hang in the air: three quarters of every base must rest on something.
			"minimum_support_ratio": 0.75,
			"effort_budget":         object{"max_candidates_evaluated": int64(200000)},
			"time_limit_ms":         int64(60000),
		},
		"items":      items,
		"containers": containers,
	}
}

// price sends one parcel through the pinned tariff, in whole grams and millimetres rounded
// up. The answer is either a quote or a rejection with a code: a zone the tariff does not
// price is never a zero.
func price(container object, service, zone string) commerce.Result {
	grams := roundedUp(container["gross_weight"].(object)["ticks"], ticksPerGram)
	volume := big.NewInt(1)
	outer := container["outer_dimensions"].(object)
	for _, edge := range []string{"length", "width", "height"} {
		volume.Mul(volume, roundedUp(outer[edge].(object)["ticks"], ticksPerMM))
	}
	result, err := commerce.Quote(document, object{
		"carrier_id": "postway", "service_id": service, "tariff_version": 1,
		"zone": zone, "actual_weight_g": grams, "volume_mm3": volume,
	})
	check(err)
	return result
}

func fulfil(placed order) {
	fmt.Printf("\norder %s to zone %s, customer chose %s\n", placed.id, placed.zone, placed.service)
	service, why := allowedService(placed)
	if why != "" {
		fmt.Printf("  moved to %s: %s\n", service, why)
	}

	request := packingRequest(placed)
	requestJSON, err := json.Marshal(request)
	check(err)
	result, err := serialization.Pack(request)
	var refusal *domain.InvalidRequestError
	if errors.As(err, &refusal) {
		// Field is a JSON Pointer into the request, Reason one of a closed set.
		fmt.Printf("  on hold: %s at %s (%s)\n", refusal.Reason, refusal.Field, refusal.Detail)
		return
	}
	check(err)

	resultJSON, err := json.Marshal(result)
	check(err)
	issues, err := validation.ValidateResult(requestJSON, resultJSON)
	check(err)
	if len(issues) > 0 {
		described := make([]string, len(issues))
		for index, issue := range issues {
			described[index] = issue.Code + ": " + issue.Detail
		}
		fmt.Println("  on hold: the plan failed its check: " + strings.Join(described, "; "))
		return
	}
	containers := result["containers"].([]interface{})
	fmt.Printf("  plan checked: %d parcel(s), no issues\n", len(containers))

	answers := make([]commerce.Result, len(containers))
	for index, container := range containers {
		answers[index] = price(container.(object), service, placed.zone)
	}
	for _, answer := range answers {
		if member(answer, "status") != "ok" {
			fmt.Printf("  on hold: no %s price for zone %s (%v)\n", service, placed.zone, member(answer, "error", "code"))
			return
		}
	}

	total := big.NewInt(0)
	for index, raw := range containers {
		container := raw.(object)
		fmt.Printf("  %-4s %s\n", container["id"], contentsOf(container))
		quoted := func(key string) interface{} { return member(answers[index], "quote", key) }
		total.Add(total, roundedUp(quoted("total_minor"), 1))
		fmt.Printf("       %v g on the scale, billed as %v g, %v minor units\n",
			quoted("actual_weight_g"), quoted("billed_weight_g"), quoted("total_minor"))
	}
	fmt.Printf("  shipping by %s: %s minor units\n", service, total)

	for _, raw := range result["unpacked_items"].([]interface{}) {
		entry := raw.(object)
		fmt.Printf("  %s goes to freight: %s\n", entry["item_id"], entry["reason"])
	}
}

// contentsOf lists a parcel's SKUs with their counts, alphabetically.
func contentsOf(container object) string {
	counts := map[string]int{}
	for _, placement := range container["placements"].([]interface{}) {
		counts[placement.(object)["item_type"].(string)]++
	}
	skus := make([]string, 0, len(counts))
	for sku := range counts {
		skus = append(skus, sku)
	}
	sort.Strings(skus)
	listed := make([]string, len(skus))
	for index, sku := range skus {
		listed[index] = fmt.Sprintf("%d x %s", counts[sku], sku)
	}
	return strings.Join(listed, ", ")
}

// roundedUp is an exact integer from a result, divided by unit and rounded up.
func roundedUp(value interface{}, unit int64) *big.Int {
	exact, ok := new(big.Int).SetString(fmt.Sprint(value), 10)
	if !ok {
		log.Fatalf("not an integer: %v", value)
	}
	divisor := big.NewInt(unit)
	quotient, remainder := new(big.Int).QuoRem(exact, divisor, new(big.Int))
	if remainder.Sign() > 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	return quotient
}

// member walks nested commerce result objects by key.
func member(result commerce.Result, path ...string) interface{} {
	var value interface{} = result
	for _, key := range path {
		value, _ = value.(*commerce.Object).Get(key)
	}
	return value
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	fulfil(order{"A-1001", "domestic", "air", []orderLine{{"coffee", 6}, {"bleach", 2}}})
	fulfil(order{"A-1002", "eu", "air", []orderLine{{"laptop", 1}, {"monitor", 1}, {"desk", 1}}})
	fulfil(order{"A-1003", "domestic", "ground", []orderLine{{"coffee", 0}}})
	fulfil(order{"A-1004", "overseas", "ground", []orderLine{{"coffee", 1}}})
}
