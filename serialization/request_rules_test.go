package serialization

import (
	"errors"
	"strings"
	"testing"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/jsonvalue"
)

// The structured request errors, after the reference's tests/test_request_errors.py.

func validRequest() map[string]interface{} {
	return map[string]interface{}{
		"items": []interface{}{map[string]interface{}{"id": "cube", "quantity": int64(2), "weight": "1000",
			"dimensions": map[string]interface{}{"length": "100", "width": "100", "height": "100"}}},
		"containers": []interface{}{map[string]interface{}{"id": "box", "quantity": int64(2),
			"inner_dimensions": map[string]interface{}{"length": "200", "width": "100", "height": "200"}}},
		"configuration": map[string]interface{}{"solver_profile": "fast"},
	}
}

func refusalOf(t *testing.T, edit func(map[string]interface{})) *domain.InvalidRequestError {
	t.Helper()
	request := validRequest()
	edit(request)
	_, err := Pack(request)
	refusal, ok := err.(*domain.InvalidRequestError)
	if !ok {
		t.Fatalf("want a request error, got %#v", err)
	}
	return refusal
}

func itemSide(side string, value interface{}) func(map[string]interface{}) {
	return func(r map[string]interface{}) { firstItem(r)["dimensions"].(map[string]interface{})[side] = value }
}

func setItem(key string, value interface{}) func(map[string]interface{}) {
	return func(r map[string]interface{}) { firstItem(r)[key] = value }
}

func setContainer(key string, value interface{}) func(map[string]interface{}) {
	return func(r map[string]interface{}) { firstContainer(r)[key] = value }
}

func TestAMalformedRequestNamesTheValueAndTheRule(t *testing.T) {
	cube := func(r map[string]interface{}) map[string]interface{} { return firstItem(r) }
	cases := []struct {
		edit                  func(map[string]interface{})
		reason, field, detail string
	}{
		{setItem("quantity", int64(0)), "below_minimum", "/items/0/quantity", "must be at least 1"},
		{setItem("quantity", "2"), "wrong_type", "/items/0/quantity", "must be an integer"},
		{setItem("quantity", int64(1)<<53), "above_maximum", "/items/0/quantity", "must be at most 9007199254740991"},
		{setItem("quantity", -int64(1)<<60), "below_minimum", "/items/0/quantity", "must be at least 1"},
		{itemSide("width", "-1"), "negative_measure", "/items/0/dimensions/width", "cannot be negative"},
		{itemSide("width", map[string]interface{}{"value": "1", "unit": "furlong"}), "invalid_unit",
			"/items/0/dimensions/width", `has an unknown unit "furlong"`},
		{itemSide("width", map[string]interface{}{"unit": "mm"}), "wrong_type", "/items/0/dimensions/width", "must be a measure"},
		{itemSide("width", 1.5), "wrong_type", "/items/0/dimensions/width", "must be a measure"},
		{func(r map[string]interface{}) { delete(cube(r)["dimensions"].(map[string]interface{}), "height") },
			"missing_field", "/items/0/dimensions/height", "is required"},
		{func(r map[string]interface{}) { r["items"] = append(r["items"].([]interface{}), copyMap(cube(r))) },
			"duplicate_id", "/items/1/id", `repeats the id "cube"`},
		{setItem("minimum_support_ratio", int64(2)), "above_maximum", "/items/0/minimum_support_ratio", "must be at most 1"},
		{setItem("minimum_support_ratio", "x"), "wrong_type", "/items/0/minimum_support_ratio", "must be a number"},
		{setItem("compression_ratio", int64(-1)), "below_minimum", "/items/0/compression_ratio", "must be at least 0"},
		{setContainer("tag_limits", map[string]interface{}{"a/b~c": int64(0)}), "below_minimum",
			"/containers/0/tag_limits/a~1b~0c", "must be at least 1"},
		{setContainer("rate_table", map[string]interface{}{"prices_minor": []interface{}{int64(1), int64(-2)}}),
			"below_minimum", "/containers/0/rate_table/prices_minor/1", "must be at least 0"},
		{func(r map[string]interface{}) { r["units"] = map[string]interface{}{"length": int64(5)} },
			"invalid_unit", "/units/length", "has an unknown unit 5"},
		{func(r map[string]interface{}) { r["items"] = map[string]interface{}{"cube": int64(1)} },
			"wrong_type", "/items", "must be a list"},
		{setItem("id", int64(7)), "wrong_type", "/items/0/id", "must be a string"},
		{itemSide("width", "ten"), "wrong_type", "/items/0/dimensions/width", "must be a measure"},
		{func(r map[string]interface{}) {
			r["configuration"].(map[string]interface{})["solver_profile"] = "fastest"
		}, "not_allowed", "/configuration/solver_profile", `must be one of ["fast","balanced","quality","exact_small"]`},
		{func(r map[string]interface{}) {
			r["configuration"].(map[string]interface{})["effort_budget"] = map[string]interface{}{"max_restarts": int64(0)}
		}, "below_minimum", "/configuration/effort_budget/max_restarts", "must be at least 1"},
	}
	for _, testCase := range cases {
		refusal := refusalOf(t, testCase.edit)
		if refusal.Code != "invalid_request" || refusal.Reason != testCase.reason || refusal.Field != testCase.field ||
			refusal.Detail != testCase.detail {
			t.Errorf("%s: %#v", testCase.field, refusal)
		}
		if want := "invalid_request: " + testCase.field + ": " + testCase.detail; refusal.Error() != want {
			t.Errorf("%s: message %q", testCase.field, refusal.Error())
		}
	}
}

func copyMap(source map[string]interface{}) map[string]interface{} {
	copied := map[string]interface{}{}
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

func TestARequestThatIsNotAnObjectIsRefusedAsAWhole(t *testing.T) {
	_, err := Pack([]interface{}{validRequest()})
	refusal, ok := err.(*domain.InvalidRequestError)
	if !ok || refusal.Field != "" || refusal.Error() != "invalid_request: must be an object" {
		t.Errorf("%#v", err)
	}
}

func TestWhatTheRulesDoNotNameStillArrivesAsARequestError(t *testing.T) {
	refusal := refusalOf(t, setItem("hull_vertices", []interface{}{}))
	if refusal.Code != "invalid_request" || refusal.Reason != "invalid_value" || refusal.Field != "" {
		t.Errorf("%#v", refusal)
	}
}

func TestNullOptionalsAreAbsentAndAValidRequestPasses(t *testing.T) {
	request := validRequest()
	for _, key := range []string{"max_stacked_items", "stop_index", "weight"} {
		firstItem(request)[key] = nil
	}
	request["catalog_versions_used"] = nil
	if _, err := Pack(request); err != nil {
		t.Error(err)
	}
}

func TestAPointerEscapesTildeAndSlash(t *testing.T) {
	if got := domain.Pointer("containers", "0", "tag_limits", "a/b~c"); got != "/containers/0/tag_limits/a~1b~0c" {
		t.Error(got)
	}
}

func TestTheTypedAPIKeepsItsOwnGuards(t *testing.T) {
	zero := int64(0)
	cases := []struct {
		edit    func(*config.Options)
		message string
	}{
		{func(o *config.Options) { o.MaxContainers = &zero }, "max_containers must be at least 1"},
		{func(o *config.Options) { o.MaxCandidatePoints = 15 }, "max_candidate_points must be at least 16"},
		{func(o *config.Options) { o.MinimumSupportRatio = 2 }, "minimum_support_ratio must be between 0 and 1"},
		{func(o *config.Options) { o.DimensionalWeightDivisor = &zero }, "dimensional_weight_divisor must be positive"},
		{func(o *config.Options) { o.TimeLimitMS = 0 }, "positive configuration values required"},
		{func(o *config.Options) { o.EffortBudget = &config.EffortBudget{MaxSearchNodes: &zero} },
			"effort_budget.max_search_nodes must be at least 1"},
	}
	for _, testCase := range cases {
		options := config.Default(config.Balanced)
		testCase.edit(&options)
		if _, err := config.New(options); err == nil || !strings.Contains(err.Error(), testCase.message) {
			t.Errorf("%s: %v", testCase.message, err)
		}
	}
	max := int64(0)
	if _, err := domain.NewContainer(domain.ContainerSpec{ID: "box", InnerDimensions: domain.MustDimensions(1, 1, 1),
		MaxItems: &max}); err == nil || err.Error() != "container max_items must be at least 1" {
		t.Errorf("max_items: %v", err)
	}
}

func withObstacle(origin map[string]interface{}, id interface{}) func(map[string]interface{}) {
	return setContainer("obstacles", []interface{}{map[string]interface{}{"id": id, "origin": origin,
		"dimensions": map[string]interface{}{"length": "10", "width": "10", "height": "10"}}})
}

func TestAnObstacleWithANullIDIsPackedAsTheReferenceDoes(t *testing.T) {
	request := validRequest()
	withObstacle(map[string]interface{}{"x": "190"}, nil)(request)
	if _, err := Pack(request); err != nil {
		t.Error(err)
	}
}

// TestATagEntryThatIsNotAStringIsWrongType: a tag is a string, refused at its entry (F-2) rather
// than by the model builders, as it was before.
func TestATagEntryThatIsNotAStringIsWrongType(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(map[string]interface{})
		field string
	}{
		{"list tag", setItem("tags", []interface{}{[]interface{}{}}), "/items/0/tags/0"},
		{"object tag", setItem("tags", []interface{}{map[string]interface{}{}}), "/items/0/tags/0"},
		{"list incompatible tag", setItem("incompatible_tags", []interface{}{[]interface{}{int64(1)}}),
			"/items/0/incompatible_tags/0"},
		{"object container tag", setContainer("tags", []interface{}{map[string]interface{}{"k": int64(1)}}),
			"/containers/0/tags/0"},
	}
	for _, testCase := range cases {
		refusal := refusalOf(t, testCase.edit)
		if refusal.Reason != "wrong_type" || refusal.Field != testCase.field || refusal.Detail != "must be a string" {
			t.Errorf("%s: %#v", testCase.name, refusal)
		}
	}
}

// TestASeedThatIsNotAnIntegerIsRefusedAtItsPointer: a seed is an exact integer (D-5),
// so what Python's int() used to read is refused like any other configuration integer.
func TestASeedThatIsNotAnIntegerIsRefusedAtItsPointer(t *testing.T) {
	for _, seed := range []interface{}{true, 1.5, " -1 ", "x", []interface{}{int64(1)}, map[string]interface{}{"value": "1"}} {
		refusal := refusalOf(t, setConfiguration("seed", seed))
		if refusal.Reason != "wrong_type" || refusal.Field != "/configuration/seed" || refusal.Detail != "must be an integer" {
			t.Errorf("%#v: %#v", seed, refusal)
		}
	}
}

func setConfiguration(key string, value interface{}) func(map[string]interface{}) {
	return func(r map[string]interface{}) { r["configuration"].(map[string]interface{})[key] = value }
}

// TestSolversMustBeAListOfKnownNames: anything but a list is mistyped, and an unknown name is
// not allowed at its own index.
func TestSolversMustBeAListOfKnownNames(t *testing.T) {
	for _, value := range []interface{}{map[string]interface{}{}, "x", int64(1), true} {
		refusal := refusalOf(t, setConfiguration("solvers", value))
		if refusal.Reason != "wrong_type" || refusal.Field != "/configuration/solvers" {
			t.Errorf("%v: %#v", value, refusal)
		}
	}
	refusal := refusalOf(t, setConfiguration("solvers", []interface{}{"grid", "simplex"}))
	if refusal.Reason != "not_allowed" || refusal.Field != "/configuration/solvers/1" {
		t.Errorf("%#v", refusal)
	}
}

// TestAPolicyIsRefusedBeforeAnItemAsTheReferenceOrdersThem: the reference compiles the
// policy after the configuration and the catalog references and before any item is built;
// an item the rule table refuses is refused before either.
func TestAPolicyIsRefusedBeforeAnItemAsTheReferenceOrdersThem(t *testing.T) {
	badPolicy := func(r map[string]interface{}) { r["policy"] = "not a rule set" }
	badHull := setItem("hull_vertices", []interface{}{})
	alone := refusalOf(t, badPolicy)
	both := refusalOf(t, func(r map[string]interface{}) {
		badPolicy(r)
		badHull(r)
	})
	if both.Error() != alone.Error() || both.Reason != "invalid_value" {
		t.Errorf("refused for %q, the policy alone for %q", both.Error(), alone.Error())
	}
	if item := refusalOf(t, badHull); item.Error() == alone.Error() {
		t.Fatal("the two refusals cannot be told apart")
	}
	ruled := refusalOf(t, func(r map[string]interface{}) {
		badPolicy(r)
		setItem("shape_type", "blob")(r)
	})
	if ruled.Reason != "not_allowed" || ruled.Field != "/items/0/shape_type" {
		t.Errorf("%#v", ruled)
	}
}

func sidesOf(length, width, height string) map[string]interface{} {
	return map[string]interface{}{"length": length, "width": width, "height": height}
}

func machine(fields map[string]interface{}) map[string]interface{} {
	spec := map[string]interface{}{"minimum": sidesOf("50", "50", "50"), "increment": sidesOf("10", "10", "10")}
	for key, value := range fields {
		spec[key] = value
	}
	return spec
}

// The 1.6 fields, refused in the reference's order with its code, reason, field and message.
func TestTheNewFieldsAreRefusedAsTheReferenceRefusesThem(t *testing.T) {
	bag := map[string]interface{}{"kind": "flat_bag"}
	cases := []struct {
		edit                  func(map[string]interface{})
		reason, field, detail string
	}{
		{setItem("stacking_group", int64(1)), "wrong_type", "/items/0/stacking_group", "must be a string"},
		{setItem("stacking_group", ""), "invalid_value", "/items/0/stacking_group", "must not be empty"},
		{setItem("accepts_stacking_groups", "A"), "wrong_type", "/items/0/accepts_stacking_groups", "must be a list"},
		{setItem("accepts_stacking_groups", []interface{}{"A", ""}), "invalid_value",
			"/items/0/accepts_stacking_groups/1", "must not be empty"},
		{setContainer("deformable_boundary", map[string]interface{}{"kind": "sack"}), "not_allowed",
			"/containers/0/deformable_boundary/kind", `must be one of ["flat_bag","gusseted_bag"]`},
		{setContainer("deformable_boundary", map[string]interface{}{}), "missing_field",
			"/containers/0/deformable_boundary/kind", "is required"},
		{setContainer("deformable_boundary", map[string]interface{}{"kind": "flat_bag", "seal": true}), "not_allowed",
			"/containers/0/deformable_boundary/seal", "is not a known field"},
		{func(r map[string]interface{}) {
			firstContainer(r)["deformable_boundary"] = bag
			firstContainer(r)["access_directions"] = []interface{}{"+x"}
		}, "not_allowed", "/containers/0/access_directions", "cannot be combined with deformable_boundary"},
		{func(r map[string]interface{}) {
			firstContainer(r)["deformable_boundary"] = bag
			firstContainer(r)["made_to_measure"] = machine(nil)
		}, "not_allowed", "/containers/0/made_to_measure", "cannot be combined with deformable_boundary"},
		{setContainer("made_to_measure", map[string]interface{}{"minimum": sidesOf("50", "50", "50")}),
			"missing_field", "/containers/0/made_to_measure/increment", "is required"},
		{setContainer("made_to_measure", machine(map[string]interface{}{"blade": int64(1)})), "not_allowed",
			"/containers/0/made_to_measure/blade", "is not a known field"},
		{setContainer("made_to_measure", machine(map[string]interface{}{"minimum": sidesOf("0", "50", "50")})),
			"invalid_value", "/containers/0/made_to_measure/minimum/length", "must be positive"},
		{setContainer("made_to_measure", machine(map[string]interface{}{"minimum": sidesOf("50", "300", "50")})),
			"invalid_value", "/containers/0/made_to_measure/minimum/width", "exceeds inner_dimensions"},
		{setContainer("made_to_measure", machine(map[string]interface{}{"increment": sidesOf("10", "10", "7")})),
			"invalid_value", "/containers/0/made_to_measure/increment/height",
			"does not divide inner_dimensions minus minimum"},
		{func(r map[string]interface{}) {
			firstContainer(r)["made_to_measure"] = machine(map[string]interface{}{"cost_per_square_metre_minor": int64(1)})
			firstContainer(r)["cost_minor"] = int64(1)<<53 - 1
		}, "invalid_value", "/containers/0/made_to_measure/cost_per_square_metre_minor",
			"prices the largest box above 9007199254740991"},
		{func(r map[string]interface{}) {
			firstContainer(r)["made_to_measure"] = machine(nil)
			firstContainer(r)["outer_dimensions"] = sidesOf("300", "200", "300")
		}, "not_allowed", "/containers/0/outer_dimensions", "cannot be combined with made_to_measure"},
		{func(r map[string]interface{}) {
			r["configuration"].(map[string]interface{})["objective"] = "maximum_area"
		}, "not_allowed", "/configuration/objective",
			`must be one of ["default","lowest_cost","shipping_cost","lowest_landed_cost","open_dimension_height","maximum_value","maximum_volume"]`},
	}
	for _, testCase := range cases {
		refusal := refusalOf(t, testCase.edit)
		if refusal.Reason != testCase.reason || refusal.Field != testCase.field || refusal.Detail != testCase.detail {
			t.Errorf("%s: %#v", testCase.field, refusal)
		}
	}
}

// A pallet overhang limit beside a reserve is refused as an unsupported feature on the raw
// request, before any request error.
func TestAPalletOverhangCombinationIsAnUnsupportedFeature(t *testing.T) {
	request := validRequest()
	firstContainer(request)["pallet_overhang_limit"] = map[string]interface{}{"length": "10", "width": "10"}
	firstContainer(request)["void_fill_reserve_ratio"] = 0.1
	firstItem(request)["quantity"] = "not a number"
	_, err := Pack(request)
	if _, unsupported := err.(*UnsupportedFeatureError); !unsupported ||
		!strings.Contains(err.Error(), "container.pallet_overhang_limit+void_fill_reserve_ratio") {
		t.Fatalf("got %v", err)
	}
}

func billedInMillimetresAndPounds(sideMM string, quantity int64) func(map[string]interface{}) {
	return func(request map[string]interface{}) {
		request["configuration"] = map[string]interface{}{"objective": "shipping_cost", "dimensional_weight_divisor": int64(1),
			"dimensional_weight_length_unit": "mm", "dimensional_weight_weight_unit": "lb"}
		firstItem(request)["quantity"] = quantity
		container := firstContainer(request)
		container["quantity"] = quantity
		container["inner_dimensions"] = sidesOf(sideMM, sideMM, sideMM)
	}
}

func TestTheBilledWeightCeilingRefusesWhatABillingObjectiveCouldSumPastIt(t *testing.T) {
	want := "must bill at most 9223372036854775807 weight ticks in all across the containers the items can open"
	for name, edit := range map[string]func(map[string]interface{}){
		"one 2000 mm cube":             billedInMillimetresAndPounds("2000", 1),
		"three 1000 mm cubes together": billedInMillimetresAndPounds("1000", 3),
	} {
		refusal := refusalOf(t, edit)
		if refusal.Reason != "above_maximum" || refusal.Field != "/containers" || refusal.Detail != want {
			t.Errorf("%s: %+v", name, refusal)
		}
	}
}

func TestTheBilledWeightCeilingAdmitsOneThousandMillimetresAndAnObjectiveThatBillsNothing(t *testing.T) {
	for name, edit := range map[string]func(map[string]interface{}){
		"one 1000 mm cube": billedInMillimetresAndPounds("1000", 1),
		"a 2000 mm cube under the default objective": func(request map[string]interface{}) {
			billedInMillimetresAndPounds("2000", 1)(request)
			request["configuration"].(map[string]interface{})["objective"] = "default"
		},
	} {
		request := validRequest()
		edit(request)
		if _, err := Pack(request); err != nil {
			if _, refused := err.(*domain.InvalidRequestError); refused {
				t.Errorf("%s refused: %v", name, err)
			}
		}
	}
}

func TestMalformedAxlesAreRefusedAtTheirPointer(t *testing.T) {
	for _, c := range []struct{ axles, reason, field, detail string }{
		{`{"position":"10"}`, "wrong_type", "", "must be a list"},
		{`[{"position":"10"}]`, "invalid_value", "", "must list exactly the front and the rear axle"},
		{`[{"position":"10"},20]`, "wrong_type", "/1", "must be an object"},
		{`[{},{"position":"20"}]`, "missing_field", "/0/position", "is required"},
		{`[{"position":"10"},{"position":[20]}]`, "wrong_type", "/1/position", "must be a measure"},
		{`[{"position":"10","max_load":"-1"},{"position":"20"}]`, "negative_measure", "/0/max_load", "cannot be negative"},
		{`[{"position":"10"},{"position":"10"}]`, "invalid_value", "",
			"must place the front axle nearer the origin than the rear axle"},
		{`[{"position":"10"},{"position":"201"}]`, "invalid_value", "", "must lie within inner_dimensions length"},
	} {
		request, err := jsonvalue.DecodeBytes([]byte(`{"items":[{"id":"cube","dimensions":{"length":"10","width":"10","height":"10"}}],` +
			`"containers":[{"id":"box","inner_dimensions":{"length":"200","width":"100","height":"100"},"axles":` + c.axles + `}]}`))
		if err != nil {
			t.Fatal(err)
		}
		_, err = Pack(request)
		var refused *domain.InvalidRequestError
		if !errors.As(err, &refused) {
			t.Errorf("%s: %v", c.axles, err)
			continue
		}
		if refused.Reason != c.reason || refused.Field != "/containers/0/axles"+c.field || refused.Detail != c.detail {
			t.Errorf("%s: %s %s %s", c.axles, refused.Reason, refused.Field, refused.Detail)
		}
	}
}

func TestACatalogVersionIsAnIntegerByValueAndOneEveryEngineHolds(t *testing.T) {
	pack := func(version string) (map[string]interface{}, error) {
		request, err := jsonvalue.DecodeBytes([]byte(`{"items":[{"id":"cube","dimensions":{"length":"10","width":"10","height":"10"}}],` +
			`"containers":[{"id":"box","inner_dimensions":{"length":"20","width":"20","height":"20"}}],` +
			`"catalog_versions_used":[{"catalog_id":"c","version":` + version + `,"effective_at":0,"resolved_at":0}]}`))
		if err != nil {
			t.Fatal(err)
		}
		return Pack(request)
	}
	for version, want := range map[string]string{"2.0": "2", "9223372036854775807": "9223372036854775807"} {
		result, err := pack(version)
		if err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		encoded, err := jsonvalue.Indented(result)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(encoded, `"version": `+want+"\n") {
			t.Errorf("%s: not echoed as %s", version, want)
		}
	}
	_, err := pack("9223372036854775808")
	if err == nil || !strings.Contains(err.Error(), "catalog_versions_used[0].version must be <= 9223372036854775807") {
		t.Errorf("past int64: %v", err)
	}
}
