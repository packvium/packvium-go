package execution

import (
	"go/parser"
	"go/token"
	"io/ioutil"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/packvium/packvium-go/internal/jsonvalue"
)

// testdata/reference-cases.json was produced by running each result through the reference
// engine's packvium.execution at v1.3.0: "plan" is canonical_plan_json(build_execution_plan(
// {}, result, loading_orders=...)), "error" the ExecutionPlanError message and
// "canonical_error" the code canonical_plan_json refused the plan with. The cases cover what
// the golden corpus cannot: alternatives, floats, unplaced items, injected orders, integers
// past int64 and 2^53, keys outside the Basic Multilingual Plane and the characters a JSON
// writer may treat specially. Since 1.13 a tick or a score entry must be an exact integer:
// a whole float is that integer since 1.15 (whole_float_ticks). In 1.13
// the two cases that fed int() a string, a float and a boolean tick now carry the integers
// int() made of them, so their plans stand, and every case from error_float_ticks on was
// produced by the 1.13.0 working tree. Since 1.13 a missing field is named by its path
// inside the placement, so error_missing_ticks carries the working tree's message.
func TestReferenceCases(t *testing.T) {
	data, err := ioutil.ReadFile("testdata/reference-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jsonvalue.DecodeBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	cases := decoded.([]interface{})
	if len(cases) == 0 {
		t.Fatal("no reference cases")
	}
	for _, entry := range cases {
		testCase := entry.(map[string]interface{})
		t.Run(testCase["name"].(string), func(t *testing.T) {
			plan, err := BuildPlan(map[string]interface{}{}, testCase["result"].(map[string]interface{}), loadingOrders(testCase))
			if expected, refused := testCase["error"].(string); refused {
				if _, typed := err.(*PlanError); !typed || err.Error() != expected {
					t.Fatalf("got %v (%T), want PlanError %q", err, err, expected)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			canonical, err := CanonicalPlanJSON(plan)
			if code, refused := testCase["canonical_error"].(string); refused {
				if typed, ok := err.(*PlanError); !ok || typed.Code != code {
					t.Fatalf("got %v (%T), want a PlanError with code %s", err, err, code)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if expected := testCase["plan"].(string); canonical != expected {
				t.Fatalf("\n got %s\nwant %s", canonical, expected)
			}
		})
	}
}

func loadingOrders(testCase map[string]interface{}) map[int][]int {
	pairs, ok := testCase["loading_orders"].([]interface{})
	if !ok {
		return nil
	}
	orders := map[int][]int{}
	for _, pair := range pairs {
		entry := pair.([]interface{})
		order := []int{}
		for _, index := range entry[1].([]interface{}) {
			order = append(order, int(index.(int64)))
		}
		orders[int(entry[0].(int64))] = order
	}
	return orders
}

func TestACoordinateThatIsNotAnExactIntegerIsRefused(t *testing.T) {
	for _, testCase := range []struct {
		ticks   interface{}
		message string
	}{
		{12.7, "position.x.ticks must be an exact integer, got '12.7'"},
		{"12.5", "position.x.ticks must be an exact integer, got '12.5'"},
		{true, "position.x.ticks must be an exact integer, got 'True'"},
		{nil, "position.x.ticks must be an exact integer, got 'None'"},
		{math.Inf(1), "position.x.ticks must be an exact integer, got 'inf'"},
		{math.NaN(), "position.x.ticks must be an exact integer, got 'nan'"},
	} {
		axis := func(ticks interface{}) map[string]interface{} { return map[string]interface{}{"ticks": ticks} }
		placement := map[string]interface{}{"item_type": "cube", "orientation": "LWH", "position": map[string]interface{}{
			"x": axis(testCase.ticks), "y": axis(int64(0)), "z": axis(int64(0))}}
		_, err := PlacementReference(0, placement)
		if _, typed := err.(*PlanError); !typed || err.Error() != testCase.message {
			t.Errorf("ticks %#v: got %v (%T), want PlanError %q", testCase.ticks, err, err, testCase.message)
		}
	}
}

// A missing or non-object field is named by its path inside the placement, in the
// reference's order of checks; a present null item_type is carried, as it is there.
func TestAMissingOrNonObjectFieldIsNamedByItsPath(t *testing.T) {
	axis := map[string]interface{}{"ticks": int64(0)}
	axes := func(x, y, z interface{}) map[string]interface{} {
		return map[string]interface{}{"x": x, "y": y, "z": z}
	}
	cube := func(position interface{}) map[string]interface{} {
		return map[string]interface{}{"item_type": "cube", "orientation": "LWH", "position": position}
	}
	noZ := axes(axis, axis, nil)
	delete(noZ, "z")
	for _, testCase := range []struct {
		placement interface{}
		path      string
	}{
		{int64(5), "'placement'"},
		{cube(nil), "'position'"},
		{map[string]interface{}{"orientation": "LWH"}, "'position'"},
		{cube(axes(nil, axis, axis)), "'position.x'"},
		{cube(axes(axis, "y", axis)), "'position.y'"},
		{cube(noZ), "'position.z'"},
		{cube(axes(map[string]interface{}{"value": "0"}, axis, axis)), "'position.x.ticks'"},
		{map[string]interface{}{"orientation": "LWH", "position": axes(axis, axis, axis)}, "'item_type'"},
	} {
		_, err := PlacementReference(0, testCase.placement)
		message := "placement is missing a field the reference is built from: " + testCase.path
		if _, typed := err.(*PlanError); !typed || err.Error() != message {
			t.Errorf("%#v: got %v (%T), want PlanError %q", testCase.placement, err, err, message)
		}
	}
	nullType := cube(axes(axis, axis, axis))
	nullType["item_type"] = nil
	reference, err := PlacementReference(0, nullType)
	if err != nil || reference["item_type"] != nil {
		t.Fatalf("a null item_type: got %v, %v; want it carried", reference, err)
	}
}

// A score that is not a list is refused, the winner's and each alternative's, and an empty
// value too, where the other lists read it as empty; an absent or null one is empty.
func TestAScoreThatIsNotAListIsRefused(t *testing.T) {
	const message = "score must be a list of exact integers"
	for _, score := range []interface{}{"12", int64(5), map[string]interface{}{"a": int64(1)}, int64(0), "", false,
		map[string]interface{}{}} {
		winner := map[string]interface{}{"status": "feasible", "score": score, "containers": []interface{}{}}
		if _, err := BuildPlan(nil, winner, nil); err == nil || err.Error() != message {
			t.Errorf("winner score %#v: got %v, want %q", score, err, message)
		}
		alternative := map[string]interface{}{"status": "feasible", "score": []interface{}{},
			"alternatives": []interface{}{map[string]interface{}{"score": score}}}
		if _, err := BuildPlan(nil, alternative, nil); err == nil || err.Error() != message {
			t.Errorf("alternative score %#v: got %v, want %q", score, err, message)
		}
	}
	plan, err := BuildPlan(nil, map[string]interface{}{"status": "feasible", "score": nil}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if score := plan["facts"].(map[string]interface{})["score"].([]interface{}); len(score) != 0 {
		t.Fatalf("a null score: got %v, want an empty list", score)
	}
}

func TestThePlanDoesNotAliasTheResultsLists(t *testing.T) {
	score := []interface{}{int64(0), int64(1)}
	result := map[string]interface{}{"status": "feasible", "score": score, "containers": []interface{}{}}
	plan, err := BuildPlan(nil, result, nil)
	if err != nil {
		t.Fatal(err)
	}
	score[1] = int64(9)
	if got := plan["facts"].(map[string]interface{})["score"].([]interface{})[1]; got != int64(1) {
		t.Fatalf("the plan's score changed with the result's: %v", got)
	}
}

// The adapter has no way to produce a placement, because it has no solver, and no way to
// bless one, because it has no validator; nor may it read a clock or a random source. Checked
// over everything it imports from this module, not only its own files.
func TestItImportsNoSolverValidatorOrClock(t *testing.T) {
	const module = "github.com/packvium/packvium-go/"
	forbidden := map[string]bool{
		module + "algorithm": true, module + "packer": true, module + "validation": true,
		module + "nested": true, module + "serialization": true, module + "constraint": true,
		module + "sequence": true, "time": true, "math/rand": true,
	}
	visited := map[string]bool{}
	pending := []string{module + "execution"}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if visited[current] {
			continue
		}
		visited[current] = true
		for _, imported := range packageImports(t, filepath.Join("..", strings.TrimPrefix(current, module))) {
			if forbidden[imported] {
				t.Errorf("%s imports %s", current, imported)
			}
			if strings.HasPrefix(imported, module) {
				pending = append(pending, imported)
			}
		}
	}
}

func packageImports(t *testing.T, directory string) []string {
	t.Helper()
	packages, err := parser.ParseDir(token.NewFileSet(), directory, func(info os.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var imports []string
	for _, parsed := range packages {
		for _, file := range parsed.Files {
			for _, spec := range file.Imports {
				path, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				imports = append(imports, path)
			}
		}
	}
	return imports
}
