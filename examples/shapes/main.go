// Shapes: items that do not fill their box.
//
// Run it from packvium-go/:
//
//	go run ./examples/shapes
//
// By default an item is its box. Two opt-in shapes narrow that: a convex_hull item occupies
// only the solid its vertices span, and a compressible item gives up part of its height
// under the load resting on it. The last two sections are containers rather than items: a
// bag whose sides fold out (gusseted_bag) holds a thicker load than a flat one of the same
// width, and a pouch with a bottom gusset can stand up on it.
// All of it goes through serialization.Pack, which answers in the
// same JSON shape every engine returns, so everything read here is the cross-language
// contract rather than a Go type.
package main

import (
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/serialization"
)

type object = map[string]interface{}

// summarise runs one request and prints only what the shape changed: containers and
// refusals.
func summarise(label string, request object) {
	result := pack(request)
	containers := result["containers"].([]interface{})
	placed := 0
	for _, container := range containers {
		placed += len(container.(object)["placements"].([]interface{}))
	}
	fmt.Printf("  %-22s %-10s %d container(s), %d placed, %d refused\n", label, result["status"],
		len(containers), placed, len(result["unpacked_items"].([]interface{})))
}

func pack(request object) object {
	request["units"] = object{"length": "mm"}
	// An example must not change answer merely because the host was busy. These solves need
	// a fraction of the budget; the generous wall-clock value is only a safety fuse, so a
	// loaded machine cannot cut the multi-start portfolio short and let a different start win.
	request["configuration"] = object{"time_limit_ms": int64(60_000)}
	result, err := serialization.Pack(request)
	if err != nil {
		log.Fatal(err)
	}
	return result
}

func crate(length, width, height string) []interface{} {
	return []interface{}{object{"id": "crate", "inner_dimensions": object{"length": length, "width": width, "height": height}}}
}

func vertices(points ...[3]string) []interface{} {
	list := make([]interface{}, len(points))
	for index, point := range points {
		list[index] = object{"x": point[0], "y": point[1], "z": point[2]}
	}
	return list
}

// Two triangular prisms, each cut from the same 100 mm cube along the diagonal. Their
// bounding boxes are identical and fill the crate on their own, so as cuboids the second
// one has nowhere to go. As hulls they are complementary halves and share the crate exactly:
// the collision test is an exact integer separating-axis test on the vertices.
//
// The hull is given in the item's own coordinates, in the request's length unit, and must
// fit inside the declared dimensions: the box still bounds the item, the hull only says how
// much of it is solid.
var (
	lowerWedge = vertices([3]string{"0", "0", "0"}, [3]string{"100", "0", "0"}, [3]string{"0", "100", "0"},
		[3]string{"0", "0", "100"}, [3]string{"100", "0", "100"}, [3]string{"0", "100", "100"})
	upperWedge = vertices([3]string{"100", "100", "0"}, [3]string{"100", "0", "0"}, [3]string{"0", "100", "0"},
		[3]string{"100", "100", "100"}, [3]string{"100", "0", "100"}, [3]string{"0", "100", "100"})
)

func wedge(id string, hull []interface{}) object {
	item := object{"id": id, "quantity": int64(1),
		"dimensions": object{"length": "100", "width": "100", "height": "100"},
		"weight":     object{"value": "1", "unit": "kg"}}
	if hull != nil {
		item["shape_type"] = "convex_hull"
		item["hull_vertices"] = hull
	}
	return item
}

// compression_ratio is the fraction of its own height an item may lose under load -- 0.25
// gives up at most a quarter -- and the mass above decides how much it actually gives.
// Past max_compression_pressure_kpa the item is crushed and the load is refused instead.
// must_be_on_floor keeps the cushion underneath, or nothing would bear on it.
func cushion(crushKPA int64) object {
	return object{"id": "cushion", "quantity": int64(1),
		"dimensions":       object{"length": "100", "width": "100", "height": "100"},
		"weight":           object{"value": "2", "unit": "kg"},
		"must_be_on_floor": true, "shape_type": "compressible", "compression_ratio": 0.25,
		"max_compression_pressure_kpa": crushKPA}
}

func brick(kilograms int) object {
	return object{"id": "brick", "quantity": int64(1),
		"dimensions": object{"length": "100", "width": "100", "height": "100"},
		"weight":     object{"value": fmt.Sprint(kilograms), "unit": "kg"}}
}

// load is one crate, one cushion, one brick; only the brick's mass changes.
func load(label string, kilograms int) {
	result := pack(object{"items": []interface{}{cushion(100), brick(kilograms)}, "containers": crate("100", "100", "200")})
	unused := result["score"].([]interface{})[3]
	fmt.Printf("  %-22s %d container(s), unused volume %v ppm\n", label, len(result["containers"].([]interface{})), unused)
}

func main() {
	fmt.Println("convex_hull -- two complementary wedges cut from one cube")
	summarise("as cuboids", object{"items": []interface{}{wedge("wedge-lower", nil), wedge("wedge-upper", nil)},
		"containers": crate("100", "100", "100")})
	summarise("as hulls", object{"items": []interface{}{wedge("wedge-lower", lowerWedge), wedge("wedge-upper", upperWedge)},
		"containers": crate("100", "100", "100")})

	// The crate is 100 x 100 x 200 and the items are 100 mm cubes, so rigidly they fill it
	// exactly. Under 101 kg the cushion gives up part of its quarter, the pair still ships as
	// one stack, and the volume it stopped occupying shows up as unused. One more kilogram
	// crosses 100 kPa over the cushion's 0.01 m^2 face: the stack is refused, the brick opens
	// a second crate, and half of each crate is empty.
	fmt.Println("\ncompressible -- a cushion that yields to the load above it")
	load("brick 101 kg", 101)
	load("brick 102 kg", 102)

	// The two wedges above are mirror images of each other, so the six rotations a box knows
	// -- each one a permutation of the axes -- can turn the lower wedge into the upper one.
	// Two copies of the same wedge are a different problem: the second copy must be turned
	// half a revolution about the vertical axis to meet the first along the diagonal, and
	// that is a signed rotation, -L-W+H, which no permutation of the axes reaches.
	//
	// A convex_hull item may list all 24 proper rotations of a cube. The six legacy codes
	// keep their names and stay the default list, so a request that names no signed code is
	// answered exactly as before; a signed code on anything but a hull is refused.
	var everyRotation []interface{}
	for _, rotation := range domain.EveryRotation() {
		everyRotation = append(everyRotation, string(rotation))
	}
	fmt.Println("\nconvex_hull -- two copies of one wedge")
	summarise("six rotations", twoCopies(nil))
	summarise("all 24 rotations", twoCopies(everyRotation))
	fmt.Printf("  %-22s %s\n", "orientations used", orientations(twoCopies(everyRotation)))

	// A flat bag (deformable_boundary.kind: flat_bag) is a pouch with no sides: whatever goes
	// in pushes its two faces apart, and the bag's width pays for that thickness. Its rule is
	// b + c <= W -- the load's width plus its thickness within the bag's flat width. A
	// gusseted bag folds extra material into its sides, side_gusset_depth of it, so the same
	// rule reads b + c <= W + G. Everything else about the bag is the flat bag's.
	//
	// The books are 100 mm wide and 20 mm thick, and the pouch is 150 mm wide. Flat, it holds
	// 50 mm of thickness, so two books; a 25 mm gusset lets it hold 75 mm, so three.
	fmt.Println("\ndeformable_boundary -- one pouch, flat and gusseted")
	summarise("flat_bag", pouch(object{"kind": "flat_bag"}))
	summarise("gusseted_bag, 25 mm", pouch(object{"kind": "gusseted_bag", "side_gusset_depth": "25"}))

	standingPouch()
}

// standingPouch shows a bottom gusset: one panel of depth K folded into the closed end of the
// bag. Opened, it lets the pouch stand on it: "orientation": "standing" inside
// deformable_boundary. On the Go ContainerSpec the same two facts are the fields
// BottomGussetDepth and BagOrientation. Standing needs a bottom gusset, so one without it is
// refused.
//
// Standing turns the frame. The bag's length becomes the vertical axis, so the solving frame
// is W x H x L: x across the bag's width, y through its depth, z up the bag. Two loops of film
// bound the load: a + b <= W + G round the section, and 2(b + c) <= 2L + K down the front,
// across the bottom and up the back.
//
// The bottles are 150 mm tall and may only stand upright (LWH). Lying flat, the pouch is
// 100 mm thick, so no rotation they allow fits, and each is refused as rotation_restricted.
// Standing, the pouch is 300 mm tall. Two bottles fill its 150 mm section (50 + 100); a third
// would need 200.
func standingPouch() {
	fmt.Println("\nbottom_gusset_depth: one pouch, lying flat and standing")
	for _, choice := range []struct {
		label    string
		boundary object
	}{
		{"flat, 60 mm gusset", object{"kind": "gusseted_bag", "bottom_gusset_depth": "60"}},
		{"standing, 60 mm gusset", object{"kind": "gusseted_bag", "bottom_gusset_depth": "60", "orientation": "standing"}},
	} {
		result := pack(bottles(choice.boundary))
		unpacked := result["unpacked_items"].([]interface{})
		fmt.Printf("  %-22s %d pouch(es), %d refused %s\n", choice.label, len(result["containers"].([]interface{})),
			len(unpacked), reasons(unpacked))
		// achieved_dimensions is the parcel as it stands, in the standing frame: what a
		// carrier measures, and what dimensional weight is billed on.
		for _, container := range result["containers"].([]interface{}) {
			achieved := container.(object)["achieved_dimensions"].(object)
			fmt.Printf("  %-22s achieved %s x %s x %s mm (across, deep, tall)\n", "", measure(achieved["length"]),
				measure(achieved["width"]), measure(achieved["height"]))
		}
	}
}

func bottles(boundary object) object {
	bottle := object{"id": "bottle", "quantity": int64(3), "weight": "300 g", "allowed_rotations": []interface{}{"LWH"},
		"dimensions": object{"length": "50", "width": "50", "height": "150"}}
	return object{"items": []interface{}{bottle}, "containers": []interface{}{object{"id": "pouch", "quantity": int64(1),
		"deformable_boundary": boundary, "inner_dimensions": object{"length": "300", "width": "150", "height": "100"}}}}
}

// reasons is the distinct refusal reasons, sorted, in the bracketed list notation every
// Packvium language's output shares.
func reasons(unpacked []interface{}) string {
	seen := map[string]bool{}
	var distinct []string
	for _, entry := range unpacked {
		reason := entry.(object)["reason"].(string)
		if !seen[reason] {
			seen[reason] = true
			distinct = append(distinct, "'"+reason+"'")
		}
	}
	sort.Strings(distinct)
	return "[" + strings.Join(distinct, ", ") + "]"
}

func measure(value interface{}) string { return value.(object)["value"].(string) }

// twoCopies is two copies of the lower wedge in one crate, with rotations listed when given.
func twoCopies(rotations []interface{}) object {
	item := wedge("wedge", lowerWedge)
	item["quantity"] = int64(2)
	if rotations != nil {
		item["allowed_rotations"] = rotations
	}
	return object{"items": []interface{}{item}, "containers": crate("100", "100", "100")}
}

// orientations lists the orientation of every placement, in result order.
func orientations(request object) string {
	var used []string
	for _, container := range pack(request)["containers"].([]interface{}) {
		for _, placement := range container.(object)["placements"].([]interface{}) {
			used = append(used, placement.(object)["orientation"].(string))
		}
	}
	return strings.Join(used, ", ")
}

func pouch(boundary object) object {
	book := object{"id": "book", "quantity": int64(4), "weight": "300 g", "allowed_rotations": []interface{}{"LWH"},
		"dimensions": object{"length": "200", "width": "100", "height": "20"}}
	return object{"items": []interface{}{book}, "containers": []interface{}{object{"id": "pouch", "quantity": int64(1),
		"deformable_boundary": boundary, "inner_dimensions": object{"length": "300", "width": "150", "height": "100"}}}}
}
