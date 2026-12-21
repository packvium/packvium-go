package validation

import (
	"math/big"
	"sort"
	"strconv"
)

// The request's policy rules, resolved from the request alone, and the per-container check
// they drive (docs/POLICY-RULES.md). A second resolution rather than an engine's:
// a bug the engine shares would otherwise agree with the validator by construction.

// policyForm is one rule form and the keys it takes, in the request's own spelling.
type policyForm struct {
	name string
	keys []string
}

var policyForms = []policyForm{
	{"separate_tags", []string{"tag", "from_tag"}},
	{"require_container_tag", []string{"item_tag", "container_tag"}},
	{"limit_tag_per_container", []string{"tag", "max"}},
}

var shipmentFacts = []string{"facility", "customer", "carrier", "service"}

// whole is isinstance(value, int) and value >= minimum; a boolean is not an int.
func whole(value interface{}, minimum int64) bool {
	number := strictInt(value)
	return number != nil && number.Cmp(big.NewInt(minimum)) >= 0
}

func textOf(value interface{}) string {
	typed, _ := value.(string)
	return typed
}

func nonEmptyText(value interface{}) bool { return textOf(value) != "" }

func isShipmentFact(name string) bool {
	for _, fact := range shipmentFacts {
		if fact == name {
			return true
		}
	}
	return false
}

// readableShipment is an absent or null shipment, or an object of shipment facts with text values.
func readableShipment(raw interface{}) bool {
	if raw == nil {
		return true
	}
	object, ok := raw.(*jsonObject)
	if !ok {
		return false
	}
	for _, fact := range object.keys {
		if !isShipmentFact(fact) || !nonEmptyText(object.values[fact]) {
			return false
		}
	}
	return true
}

// readableForm is an object holding exactly the form's keys, text values and a whole max.
func readableForm(form policyForm, raw interface{}) bool {
	object, ok := raw.(*jsonObject)
	if !ok || len(object.keys) != len(form.keys) {
		return false
	}
	for _, key := range form.keys {
		if !has(object, key) {
			return false
		}
		if key == "max" && !whole(object.values[key], 0) {
			return false
		}
		if key != "max" && !nonEmptyText(object.values[key]) {
			return false
		}
	}
	return true
}

// soleForm is the one rule form a rule names, when it names exactly one.
func soleForm(rule *jsonObject) (policyForm, bool) {
	var named policyForm
	count := 0
	for _, form := range policyForms {
		if has(rule, form.name) {
			named = form
			count++
		}
	}
	return named, count == 1
}

// readableRule is whether an engine would admit the rule as written; one it would refuse is skipped.
func readableRule(rule interface{}) bool {
	object, ok := rule.(*jsonObject)
	if !ok {
		return false
	}
	form, named := soleForm(object)
	return named &&
		nonEmptyText(get(object, "id", nil)) &&
		whole(get(object, "version", nil), 1) &&
		whole(get(object, "effective_at", nil), 0) &&
		whole(get(object, "priority", nil), 0) &&
		readableShipment(get(object, "applies_to", nil)) &&
		readableForm(form, get(object, form.name, nil))
}

func shipmentFact(shipment interface{}, fact string) string {
	object, ok := shipment.(*jsonObject)
	if !ok {
		return ""
	}
	return textOf(object.values[fact])
}

// appliesToShipment is whether every fact the rule scopes to equals the shipment's.
func appliesToShipment(rule, shipment interface{}) bool {
	scope, ok := get(rule, "applies_to", nil).(*jsonObject)
	if !ok {
		return true
	}
	for _, fact := range scope.keys {
		if shipmentFact(shipment, fact) != textOf(scope.values[fact]) {
			return false
		}
	}
	return true
}

// supersedes is whether candidate outranks current on (effective_at, version).
func supersedes(candidate, current interface{}) bool {
	byEffect := strictInt(get(candidate, "effective_at", nil)).Cmp(strictInt(get(current, "effective_at", nil)))
	if byEffect != 0 {
		return byEffect > 0
	}
	return strictInt(get(candidate, "version", nil)).Cmp(strictInt(get(current, "version", nil))) > 0
}

// citesBefore is citation order: priority descending, then id by code point (byte order for valid UTF-8).
func citesBefore(left, right interface{}) bool {
	byPriority := strictInt(get(left, "priority", nil)).Cmp(strictInt(get(right, "priority", nil)))
	if byPriority != 0 {
		return byPriority > 0
	}
	return textOf(get(left, "id", nil)) < textOf(get(right, "id", nil))
}

// resolvePolicyRules is the participating rules in citation order. A policy without a readable
// as_of or shipment participates no rule.
func resolvePolicyRules(request interface{}) []interface{} {
	policy := get(request, "policy", nil)
	if !isDict(policy) {
		return nil
	}
	declared, ok := get(policy, "rules", nil).([]interface{})
	if !ok || len(declared) == 0 {
		return nil
	}
	asOf := get(policy, "as_of", nil)
	shipment := get(policy, "shipment", nil)
	if !whole(asOf, 0) || !readableShipment(shipment) {
		return nil
	}
	latest := newOrderedMap()
	for _, rule := range declared {
		if !readableRule(rule) || strictInt(get(rule, "effective_at", nil)).Cmp(strictInt(asOf)) > 0 {
			continue
		}
		if !appliesToShipment(rule, shipment) {
			continue
		}
		current, present := latest.get(textOf(get(rule, "id", nil)))
		if !present || supersedes(rule, current) {
			latest.set(textOf(get(rule, "id", nil)), rule)
		}
	}
	resolved := append([]interface{}(nil), latest.values...)
	sort.SliceStable(resolved, func(i, j int) bool { return citesBefore(resolved[i], resolved[j]) })
	return resolved
}

// containerTagRules is the participating require_container_tag subset of the policy rules.
func containerTagRules(policyRules []interface{}) []interface{} {
	var tagRules []interface{}
	for _, rule := range policyRules {
		if has(rule, "require_container_tag") {
			tagRules = append(tagRules, rule)
		}
	}
	return tagRules
}

// countTagged counts the placements carrying every one of the tags.
func countTagged(tagSets []tagSet, tags ...string) int {
	count := 0
	for _, carried := range tagSets {
		if carriesAll(carried, tags) {
			count++
		}
	}
	return count
}

func carriesAll(carried tagSet, tags []string) bool {
	for _, tag := range tags {
		if !carried[tag] {
			return false
		}
	}
	return true
}

// brokenContainerTag is the reason an item tag sits outside a container tag, or "" when it does not.
func brokenContainerTag(form interface{}, tagSets []tagSet, containerTags tagSet) string {
	itemTag := textOf(get(form, "item_tag", nil))
	containerTag := textOf(get(form, "container_tag", nil))
	holding := countTagged(tagSets, itemTag)
	if holding == 0 || containerTags[containerTag] {
		return ""
	}
	return strconv.Itoa(holding) + " item(s) tagged " + itemTag + " in a container not tagged " + containerTag
}

// brokenSeparation is the reason two tags share a container, or "" when they do not. Two different
// items must carry one tag each; an item carrying both is not a pair with itself.
func brokenSeparation(form interface{}, tagSets []tagSet) string {
	tag := textOf(get(form, "tag", nil))
	fromTag := textOf(get(form, "from_tag", nil))
	tagged := countTagged(tagSets, tag)
	fromTagged := countTagged(tagSets, fromTag)
	both := countTagged(tagSets, tag, fromTag)
	if tagged*fromTagged-both <= 0 {
		return ""
	}
	return tag + " shares a container with " + fromTag
}

// brokenLimit is the reason too many placements carry a tag, or "" when the limit holds.
func brokenLimit(form interface{}, tagSets []tagSet) string {
	tag := textOf(get(form, "tag", nil))
	limit := strictInt(get(form, "max", nil))
	count := countTagged(tagSets, tag)
	if big.NewInt(int64(count)).Cmp(limit) <= 0 {
		return ""
	}
	return strconv.Itoa(count) + " item(s) tagged " + tag + " > max " + limit.String()
}

// brokenPolicyRule is why one container's contents break the rule, or "" when they keep it.
func brokenPolicyRule(rule interface{}, tagSets []tagSet, containerTags tagSet) string {
	if has(rule, "require_container_tag") {
		return brokenContainerTag(get(rule, "require_container_tag", nil), tagSets, containerTags)
	}
	if has(rule, "separate_tags") {
		return brokenSeparation(get(rule, "separate_tags", nil), tagSets)
	}
	return brokenLimit(get(rule, "limit_tag_per_container", nil), tagSets)
}

// placementTagSets is each placement's tags: its item type's, or none for a type the request does not declare.
func placementTagSets(packed interface{}, context *checkContext) []tagSet {
	placements := items(member(packed, "placements"), "placements")
	tagSets := make([]tagSet, 0, len(placements))
	for _, placement := range placements {
		var tags tagSet
		if spec := context.item(member(placement, "item_type")); spec != nil {
			tags = spec.tags
		}
		tagSets = append(tagSets, tags)
	}
	return tagSets
}

// checkPolicyRules files one policy_rule_broken issue per participating rule the container breaks, in citation order.
func checkPolicyRules(packed interface{}, spec *containerSpec, context *checkContext, issues *[]ResultIssue) {
	if len(context.policyRules) == 0 {
		return
	}
	tagSets := placementTagSets(packed, context)
	label := newPackedLabel(packed)
	for _, rule := range context.policyRules {
		why := brokenPolicyRule(rule, tagSets, spec.tags)
		if why == "" {
			continue
		}
		*issues = append(*issues, ResultIssue{"policy_rule_broken",
			label.String() + ": " + textOf(get(rule, "id", nil)) + "@" + pyStr(get(rule, "version", nil)) + ": " + why})
		label.verify()
	}
}
