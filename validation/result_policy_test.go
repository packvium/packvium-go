package validation

import "testing"

func decodeForTest(t *testing.T, text string) interface{} {
	t.Helper()
	value, err := decodeDocument([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return value
}

func TestResolvePolicyRulesSkipsRuleWithNonObjectAppliesTo(t *testing.T) {
	request := decodeForTest(t, `{"policy":{"as_of":1,"shipment":{"facility":"f"},"rules":[
		{"id":"bad","version":1,"effective_at":0,"priority":0,"applies_to":"x",
		 "separate_tags":{"tag":"a","from_tag":"b"}},
		{"id":"good","version":1,"effective_at":0,"priority":0,
		 "separate_tags":{"tag":"a","from_tag":"b"}}]}}`)
	resolved := resolvePolicyRules(request)
	if len(resolved) != 1 || textOf(get(resolved[0], "id", nil)) != "good" {
		t.Fatalf("want only rule good, got %d rules", len(resolved))
	}
}

func TestCheckPolicyRulesReportsSeparatedTagsSharingContainer(t *testing.T) {
	request := decodeForTest(t, `{"policy":{"as_of":1,"shipment":{"facility":"f"},"rules":[
		{"id":"apart","version":1,"effective_at":0,"priority":0,
		 "separate_tags":{"tag":"hazmat","from_tag":"food"}}]}}`)
	context := &checkContext{items: newOrderedMap(), policyRules: resolvePolicyRules(request)}
	context.items.set("chemical", &itemSpec{tags: tagSet{"hazmat": true}})
	context.items.set("apple", &itemSpec{tags: tagSet{"food": true}})
	packed := decodeForTest(t, `{"id":"box#1","placements":[
		{"item_type":"chemical"},{"item_type":"apple"}]}`)
	var issues []ResultIssue
	checkPolicyRules(packed, &containerSpec{tags: tagSet{}}, context, &issues)
	if len(issues) != 1 || issues[0].Code != "policy_rule_broken" ||
		issues[0].Detail != "box#1: apart@1: hazmat shares a container with food" {
		t.Fatalf("unexpected issues: %v", issues)
	}
}
