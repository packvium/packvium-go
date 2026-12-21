// A test harness for cross-engine conformance; not a supported interface.
//
// Command packvium-intelligence-probe answers intelligence-layer cases in batch, as
// conformance/intelligence/README.md specifies. stdin is a JSON list of {"operation",
// "arguments"} cases; stdout is one JSON line per case, in order: {"answer": value}, or a
// refusal {"error": code, "message": text}. A refusal is an answer, so the probe exits 0 unless
// it cannot run at all, and then 255.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"sort"
	"strconv"

	"github.com/packvium/packvium-go/commerce"
	"github.com/packvium/packvium-go/intelligence/outcomes"
	"github.com/packvium/packvium-go/intelligence/pareto"
	"github.com/packvium/packvium-go/intelligence/recommendations"
	"github.com/packvium/packvium-go/intelligence/simulation"
	"github.com/packvium/packvium-go/internal/jsonvalue"
)

const fatalStatus = 255

// probeFault is a case the probe cannot answer as the reference does. The reference re-raises
// a lookup or a type error rather than answering it, so the run stops here as well.
type probeFault struct{ message string }

func (fault *probeFault) Error() string { return fault.message }

func faultf(format string, arguments ...interface{}) error {
	return &probeFault{fmt.Sprintf(format, arguments...)}
}

func isFault(err error) bool {
	_, faulted := err.(*probeFault)
	return faulted
}

type batchCase struct {
	Operation string      `json:"operation"`
	Arguments interface{} `json:"arguments"`
}

type operation func(fields map[string]interface{}) (interface{}, error)

var operations = map[string]operation{
	"dominates":       dominatesOperation,
	"generate_report": generateReportOperation,
	"ledger":          ledgerOperation,
	"scenarios":       scenariosOperation,
	"approve_catalog": approveCatalogOperation,
	"approve_policy":  approvePolicyOperation,
}

func main() {
	os.Exit(run(os.Stdin, os.Stdout, os.Stderr))
}

func run(stdin io.Reader, stdout, stderr io.Writer) int {
	decoder := json.NewDecoder(stdin)
	decoder.UseNumber()
	var cases []batchCase
	if err := decoder.Decode(&cases); err != nil {
		return fatal(stderr, err)
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	for _, batched := range cases {
		answer, err := outcome(batched)
		if err != nil {
			return fatal(stderr, err)
		}
		if err := encoder.Encode(answer); err != nil {
			return fatal(stderr, err)
		}
	}
	return 0
}

func fatal(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "packvium-intelligence-probe: %v\n", err)
	return fatalStatus
}

// outcome is one case's answer, or the refusal its library error names. A fault ends the run.
func outcome(batched batchCase) (map[string]interface{}, error) {
	execute, known := operations[batched.Operation]
	if !known {
		return nil, faultf("unknown operation %q", batched.Operation)
	}
	decoded, err := decodeValue(batched.Arguments)
	if err != nil {
		return nil, err
	}
	fields, err := asMap(decoded)
	if err != nil {
		return nil, err
	}
	answer, err := execute(fields)
	if isFault(err) {
		return nil, err
	}
	if err != nil {
		return refusal(err), nil
	}
	return map[string]interface{}{"answer": answer}, nil
}

// ------------------------------------------------------------------------ typed values

// tags are the typed-value encodings of conformance/intelligence/README.md.
var tags = map[string]bool{"int": true, "float": true, "str": true, "map": true}

func decodeValue(value interface{}) (interface{}, error) {
	switch typed := value.(type) {
	case []interface{}:
		return decodeList(typed)
	case map[string]interface{}:
		if tag, text, tagged := taggedEntry(typed); tagged {
			return decodeTag(tag, text)
		}
		return decodeRecord(typed)
	}
	return value, nil
}

func decodeList(list []interface{}) (interface{}, error) {
	decoded := make([]interface{}, 0, len(list))
	for _, entry := range list {
		value, err := decodeValue(entry)
		if err != nil {
			return nil, err
		}
		decoded = append(decoded, value)
	}
	return decoded, nil
}

func decodeRecord(record map[string]interface{}) (interface{}, error) {
	decoded := make(map[string]interface{}, len(record))
	for key, entry := range record {
		value, err := decodeValue(entry)
		if err != nil {
			return nil, err
		}
		decoded[key] = value
	}
	return decoded, nil
}

// taggedEntry is the tag and text of an object that is a typed value: exactly one key, and
// that key one of the tags.
func taggedEntry(object map[string]interface{}) (string, interface{}, bool) {
	if len(object) != 1 {
		return "", nil, false
	}
	for tag, text := range object {
		return tag, text, tags[tag]
	}
	return "", nil, false
}

func decodeTag(tag string, text interface{}) (interface{}, error) {
	switch tag {
	case "int":
		return integerTag(text)
	case "float":
		return floatTag(text)
	case "str":
		return text, nil
	}
	return decodeMapTag(text)
}

func integerTag(text interface{}) (interface{}, error) {
	digits, err := asString(text)
	if err != nil {
		return nil, err
	}
	if number, parseErr := strconv.ParseInt(digits, 10, 64); parseErr == nil {
		return number, nil
	}
	number, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return nil, faultf("%q is not an integer", digits)
	}
	return number, nil
}

// floatTag reads Python's repr spellings. A spelling past float64's range is an infinity, as
// Python's float() reads it, not an error.
func floatTag(text interface{}) (interface{}, error) {
	spelling, err := asString(text)
	if err != nil {
		return nil, err
	}
	number, parseErr := strconv.ParseFloat(spelling, 64)
	if parseErr != nil && !isRangeError(parseErr) {
		return nil, faultf("%q is not a float", spelling)
	}
	return number, nil
}

func isRangeError(err error) bool {
	numberError, ok := err.(*strconv.NumError)
	return ok && numberError.Err == strconv.ErrRange
}

func decodeMapTag(text interface{}) (interface{}, error) {
	pairs, err := asList(text)
	if err != nil {
		return nil, err
	}
	decoded := make(map[string]interface{}, len(pairs))
	for _, pair := range pairs {
		entry, err := asList(pair)
		if err != nil {
			return nil, err
		}
		if len(entry) != 2 {
			return nil, faultf("a map entry is a [key, value] pair")
		}
		key, err := asString(entry[0])
		if err != nil {
			return nil, err
		}
		value, err := decodeValue(entry[1])
		if err != nil {
			return nil, err
		}
		decoded[key] = value
	}
	return decoded, nil
}

// encodeValue writes a native value in the typed encoding, for the answers that carry a
// payload of any shape.
func encodeValue(value interface{}) (interface{}, error) {
	switch typed := value.(type) {
	case nil, bool, string:
		return typed, nil
	case int64:
		return intAnswer(typed), nil
	case *big.Int:
		return map[string]interface{}{"int": typed.String()}, nil
	case float64:
		return floatAnswer(typed), nil
	case map[string]interface{}:
		return encodeMap(typed)
	case []interface{}:
		return encodeList(typed)
	}
	return nil, faultf("cannot encode a %T", value)
}

func encodeList(values []interface{}) (interface{}, error) {
	encoded := make([]interface{}, 0, len(values))
	for _, value := range values {
		item, err := encodeValue(value)
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, item)
	}
	return encoded, nil
}

func encodeMap(values map[string]interface{}) (interface{}, error) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]interface{}, 0, len(keys))
	for _, key := range keys {
		item, err := encodeValue(values[key])
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, []interface{}{key, item})
	}
	return map[string]interface{}{"map": pairs}, nil
}

// plainValue reads an argument that is plain JSON with plain integers the way the commerce
// package reads a document: through jsonvalue, which keeps every integer exact.
func plainValue(value interface{}) (interface{}, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, faultf("cannot read a plain value: %v", err)
	}
	decoded, err := jsonvalue.DecodeBytes(encoded)
	if err != nil {
		return nil, faultf("cannot read a plain value: %v", err)
	}
	return decoded, nil
}

// ------------------------------------------------------------------------- conversions

func asMap(value interface{}) (map[string]interface{}, error) {
	typed, ok := value.(map[string]interface{})
	if !ok {
		return nil, faultf("expected a mapping, got %v", value)
	}
	return typed, nil
}

func asList(value interface{}) ([]interface{}, error) {
	typed, ok := value.([]interface{})
	if !ok {
		return nil, faultf("expected a list, got %v", value)
	}
	return typed, nil
}

func asString(value interface{}) (string, error) {
	typed, ok := value.(string)
	if !ok {
		return "", faultf("expected a string, got %v", value)
	}
	return typed, nil
}

func asStrings(value interface{}) ([]string, error) {
	entries, err := asList(value)
	if err != nil {
		return nil, err
	}
	strs := make([]string, 0, len(entries))
	for _, entry := range entries {
		text, err := asString(entry)
		if err != nil {
			return nil, err
		}
		strs = append(strs, text)
	}
	return strs, nil
}

func asBool(value interface{}) (bool, error) {
	typed, ok := value.(bool)
	if !ok {
		return false, faultf("expected a boolean, got %v", value)
	}
	return typed, nil
}

func asInt64(value interface{}) (int64, error) {
	typed, ok := value.(int64)
	if !ok {
		return 0, faultf("expected an integer within 64 bits, got %v", value)
	}
	return typed, nil
}

// asFloat64 reads a metric. Python holds every metric as a float, so an integer metric is
// converted, rounding to the nearest double as float() does.
func asFloat64(value interface{}) (float64, error) {
	switch typed := value.(type) {
	case float64:
		return typed, nil
	case int64:
		return float64(typed), nil
	case *big.Int:
		number, _ := new(big.Float).SetInt(typed).Float64()
		return number, nil
	}
	return 0, faultf("expected a number, got %v", value)
}

// optionalString is nil for an absent value and the string otherwise.
func optionalString(value interface{}) (*string, error) {
	if value == nil {
		return nil, nil
	}
	text, err := asString(value)
	if err != nil {
		return nil, err
	}
	return &text, nil
}

func optionalInt64(value interface{}) (*int64, error) {
	if value == nil {
		return nil, nil
	}
	number, err := asInt64(value)
	if err != nil {
		return nil, err
	}
	return &number, nil
}

// textOrEmpty reads an optional string, empty for an absent one.
func textOrEmpty(value interface{}) (string, error) {
	if value == nil {
		return "", nil
	}
	return asString(value)
}

func metricsOf(value interface{}) (map[string]float64, error) {
	fields, err := asMap(value)
	if err != nil {
		return nil, err
	}
	metrics := make(map[string]float64, len(fields))
	for axis, entry := range fields {
		number, err := asFloat64(entry)
		if err != nil {
			return nil, err
		}
		metrics[axis] = number
	}
	return metrics, nil
}

func flagsOf(value interface{}) (map[string]bool, error) {
	fields, err := asMap(value)
	if err != nil {
		return nil, err
	}
	flags := make(map[string]bool, len(fields))
	for axis, entry := range fields {
		flag, err := asBool(entry)
		if err != nil {
			return nil, err
		}
		flags[axis] = flag
	}
	return flags, nil
}

// ------------------------------------------------------------------------------ answers

func intAnswer(number int64) map[string]interface{} {
	return map[string]interface{}{"int": strconv.FormatInt(number, 10)}
}

func floatAnswer(number float64) map[string]interface{} {
	return map[string]interface{}{"float": pythonFloat(number)}
}

// pythonFloat is Python's repr of a float. jsonvalue.FloatRepr writes the finite numbers the way
// Python does, but names the non-finite ones as JSON does, so those are written here.
func pythonFloat(number float64) string {
	switch {
	case math.IsNaN(number):
		return "nan"
	case math.IsInf(number, 1):
		return "inf"
	case math.IsInf(number, -1):
		return "-inf"
	}
	return jsonvalue.FloatRepr(number)
}

// optionalText is null for an absent value, which the library holds as the empty string.
func optionalText(text string) interface{} {
	if text == "" {
		return nil
	}
	return text
}

func stringList(values []string) []interface{} {
	listed := make([]interface{}, 0, len(values))
	for _, value := range values {
		listed = append(listed, value)
	}
	return listed
}

func refusal(err error) map[string]interface{} {
	return map[string]interface{}{"error": errorCode(err), "message": err.Error()}
}

// errorCode names the class of a library error. The commerce package has no error type but
// its input error, so every other error reads as a plain ValueError: invalid_argument.
func errorCode(err error) string {
	switch err.(type) {
	case *pareto.NonFiniteMetricError:
		return "non_finite_metric"
	case *pareto.InconsistentAxesError:
		return "inconsistent_axes"
	case *pareto.ParetoReportError:
		return "pareto_report"
	case *outcomes.DuplicateEventMismatchError:
		return "duplicate_event_mismatch"
	case *outcomes.OutcomeEventNotFoundError:
		return "outcome_event_not_found"
	case *outcomes.UnsupportedOutcomeFieldError:
		return "unsupported_outcome_field"
	case *outcomes.OutcomeError:
		return "outcome"
	case *simulation.MismatchedOrderCorpusError:
		return "mismatched_order_corpus"
	case *simulation.ScenarioError:
		return "scenario"
	case *recommendations.RecommendationError:
		return "recommendation"
	case *commerce.InputError:
		return "commerce_input"
	}
	return "invalid_argument"
}

// ------------------------------------------------------------------- pareto reports

func dominatesOperation(fields map[string]interface{}) (interface{}, error) {
	a, err := metricsOf(fields["a"])
	if err != nil {
		return nil, err
	}
	b, err := metricsOf(fields["b"])
	if err != nil {
		return nil, err
	}
	higher, err := flagsOf(fields["higher_is_better"])
	if err != nil {
		return nil, err
	}
	dominates, err := pareto.Dominates(a, b, higher)
	if err != nil {
		return nil, err
	}
	return dominates, nil
}

func generateReportOperation(fields map[string]interface{}) (interface{}, error) {
	entries, err := asList(fields["candidates"])
	if err != nil {
		return nil, err
	}
	candidates := make([]pareto.CandidateResult, 0, len(entries))
	for _, entry := range entries {
		candidate, err := candidateFrom(entry)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	higher, err := flagsOf(fields["higher_is_better"])
	if err != nil {
		return nil, err
	}
	reports, err := pareto.GenerateReport(candidates, higher)
	if err != nil {
		return nil, err
	}
	return reportAnswers(reports), nil
}

func candidateFrom(value interface{}) (pareto.CandidateResult, error) {
	fields, err := asMap(value)
	if err != nil {
		return pareto.CandidateResult{}, err
	}
	profile, err := asString(fields["profile"])
	if err != nil {
		return pareto.CandidateResult{}, err
	}
	engine, err := asString(fields["engine"])
	if err != nil {
		return pareto.CandidateResult{}, err
	}
	metrics, err := metricsOf(fields["metrics"])
	if err != nil {
		return pareto.CandidateResult{}, err
	}
	return pareto.NewCandidateResult(profile, engine, metrics)
}

func reportAnswers(reports []pareto.ProfileReport) []interface{} {
	answers := make([]interface{}, 0, len(reports))
	for _, report := range reports {
		answers = append(answers, map[string]interface{}{
			"profile":        report.Profile(),
			"pareto_optimal": stringList(report.ParetoOptimal()),
			"dominated":      stringList(report.Dominated()),
			"winner":         optionalText(report.Winner()),
		})
	}
	return answers
}

// ------------------------------------------------------------------------------ ledger

func ledgerOperation(fields map[string]interface{}) (interface{}, error) {
	steps, err := asList(fields["steps"])
	if err != nil {
		return nil, err
	}
	ledger := outcomes.NewOutcomeLedger()
	answers := make([]interface{}, 0, len(steps))
	for _, raw := range steps {
		step, err := asMap(raw)
		if err != nil {
			return nil, err
		}
		answer, err := ledgerStep(ledger, step)
		if err != nil {
			return nil, err
		}
		answers = append(answers, answer)
	}
	return answers, nil
}

// ledgerStep answers one step. A refused step leaves the ledger as it was and the run goes on,
// so a library refusal is this step's answer; only a fault ends the run.
func ledgerStep(ledger *outcomes.OutcomeLedger, step map[string]interface{}) (interface{}, error) {
	if len(step) != 1 {
		return nil, faultf("a ledger step names exactly one action, got %d", len(step))
	}
	var action string
	var argument interface{}
	for name, value := range step {
		action, argument = name, value
	}
	answer, err := ledgerAction(ledger, action, argument)
	if isFault(err) {
		return nil, err
	}
	if err != nil {
		return refusal(err), nil
	}
	return answer, nil
}

func ledgerAction(ledger *outcomes.OutcomeLedger, action string, argument interface{}) (interface{}, error) {
	switch action {
	case "record":
		return recordEvent(ledger, argument)
	case "events_for_decision":
		decisionID, err := asString(argument)
		if err != nil {
			return nil, err
		}
		return eventIDsAnswer(ledger.EventsForDecision(decisionID)), nil
	case "current_view":
		decisionID, err := asString(argument)
		if err != nil {
			return nil, err
		}
		return eventIDsAnswer(ledger.CurrentView(decisionID)), nil
	case "view_as_of":
		return viewAsOf(ledger, argument)
	}
	return nil, faultf("unknown ledger step %q", action)
}

func viewAsOf(ledger *outcomes.OutcomeLedger, argument interface{}) (interface{}, error) {
	pair, err := asList(argument)
	if err != nil {
		return nil, err
	}
	if len(pair) != 2 {
		return nil, faultf("view_as_of takes a decision id and a time")
	}
	decisionID, err := asString(pair[0])
	if err != nil {
		return nil, err
	}
	at, err := asInt64(pair[1])
	if err != nil {
		return nil, err
	}
	events, err := ledger.ViewAsOf(decisionID, at)
	if err != nil {
		return nil, err
	}
	return eventIDsAnswer(events), nil
}

func recordEvent(ledger *outcomes.OutcomeLedger, argument interface{}) (interface{}, error) {
	fields, err := asMap(argument)
	if err != nil {
		return nil, err
	}
	event, err := eventFrom(fields)
	if err != nil {
		return nil, err
	}
	recorded, err := ledger.Record(event)
	if err != nil {
		return nil, err
	}
	answer, err := eventAnswer(recorded)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"event": answer}, nil
}

func eventFrom(fields map[string]interface{}) (outcomes.OutcomeEvent, error) {
	eventID, err := asString(fields["event_id"])
	if err != nil {
		return outcomes.OutcomeEvent{}, err
	}
	decisionID, err := asString(fields["decision_id"])
	if err != nil {
		return outcomes.OutcomeEvent{}, err
	}
	eventType, err := asString(fields["event_type"])
	if err != nil {
		return outcomes.OutcomeEvent{}, err
	}
	payload, err := asMap(fields["payload"])
	if err != nil {
		return outcomes.OutcomeEvent{}, err
	}
	recordedAt, err := asInt64(fields["recorded_at"])
	if err != nil {
		return outcomes.OutcomeEvent{}, err
	}
	supersedes, err := textOrEmpty(fields["supersedes"])
	if err != nil {
		return outcomes.OutcomeEvent{}, err
	}
	return outcomes.NewOutcomeEvent(outcomes.OutcomeEventSpec{
		EventID: eventID, DecisionID: decisionID, EventType: outcomes.OutcomeEventType(eventType),
		Payload: payload, RecordedAt: recordedAt, Supersedes: supersedes,
	})
}

func eventAnswer(event outcomes.OutcomeEvent) (map[string]interface{}, error) {
	payload, err := encodeValue(event.Payload())
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"event_id":    event.EventID(),
		"decision_id": event.DecisionID(),
		"event_type":  string(event.EventType()),
		"payload":     payload,
		"recorded_at": intAnswer(event.RecordedAt()),
		"supersedes":  optionalText(event.Supersedes()),
	}, nil
}

func eventIDsAnswer(events []outcomes.OutcomeEvent) map[string]interface{} {
	ids := make([]interface{}, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.EventID())
	}
	return map[string]interface{}{"events": ids}
}

// ----------------------------------------------------------------------------- scenarios

func scenariosOperation(fields map[string]interface{}) (interface{}, error) {
	baseline, err := scenarioFrom(fields["baseline"])
	if err != nil {
		return nil, err
	}
	treatment, err := scenarioFrom(fields["treatment"])
	if err != nil {
		return nil, err
	}
	answer := map[string]interface{}{
		"baseline":  scenarioAnswer(baseline),
		"treatment": scenarioAnswer(treatment),
	}
	if _, present := fields["higher_is_better"]; present {
		higher, err := flagsOf(fields["higher_is_better"])
		if err != nil {
			return nil, err
		}
		reports, err := simulation.CompareScenarios(baseline, treatment, higher)
		if err != nil {
			return nil, err
		}
		answer["comparison"] = reportAnswers(reports)
	}
	if _, present := fields["recommend"]; present {
		recommendFields, err := asMap(fields["recommend"])
		if err != nil {
			return nil, err
		}
		proposed, err := proposeFrom(recommendFields, baseline, treatment)
		if err != nil {
			return nil, err
		}
		answer["recommendation"] = recommendationAnswer(proposed)
	}
	return answer, nil
}

// scenarioFrom runs one arm through the table evaluator: each order's row is the one whose
// order id and version pin match.
func scenarioFrom(value interface{}) (simulation.ScenarioResult, error) {
	fields, err := asMap(value)
	if err != nil {
		return simulation.ScenarioResult{}, err
	}
	scenarioID, err := asString(fields["scenario_id"])
	if err != nil {
		return simulation.ScenarioResult{}, err
	}
	pin, err := pinFrom(fields["pin"])
	if err != nil {
		return simulation.ScenarioResult{}, err
	}
	orderIDs, err := asStrings(fields["order_ids"])
	if err != nil {
		return simulation.ScenarioResult{}, err
	}
	rows, err := asList(fields["table"])
	if err != nil {
		return simulation.ScenarioResult{}, err
	}
	return simulation.RunScenario(scenarioID, pin, orderIDs, tableEvaluator(rows))
}

// tableEvaluator answers from the fixture's rows. A missing row is a fault, as the reference's
// lookup error is: the table does not describe that run.
func tableEvaluator(rows []interface{}) simulation.OrderEvaluator {
	return func(orderID string, pin simulation.ScenarioVersionPin) (simulation.OrderRunResult, error) {
		for _, raw := range rows {
			row, err := asMap(raw)
			if err != nil {
				return simulation.OrderRunResult{}, err
			}
			rowOrderID, err := asString(row["order_id"])
			if err != nil {
				return simulation.OrderRunResult{}, err
			}
			if rowOrderID != orderID {
				continue
			}
			rowPin, err := pinFrom(row["pin"])
			if err != nil {
				return simulation.OrderRunResult{}, err
			}
			if rowPin.Equal(pin) {
				return runFrom(row)
			}
		}
		return simulation.OrderRunResult{}, faultf("the table has no row for order %q under this pin", orderID)
	}
}

func runFrom(row map[string]interface{}) (simulation.OrderRunResult, error) {
	orderID, err := asString(row["order_id"])
	if err != nil {
		return simulation.OrderRunResult{}, err
	}
	succeeded, err := asBool(row["succeeded"])
	if err != nil {
		return simulation.OrderRunResult{}, err
	}
	metrics := map[string]float64{}
	if row["metrics"] != nil {
		metrics, err = metricsOf(row["metrics"])
		if err != nil {
			return simulation.OrderRunResult{}, err
		}
	}
	failureReason, err := textOrEmpty(row["failure_reason"])
	if err != nil {
		return simulation.OrderRunResult{}, err
	}
	return simulation.NewOrderRunResult(simulation.OrderRunSpec{
		OrderID: orderID, Succeeded: succeeded, Metrics: metrics, FailureReason: failureReason,
	})
}

func pinFrom(value interface{}) (simulation.ScenarioVersionPin, error) {
	fields, err := asMap(value)
	if err != nil {
		return simulation.ScenarioVersionPin{}, err
	}
	catalog, err := optionalInt64(fields["catalog_version"])
	if err != nil {
		return simulation.ScenarioVersionPin{}, err
	}
	tariff, err := optionalInt64(fields["tariff_version"])
	if err != nil {
		return simulation.ScenarioVersionPin{}, err
	}
	policy, err := optionalInt64(fields["policy_version"])
	if err != nil {
		return simulation.ScenarioVersionPin{}, err
	}
	policyVersions, err := policyVersionsFrom(fields["policy_versions"])
	if err != nil {
		return simulation.ScenarioVersionPin{}, err
	}
	solver, err := optionalString(fields["solver_version"])
	if err != nil {
		return simulation.ScenarioVersionPin{}, err
	}
	return simulation.NewScenarioVersionPin(simulation.VersionPinSpec{
		CatalogVersion: catalog, TariffVersion: tariff, PolicyVersion: policy,
		PolicyVersions: policyVersions, SolverVersion: solver,
	})
}

func policyVersionsFrom(value interface{}) ([]simulation.PolicyVersion, error) {
	if value == nil {
		return nil, nil
	}
	pairs, err := asList(value)
	if err != nil {
		return nil, err
	}
	versions := make([]simulation.PolicyVersion, 0, len(pairs))
	for _, pair := range pairs {
		entry, err := asList(pair)
		if err != nil {
			return nil, err
		}
		if len(entry) != 2 {
			return nil, faultf("a policy version is a [rule, version] pair")
		}
		ruleID, err := asString(entry[0])
		if err != nil {
			return nil, err
		}
		version, err := asInt64(entry[1])
		if err != nil {
			return nil, err
		}
		versions = append(versions, simulation.PolicyVersion{RuleID: ruleID, Version: version})
	}
	return versions, nil
}

func scenarioAnswer(result simulation.ScenarioResult) map[string]interface{} {
	runs := make([]interface{}, 0, len(result.Runs()))
	for _, run := range result.Runs() {
		runs = append(runs, map[string]interface{}{
			"order_id":       run.OrderID(),
			"succeeded":      run.Succeeded(),
			"metrics":        metricsAnswer(run.Metrics()),
			"failure_reason": optionalText(run.FailureReason()),
		})
	}
	return map[string]interface{}{
		"scenario_id":     result.ScenarioID(),
		"version_pin":     pinAnswer(result.VersionPin()),
		"order_ids":       stringList(result.OrderIDs()),
		"runs":            runs,
		"succeeded_count": intAnswer(int64(result.SucceededCount())),
		"failed_count":    intAnswer(int64(result.FailedCount())),
		"confidence":      floatAnswer(result.Confidence()),
	}
}

// metricsAnswer writes a run's metrics as doubles: Python answers every run metric as a float,
// whatever the evaluator wrote.
func metricsAnswer(metrics map[string]float64) map[string]interface{} {
	axes := make([]string, 0, len(metrics))
	for axis := range metrics {
		axes = append(axes, axis)
	}
	sort.Strings(axes)
	pairs := make([]interface{}, 0, len(axes))
	for _, axis := range axes {
		pairs = append(pairs, []interface{}{axis, floatAnswer(metrics[axis])})
	}
	return map[string]interface{}{"map": pairs}
}

func pinAnswer(pin simulation.ScenarioVersionPin) map[string]interface{} {
	policyVersions := make([]interface{}, 0, len(pin.PolicyVersions()))
	for _, version := range pin.PolicyVersions() {
		policyVersions = append(policyVersions, []interface{}{version.RuleID, intAnswer(version.Version)})
	}
	return map[string]interface{}{
		"catalog_version": optionalIntAnswer(pin.CatalogVersion()),
		"tariff_version":  optionalIntAnswer(pin.TariffVersion()),
		"policy_version":  optionalIntAnswer(pin.PolicyVersion()),
		"policy_versions": policyVersions,
		"solver_version":  optionalStringAnswer(pin.SolverVersion()),
	}
}

func optionalIntAnswer(number *int64) interface{} {
	if number == nil {
		return nil
	}
	return intAnswer(*number)
}

func optionalStringAnswer(text *string) interface{} {
	if text == nil {
		return nil
	}
	return *text
}

// proposeFrom is the recommendation the evidence supports, or nil when it is too thin.
func proposeFrom(fields map[string]interface{}, baseline, treatment simulation.ScenarioResult) (*recommendations.Recommendation, error) {
	recommendationID, err := asString(fields["recommendation_id"])
	if err != nil {
		return nil, err
	}
	proposal, err := asString(fields["proposal"])
	if err != nil {
		return nil, err
	}
	constraints, err := asStrings(fields["constraints"])
	if err != nil {
		return nil, err
	}
	rollbackPlan, err := asString(fields["rollback_plan"])
	if err != nil {
		return nil, err
	}
	cohort, err := asInt64(fields["minimum_cohort_size"])
	if err != nil {
		return nil, err
	}
	confidence, err := asFloat64(fields["minimum_confidence"])
	if err != nil {
		return nil, err
	}
	return recommendations.Propose(recommendationID, proposal, baseline, treatment, recommendations.Evidence{
		Constraints: constraints, RollbackPlan: rollbackPlan,
		MinimumCohortSize: int(cohort), MinimumConfidence: confidence,
	})
}

func recommendationAnswer(recommendation *recommendations.Recommendation) interface{} {
	if recommendation == nil {
		return nil
	}
	deltas := make([]interface{}, 0, len(recommendation.ExpectedDeltas()))
	for _, delta := range recommendation.ExpectedDeltas() {
		deltas = append(deltas, map[string]interface{}{
			"metric":         delta.Metric(),
			"baseline_mean":  floatAnswer(delta.BaselineMean()),
			"treatment_mean": floatAnswer(delta.TreatmentMean()),
		})
	}
	return map[string]interface{}{
		"recommendation_id":    recommendation.RecommendationID(),
		"proposal":             recommendation.Proposal(),
		"supporting_order_ids": stringList(recommendation.SupportingOrderIDs()),
		"expected_deltas":      deltas,
		"confidence":           floatAnswer(recommendation.Confidence()),
		"constraints":          stringList(recommendation.Constraints()),
		"rollback_plan":        recommendation.RollbackPlan(),
	}
}

// ----------------------------------------------------------------------------- approvals

// recommendationArgument proposes the recommendation an approval case approves, from its own
// two scenarios. A case that proposes nothing has no approval to answer, so the run stops.
func recommendationArgument(fields map[string]interface{}) (recommendations.Recommendation, error) {
	baseline, err := scenarioFrom(fields["baseline"])
	if err != nil {
		return recommendations.Recommendation{}, err
	}
	treatment, err := scenarioFrom(fields["treatment"])
	if err != nil {
		return recommendations.Recommendation{}, err
	}
	recommendFields, err := asMap(fields["recommend"])
	if err != nil {
		return recommendations.Recommendation{}, err
	}
	proposed, err := proposeFrom(recommendFields, baseline, treatment)
	if err != nil {
		return recommendations.Recommendation{}, err
	}
	if proposed == nil {
		return recommendations.Recommendation{}, faultf("an approval case must propose a recommendation")
	}
	return *proposed, nil
}

// approvalTime is the instant of approval, refused when negative before anything is read.
func approvalTime(fields map[string]interface{}) (int64, error) {
	approvedAt, err := asInt64(fields["approved_at"])
	if err != nil {
		return 0, err
	}
	if approvedAt < 0 {
		return 0, errors.New("approved_at cannot be negative")
	}
	return approvedAt, nil
}

// loadDocument reads a whole plain commerce document, as the commerce package reads it.
func loadDocument(value interface{}) (*commerce.Document, error) {
	plain, err := plainValue(value)
	if err != nil {
		return nil, err
	}
	return commerce.LoadDocument(plain)
}

func approveCatalogOperation(fields map[string]interface{}) (interface{}, error) {
	recommendation, err := recommendationArgument(fields)
	if err != nil {
		return nil, err
	}
	approvedAt, err := approvalTime(fields)
	if err != nil {
		return nil, err
	}
	document, err := loadDocument(fields["document"])
	if err != nil {
		return nil, err
	}
	catalogID, err := asString(fields["catalog_id"])
	if err != nil {
		return nil, err
	}
	effectiveAt, err := asInt64(fields["effective_at"])
	if err != nil {
		return nil, err
	}
	snapshotFields, err := asMap(fields["snapshot"])
	if err != nil {
		return nil, err
	}
	// The appended version is read as the document would hold it, so an invalid one refuses
	// before anything is published. Its snapshot is built from the arguments below, because the
	// commerce package exports no way to read a loaded version's snapshot back.
	if _, err := appendedCatalog(catalogID, effectiveAt, approvedAt, snapshotFields); err != nil {
		return nil, err
	}
	snapshot, err := catalogSnapshotFrom(snapshotFields)
	if err != nil {
		return nil, err
	}
	registry, err := catalogRegistry(document, catalogID)
	if err != nil {
		return nil, err
	}
	record, err := recommendations.ApproveCatalog(recommendation, registry, snapshot, approvedAt, effectiveAt)
	if err != nil {
		return nil, err
	}
	return approvalAnswer(record), nil
}

func appendedCatalog(catalogID string, effectiveAt, publishedAt int64, snapshot map[string]interface{}) (*commerce.Document, error) {
	version := map[string]interface{}{"effective_at": effectiveAt, "published_at": publishedAt, "snapshot": snapshot}
	catalog := map[string]interface{}{"catalog_id": catalogID, "versions": []interface{}{version}}
	return loadDocument(map[string]interface{}{"catalogs": []interface{}{catalog}})
}

func catalogRegistry(document *commerce.Document, catalogID string) (*commerce.CatalogRegistry, error) {
	if registry, exists := document.Catalogs[catalogID]; exists {
		return registry, nil
	}
	return commerce.NewCatalogRegistry(catalogID)
}

// catalogSnapshotFrom builds the snapshot's items and cartons, the sections the corpus holds.
// The other sections are not built, and a case that carries one stops the run rather than being
// published without them.
func catalogSnapshotFrom(fields map[string]interface{}) (*commerce.CatalogSnapshot, error) {
	for _, section := range []string{"pallets", "exclusions", "overrides"} {
		if _, present := fields[section]; present {
			return nil, faultf("the probe does not build the snapshot's %s section", section)
		}
	}
	items, err := itemsFrom(fields["items"])
	if err != nil {
		return nil, err
	}
	cartons, err := cartonsFrom(fields["cartons"])
	if err != nil {
		return nil, err
	}
	return &commerce.CatalogSnapshot{Items: items, Cartons: cartons}, nil
}

func itemsFrom(value interface{}) ([]commerce.ItemMaster, error) {
	if value == nil {
		return nil, nil
	}
	entries, err := asList(value)
	if err != nil {
		return nil, err
	}
	items := make([]commerce.ItemMaster, 0, len(entries))
	for _, entry := range entries {
		fields, err := asMap(entry)
		if err != nil {
			return nil, err
		}
		id, err := asString(fields["id"])
		if err != nil {
			return nil, err
		}
		dimensions, err := plainNumbers(fields["dimensions_mm"])
		if err != nil {
			return nil, err
		}
		weight, err := plainNumber(fields["weight_g"])
		if err != nil {
			return nil, err
		}
		description, err := textOrEmpty(fields["description"])
		if err != nil {
			return nil, err
		}
		items = append(items, commerce.ItemMaster{ID: id, DimensionsMM: dimensions, WeightG: weight, Description: description})
	}
	return items, nil
}

func cartonsFrom(value interface{}) ([]commerce.CartonMaster, error) {
	if value == nil {
		return nil, nil
	}
	entries, err := asList(value)
	if err != nil {
		return nil, err
	}
	cartons := make([]commerce.CartonMaster, 0, len(entries))
	for _, entry := range entries {
		fields, err := asMap(entry)
		if err != nil {
			return nil, err
		}
		id, err := asString(fields["id"])
		if err != nil {
			return nil, err
		}
		inner, err := plainNumbers(fields["inner_dimensions_mm"])
		if err != nil {
			return nil, err
		}
		maxPayload, err := plainNumber(fields["max_payload_g"])
		if err != nil {
			return nil, err
		}
		cost, err := plainNumber(fields["cost_minor"])
		if err != nil {
			return nil, err
		}
		cartons = append(cartons, commerce.CartonMaster{ID: id, InnerDimensionsMM: inner, MaxPayloadG: maxPayload, CostMinor: cost})
	}
	return cartons, nil
}

func plainNumbers(value interface{}) ([]*big.Int, error) {
	entries, err := asList(value)
	if err != nil {
		return nil, err
	}
	numbers := make([]*big.Int, 0, len(entries))
	for _, entry := range entries {
		number, err := plainNumber(entry)
		if err != nil {
			return nil, err
		}
		numbers = append(numbers, number)
	}
	return numbers, nil
}

// plainNumber reads one plain integer, which decoding kept as its exact literal.
func plainNumber(value interface{}) (*big.Int, error) {
	literal, ok := value.(json.Number)
	if !ok {
		return nil, faultf("expected a plain integer, got %v", value)
	}
	number, ok := new(big.Int).SetString(literal.String(), 10)
	if !ok {
		return nil, faultf("%s is not a plain integer", literal)
	}
	return number, nil
}

func approvePolicyOperation(fields map[string]interface{}) (interface{}, error) {
	recommendation, err := recommendationArgument(fields)
	if err != nil {
		return nil, err
	}
	approvedAt, err := approvalTime(fields)
	if err != nil {
		return nil, err
	}
	document, err := loadDocument(fields["document"])
	if err != nil {
		return nil, err
	}
	ruleID, err := asString(fields["rule_id"])
	if err != nil {
		return nil, err
	}
	scope, err := asString(fields["scope"])
	if err != nil {
		return nil, err
	}
	action, err := asString(fields["action"])
	if err != nil {
		return nil, err
	}
	predicates, err := asList(fields["predicates"])
	if err != nil {
		return nil, err
	}
	priority, err := asInt64(fields["priority"])
	if err != nil {
		return nil, err
	}
	effectiveAt, err := asInt64(fields["effective_at"])
	if err != nil {
		return nil, err
	}
	if _, err := appendedPolicy(ruleID, scope, action, predicates, priority, effectiveAt); err != nil {
		return nil, err
	}
	terms, err := predicatesFrom(predicates)
	if err != nil {
		return nil, err
	}
	change := recommendations.PolicyChange{
		RuleID: ruleID, Scope: commerce.PolicyScope(scope), Action: commerce.PolicyAction(action),
		Predicates: terms, Priority: priority, EffectiveAt: effectiveAt,
	}
	record, err := recommendations.ApprovePolicy(recommendation, document.Policies, change, approvedAt)
	if err != nil {
		return nil, err
	}
	return approvalAnswer(record), nil
}

// appendedPolicy reads the appended rule version as the document would hold it, so an invalid one
// refuses before anything is published.
func appendedPolicy(ruleID, scope, action string, predicates []interface{}, priority, effectiveAt int64) (*commerce.Document, error) {
	version := map[string]interface{}{
		"scope": scope, "action": action, "predicates": predicates,
		"priority": priority, "effective_at": effectiveAt,
	}
	rule := map[string]interface{}{"rule_id": ruleID, "versions": []interface{}{version}}
	return loadDocument(map[string]interface{}{"policy_rules": []interface{}{rule}})
}

func predicatesFrom(entries []interface{}) ([]commerce.PolicyPredicate, error) {
	predicates := make([]commerce.PolicyPredicate, 0, len(entries))
	for _, entry := range entries {
		fields, err := asMap(entry)
		if err != nil {
			return nil, err
		}
		scope, err := asString(fields["scope"])
		if err != nil {
			return nil, err
		}
		field, err := asString(fields["field"])
		if err != nil {
			return nil, err
		}
		operator, err := asString(fields["operator"])
		if err != nil {
			return nil, err
		}
		value, err := plainValue(fields["value"])
		if err != nil {
			return nil, err
		}
		predicate, err := commerce.NewPolicyPredicate(commerce.PolicyScope(scope), field, commerce.PolicyOperator(operator), value)
		if err != nil {
			return nil, err
		}
		predicates = append(predicates, predicate)
	}
	return predicates, nil
}

func approvalAnswer(record recommendations.ApprovalRecord) map[string]interface{} {
	return map[string]interface{}{
		"recommendation_id": record.RecommendationID(),
		"approved_at":       intAnswer(record.ApprovedAt()),
		"published_version": intAnswer(record.PublishedVersion()),
	}
}
