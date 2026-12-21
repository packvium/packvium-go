package serialization

import (
	"fmt"
	"testing"

	"github.com/packvium/packvium-go/internal/jsonvalue"
)

const projectedCostRequest = `{"items":[{"id":"cube","quantity":8,"dimensions":{"length":"100","width":"100","height":"100"}}],` +
	`"containers":[{"id":"dear","cost_minor":1000,"inner_dimensions":{"length":"200","width":"200","height":"200"}},` +
	`{"id":"cheap","cost_minor":100,"inner_dimensions":{"length":"200","width":"200","height":"100"}}],` +
	`"configuration":{"objective":"lowest_cost","solver_profile":"%s","time_limit_ms":60000,` +
	`"effort_budget":{"max_candidates_evaluated":1000000}}}`

// TestTwoCheapBoxesBeatOneDearOne: under lowest_cost the greedy plan keeps the
// cheaper of its two round rules, so eight cubes go into two boxes at 100, not one at 1000.
func TestTwoCheapBoxesBeatOneDearOne(t *testing.T) {
	for _, profile := range []string{"fast", "balanced", "quality"} {
		request, err := jsonvalue.DecodeBytes([]byte(fmt.Sprintf(projectedCostRequest, profile)))
		if err != nil {
			t.Fatal(err)
		}
		result, err := Pack(request)
		if err != nil {
			t.Fatal(err)
		}
		score := result["score"].([]interface{})
		if got := fmt.Sprint(score[:3]); got != "[0 200 2]" {
			t.Errorf("%s: score %s, want [0 200 2]", profile, got)
		}
		for _, box := range result["containers"].([]interface{}) {
			if kind := fmt.Sprint(box.(map[string]interface{})["container_type"]); kind != "cheap" {
				t.Errorf("%s: opened %s, want cheap", profile, kind)
			}
		}
	}
}
