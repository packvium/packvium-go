package serialization

import (
	"runtime"
	"testing"
)

// Max_containers caps the boxes the billed weight ceiling charges. Three 1,000 mm boxes
// bill past 2^63 - 1 weight ticks together (divisor 1, in mm and lb).

const billedDetail = "must bill at most 9223372036854775807 weight ticks in all across the containers the items can open"

type boxType struct {
	side  string
	stock interface{} // an int64, or nil for unlimited stock
}

func billedRequest(objective string, limit interface{}, boxes ...boxType) map[string]interface{} {
	request := validRequest()
	configuration := map[string]interface{}{"solver_profile": "fast", "objective": objective, "dimensional_weight_divisor": int64(1),
		"dimensional_weight_length_unit": "mm", "dimensional_weight_weight_unit": "lb", "max_containers": limit}
	request["configuration"] = configuration
	firstItem(request)["quantity"] = int64(3)
	containers := make([]interface{}, len(boxes))
	for index, box := range boxes {
		container := map[string]interface{}{"id": "box-" + string(rune('a'+index)), "inner_dimensions": sidesOf(box.side, box.side, box.side)}
		if box.stock != nil {
			container["quantity"] = box.stock
		}
		if objective == "lowest_landed_cost" {
			container["rate_table"] = map[string]interface{}{"weight_brackets_g": []interface{}{int64(1000), int64(500000000000)},
				"prices_minor": []interface{}{int64(500), int64(900)}}
		}
		containers[index] = container
	}
	request["containers"] = containers
	return request
}

func assertBilledRefusal(t *testing.T, name string, request map[string]interface{}) {
	t.Helper()
	err := checkRequest(request)
	if err == nil {
		t.Errorf("%s: admitted", name)
		return
	}
	if err.Error() != "invalid_request: /containers: "+billedDetail {
		t.Errorf("%s: %v", name, err)
	}
}

func TestALimitBelowTheBoxesTheStockCouldOpenIsAdmitted(t *testing.T) {
	for _, objective := range []string{"shipping_cost", "lowest_landed_cost"} {
		for _, limit := range []int64{1, 2} {
			request := billedRequest(objective, limit, boxType{"1000", int64(3)})
			if err := checkRequest(request); err != nil {
				t.Errorf("%s with %d refused: %v", objective, limit, err)
			}
			answer, err := Pack(billedRequest(objective, limit, boxType{"1000", int64(3)}))
			if err != nil {
				t.Fatalf("%s with %d: %v", objective, limit, err)
			}
			if containers := answer["containers"].([]interface{}); len(containers) != 1 {
				t.Errorf("%s with %d: %d boxes", objective, limit, len(containers))
			}
		}
	}
}

func TestALimitThatLetsThreeBoxesOpenIsStillRefused(t *testing.T) {
	for _, objective := range []string{"shipping_cost", "lowest_landed_cost"} {
		for name, limit := range map[string]interface{}{"equal": int64(3), "above the stock": int64(5), "null": nil} {
			assertBilledRefusal(t, objective+" "+name, billedRequest(objective, limit, boxType{"1000", int64(3)}))
		}
	}
}

func TestUnlimitedStockIsChargedOnlyUpToTheLimit(t *testing.T) {
	if err := checkRequest(billedRequest("shipping_cost", int64(1), boxType{"1000", nil})); err != nil {
		t.Errorf("a limit of one refused: %v", err)
	}
	assertBilledRefusal(t, "limit 3", billedRequest("shipping_cost", int64(3), boxType{"1000", nil}))
	assertBilledRefusal(t, "no limit", billedRequest("shipping_cost", nil, boxType{"1000", nil}))
}

func TestTheDearestTypesAreChargedFirstWhateverTheCatalogueOrder(t *testing.T) {
	for _, order := range [][]boxType{{{"1300", int64(1)}, {"1000", int64(3)}}, {{"1000", int64(3)}, {"1300", int64(1)}}} {
		if err := checkRequest(billedRequest("shipping_cost", int64(1), order...)); err != nil {
			t.Errorf("one dearest box refused: %v", err)
		}
		assertBilledRefusal(t, "two", billedRequest("shipping_cost", int64(2), order...))
	}
	assertBilledRefusal(t, "dearest listed last", billedRequest("shipping_cost", int64(1), boxType{"1000", int64(3)}, boxType{"2000", int64(1)}))
	assertBilledRefusal(t, "one box over the ceiling", billedRequest("shipping_cost", int64(1), boxType{"2000", int64(3)}))
}

func TestTheItemWeightTheOuterSizeAndTheOverhangStillCountUnderALimit(t *testing.T) {
	heavy := billedRequest("shipping_cost", int64(1), boxType{"1300", int64(1)})
	firstItem(heavy)["weight"] = map[string]interface{}{"value": "500000000000000000", "unit": "ticks"}
	assertBilledRefusal(t, "item weight", heavy)
	outer := billedRequest("shipping_cost", int64(1), boxType{"1000", int64(3)})
	firstContainer(outer)["outer_dimensions"] = sidesOf("1400", "1400", "1400")
	assertBilledRefusal(t, "outer size", outer)
	overhang := billedRequest("shipping_cost", int64(1), boxType{"1000", int64(3)})
	firstContainer(overhang)["pallet_overhang_limit"] = map[string]interface{}{"length": "300", "width": "300"}
	assertBilledRefusal(t, "overhang", overhang)
}

// The 1,000,000-unit ceiling is checked at admission and never by expanding units.

func unitsRequest(quantities ...int64) map[string]interface{} {
	request := validRequest()
	items := make([]interface{}, len(quantities))
	for index, quantity := range quantities {
		items[index] = map[string]interface{}{"id": "cube-" + string(rune('a'+index)), "quantity": quantity, "weight": "1000",
			"dimensions": map[string]interface{}{"length": "100", "width": "100", "height": "100"}}
	}
	request["items"] = items
	return request
}

func splitUnits(total int64, lines int64) []int64 {
	quantities := make([]int64, lines)
	for line := int64(0); line < lines; line++ {
		quantities[line] = total / lines
		if line < total%lines {
			quantities[line]++
		}
	}
	return quantities
}

func TestATotalAtOrBelowTheUnitsCeilingIsAdmittedAsOneLineOrMany(t *testing.T) {
	for _, total := range []int64{999999, 1000000} {
		for lines := int64(1); lines <= 3; lines++ {
			if err := checkRequest(unitsRequest(splitUnits(total, lines)...)); err != nil {
				t.Errorf("%d in %d lines refused: %v", total, lines, err)
			}
		}
	}
}

func TestATotalOnePastTheUnitsCeilingIsRefusedBeforeAnyExpansion(t *testing.T) {
	for lines := int64(1); lines <= 3; lines++ {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := Pack(unitsRequest(splitUnits(1000001, lines)...))
		runtime.ReadMemStats(&after)
		if err == nil || err.Error() != "invalid_request: /items: must hold at most 1000000 units in all" {
			t.Fatalf("%d lines: %v", lines, err)
		}
		if grown := after.TotalAlloc - before.TotalAlloc; grown > 64<<20 {
			t.Errorf("%d lines allocated %d bytes, as an expansion would", lines, grown)
		}
	}
}

func TestTheV1130PairThatWasAdmittedIsRefusedAtItems(t *testing.T) {
	err := checkRequest(unitsRequest(600000, 400001))
	if err == nil || err.Error() != "invalid_request: /items: must hold at most 1000000 units in all" {
		t.Errorf("got %v", err)
	}
}

func TestTheUnitsCeilingFollowsTheTotalWeightAndPrecedesTheBilledWeight(t *testing.T) {
	heavy := unitsRequest(600000, 400001)
	for _, raw := range heavy["items"].([]interface{}) {
		raw.(map[string]interface{})["weight"] = map[string]interface{}{"value": "4611686018427387904", "unit": "ticks"}
	}
	err := checkRequest(heavy)
	if err == nil || err.Error() != "invalid_request: /items: must weigh at most 9223372036854775807 ticks in all, with the heaviest tare" {
		t.Errorf("total weight: %v", err)
	}
	billed := unitsRequest(600000, 400001)
	billed["configuration"] = map[string]interface{}{"solver_profile": "fast", "objective": "shipping_cost", "dimensional_weight_divisor": int64(1),
		"dimensional_weight_length_unit": "mm", "dimensional_weight_weight_unit": "lb"}
	container := firstContainer(billed)
	container["quantity"] = int64(1)
	container["inner_dimensions"] = sidesOf("2000", "2000", "2000")
	err = checkRequest(billed)
	if err == nil || err.Error() != "invalid_request: /items: must hold at most 1000000 units in all" {
		t.Errorf("units before billed weight: %v", err)
	}
}
