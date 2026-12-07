// Checkout: turn a shop's cart into parcels.
//
// Run it from packvium-go/:
//
//	go run ./examples/checkout
//
// This is the shape most projects start from. You already have product rows and cart lines
// in your own format; the library wants a request. So there are two small functions between
// them: toRequest maps your records onto the request, and parcels reads the result back into
// something your checkout page can render. Everything Packvium-specific lives in those two
// functions, and the rest of the shop never sees a tick or a placement.
//
// The request is a plain map, the same JSON every Packvium engine reads, so the mapping below
// works unchanged if you later move the solve to another language or a queue worker.
package main

import (
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/packvium/packvium-go/serialization"
)

type object = map[string]interface{}
type list = []interface{}

type product struct {
	sizeCM     [3]int64
	weightG    int64
	thisSideUp bool
}

type box struct {
	id        string
	innerCM   [3]int64
	maxKG     int64
	costCents int64
}

// products is your product table. Sizes in centimetres and weights in grams, as a shop
// usually has them.
var products = map[string]product{
	"kettle":     {[3]int64{24, 22, 26}, 1300, true},
	"mug":        {[3]int64{12, 9, 10}, 350, false},
	"cookbook":   {[3]int64{28, 22, 3}, 900, false},
	"floor-lamp": {[3]int64{150, 30, 30}, 4200, false},
}

// boxes are the cartons on your packing bench, with what each one costs you in cents.
var boxes = []box{
	{"small", [3]int64{30, 25, 15}, 5, 45},
	{"medium", [3]int64{40, 30, 30}, 12, 80},
	{"large", [3]int64{60, 40, 40}, 20, 140},
}

// cartLine is one SKU and its quantity, in the order the shopper added it.
type cartLine struct {
	sku      string
	quantity int64
}

func measures(edges [3]int64) object {
	return object{"length": fmt.Sprint(edges[0]), "width": fmt.Sprint(edges[1]), "height": fmt.Sprint(edges[2])}
}

// toRequest is your cart as a Packvium request.
func toRequest(cart []cartLine) object {
	items := list{}
	for _, line := range cart {
		row := products[line.sku]
		items = append(items, object{
			"id":           line.sku,
			"quantity":     line.quantity,
			"weight":       fmt.Sprintf("%d g", row.weightG),
			"keep_upright": row.thisSideUp,
			"dimensions":   measures(row.sizeCM),
		})
	}
	containers := list{}
	for _, carton := range boxes {
		containers = append(containers, object{
			"id":               carton.id,
			"max_payload":      fmt.Sprintf("%d kg", carton.maxKG),
			"cost_minor":       carton.costCents,
			"inner_dimensions": measures(carton.innerCM),
		})
	}
	return object{
		"units": object{"length": "cm"},
		"configuration": object{
			// Pay as little as possible for cartons, after packing everything that fits.
			"objective": "lowest_cost",
			// Counted work decides where the search stops, so the same cart always gets the
			// same parcels. The time limit is a fuse against a hang, not a search limit.
			"effort_budget": object{"max_candidates_evaluated": int64(200000)},
			"time_limit_ms": int64(60000),
		},
		"items":      items,
		"containers": containers,
	}
}

type parcel struct {
	box      string
	contents map[string]int
	weight   string
}

// parcels is the parcels to ship, and the SKUs that fit no carton you stock.
func parcels(cart []cartLine) ([]parcel, []string) {
	result, err := serialization.Pack(toRequest(cart))
	if err != nil {
		log.Fatal(err)
	}
	var shipped []parcel
	for _, raw := range result["containers"].([]interface{}) {
		container := raw.(object)
		contents := map[string]int{}
		for _, placement := range container["placements"].([]interface{}) {
			contents[placement.(object)["item_type"].(string)]++
		}
		gross := container["gross_weight"].(object)
		// value is the exact weight rendered in unit; here that is whole grams.
		shipped = append(shipped, parcel{container["container_type"].(string), contents,
			fmt.Sprintf("%v %v", gross["value"], gross["unit"])})
	}
	// An item that fits nowhere is not an error. It comes back with a reason, and the rest
	// of the cart is still packed.
	seen := map[string]bool{}
	var leftOut []string
	for _, entry := range result["unpacked_items"].([]interface{}) {
		sku := entry.(object)["item_type"].(string)
		if !seen[sku] {
			seen[sku] = true
			leftOut = append(leftOut, sku)
		}
	}
	sort.Strings(leftOut)
	return shipped, leftOut
}

func show(title string, cart []cartLine) {
	shipped, leftOut := parcels(cart)
	fmt.Printf("\n%s\n", title)
	boxCost := int64(0)
	for number, shippedParcel := range shipped {
		skus := make([]string, 0, len(shippedParcel.contents))
		for sku := range shippedParcel.contents {
			skus = append(skus, sku)
		}
		sort.Strings(skus)
		listed := make([]string, len(skus))
		for index, sku := range skus {
			listed[index] = fmt.Sprintf("%d x %s", shippedParcel.contents[sku], sku)
		}
		fmt.Printf("  parcel %d: %-6s %7s  %s\n", number+1, shippedParcel.box, shippedParcel.weight, strings.Join(listed, ", "))
		for _, carton := range boxes {
			if carton.id == shippedParcel.box {
				boxCost += carton.costCents
			}
		}
	}
	fmt.Printf("  cartons cost %d cents\n", boxCost)
	for _, sku := range leftOut {
		fmt.Printf("  %s fits none of our cartons: ship it in its own packaging\n", sku)
	}
}

func main() {
	show("a small order", []cartLine{{"mug", 2}, {"cookbook", 1}})
	show("a bigger order", []cartLine{{"kettle", 4}, {"mug", 6}, {"cookbook", 4}})
	show("an order with something oversized", []cartLine{{"floor-lamp", 1}, {"mug", 4}})
}
