package algorithm_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/packvium/packvium-go/internal/jsonvalue"
	"github.com/packvium/packvium-go/serialization"
	"github.com/packvium/packvium-go/validation"
)

// An order the effort budget cut while choosing among boxes is finished. The search
// spends its budget comparing container types, so units used to be left behind that a few more
// placements would ship. The finishing step gets the budget once more, never touches an answer
// that is whole, and never lifts a reported counter past its limit.

const finishingBudget = 200

type object = map[string]interface{}

func finishingRequest(profile string, budget int, configuration object) object {
	items := []interface{}{}
	for _, item := range []struct {
		id                    string
		quantity              int
		length, width, height string
	}{{"book", 3, "180", "130", "40"}, {"mug", 3, "110", "100", "90"}, {"lamp", 2, "190", "110", "100"}} {
		items = append(items, object{"id": item.id, "quantity": item.quantity,
			"dimensions": object{"length": item.length, "width": item.width, "height": item.height}})
	}
	containers := []interface{}{}
	for index := 0; index < 40; index++ {
		containers = append(containers, object{"id": fmt.Sprintf("box-%02d", index), "quantity": 4,
			"inner_dimensions": object{"length": fmt.Sprint(200 + 6*index), "width": fmt.Sprint(160 + 4*index),
				"height": fmt.Sprint(120 + 3*index)}})
	}
	settings := object{"solver_profile": profile, "time_limit_ms": 60000,
		"effort_budget": object{"max_search_nodes": budget}}
	for key, value := range configuration {
		settings[key] = value
	}
	return object{"units": object{"length": "mm"}, "configuration": settings, "items": items,
		"containers": containers}
}

type finishedAnswer struct {
	Containers []struct {
		ContainerType string        `json:"container_type"`
		Placements    []interface{} `json:"placements"`
	} `json:"containers"`
	Unpacked []struct {
		ItemID string `json:"item_id"`
		Reason string `json:"reason"`
	} `json:"unpacked_items"`
	Algorithm struct {
		EffortLimitReached bool `json:"effort_limit_reached"`
		Metrics            struct {
			SearchNodesExpanded int `json:"search_nodes_expanded"`
		} `json:"metrics"`
	} `json:"algorithm"`
}

func packFinishing(t *testing.T, request object) (finishedAnswer, []byte, []byte) {
	t.Helper()
	wire, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jsonvalue.DecodeBytes(wire)
	if err != nil {
		t.Fatal(err)
	}
	result, err := serialization.Pack(decoded)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := jsonvalue.Indented(result)
	if err != nil {
		t.Fatal(err)
	}
	var answer finishedAnswer
	if err := json.Unmarshal([]byte(encoded), &answer); err != nil {
		t.Fatal(err)
	}
	return answer, wire, []byte(encoded)
}

func TestABudgetSpentChoosingABoxLeavesNoUnitBehind(t *testing.T) {
	for _, profile := range []string{"fast", "balanced", "quality"} {
		answer, request, result := packFinishing(t, finishingRequest(profile, finishingBudget, nil))
		placed := 0
		for _, container := range answer.Containers {
			placed += len(container.Placements)
		}
		if len(answer.Unpacked) != 0 || placed != 8 {
			t.Errorf("%s: %d placed, unpacked %v", profile, placed, answer.Unpacked)
		}
		issues, err := validation.ValidateResult(request, result)
		if err != nil || len(issues) != 0 {
			t.Errorf("%s: %v %v", profile, issues, err)
		}
	}
}

func TestAFinishedOrderStillSaysTheBudgetStoppedItAndNoCounterPassesItsLimit(t *testing.T) {
	for _, profile := range []string{"fast", "quality"} {
		answer, _, _ := packFinishing(t, finishingRequest(profile, finishingBudget, nil))
		nodes := answer.Algorithm.Metrics.SearchNodesExpanded
		if !answer.Algorithm.EffortLimitReached || nodes > finishingBudget {
			t.Errorf("%s: stopped %v at %d nodes", profile, answer.Algorithm.EffortLimitReached, nodes)
		}
	}
}

func TestTwoRunsFinishTheOrderTheSameWay(t *testing.T) {
	first, _, _ := packFinishing(t, finishingRequest("quality", finishingBudget, nil))
	second, _, _ := packFinishing(t, finishingRequest("quality", finishingBudget, nil))
	if !reflect.DeepEqual(first.Containers, second.Containers) {
		t.Errorf("%v then %v", first.Containers, second.Containers)
	}
}

func TestABoxCountLimitStopsTheFinishingStep(t *testing.T) {
	answer, _, _ := packFinishing(t, finishingRequest("fast", finishingBudget, object{"max_containers": 1}))
	if len(answer.Containers) != 1 || len(answer.Unpacked) == 0 {
		t.Fatalf("%d containers, unpacked %v", len(answer.Containers), answer.Unpacked)
	}
	for _, unit := range answer.Unpacked {
		if unit.Reason != "effort_limit" {
			t.Errorf("%s: %s", unit.ItemID, unit.Reason)
		}
	}
}

func TestNoBoxIsOpenedPastItsStockWhenFinishing(t *testing.T) {
	request := finishingRequest("fast", finishingBudget, nil)
	for _, container := range request["containers"].([]interface{}) {
		container.(object)["quantity"] = 1
	}
	answer, _, _ := packFinishing(t, request)
	opened := map[string]bool{}
	for _, container := range answer.Containers {
		opened[container.ContainerType] = true
	}
	if len(answer.Unpacked) != 0 || len(opened) != len(answer.Containers) {
		t.Errorf("opened %v, unpacked %v", answer.Containers, answer.Unpacked)
	}
}

func TestABudgetThatStopsMidBoxDoesNotOpenASecondOne(t *testing.T) {
	request := finishingRequest("fast", 5, nil)
	request["containers"] = []interface{}{object{"id": "crate",
		"inner_dimensions": object{"length": "900", "width": "900", "height": "900"}}}
	answer, _, _ := packFinishing(t, request)
	// The crate still has room. The step refills it first, and its own five nodes end there.
	if len(answer.Containers) != 1 || len(answer.Unpacked) == 0 {
		t.Errorf("%d containers, unpacked %v", len(answer.Containers), answer.Unpacked)
	}
}

func TestAnItemThatFitsNoBoxStaysExplainedAndTheRestShip(t *testing.T) {
	request := finishingRequest("fast", finishingBudget, nil)
	request["items"] = append(request["items"].([]interface{}), object{"id": "mast", "quantity": 1,
		"dimensions": object{"length": "5000", "width": "10", "height": "10"}})
	answer, _, _ := packFinishing(t, request)
	if len(answer.Unpacked) != 1 || answer.Unpacked[0].ItemID != "mast#1" ||
		answer.Unpacked[0].Reason != "no_compatible_container_dimensions" {
		t.Errorf("unpacked %v", answer.Unpacked)
	}
}
