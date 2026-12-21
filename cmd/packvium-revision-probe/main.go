// A test harness for cross-engine conformance; not a supported interface.
//
// Command packvium-revision-probe answers plan-revision, request-admission and request-packing
// cases in batch.
//
// stdin is a JSON list of cases; stdout is one JSON line per case, in order:
// {"error": code-or-null, "message": text-or-null, "json": text-or-null}. An "admit" case packs
// a request through the ordinary JSON entry point and answers "admitted", or the refusal with
// its "reason" and "field" as well. A "pack" case answers the same refusals, and on success the
// result document as indented JSON text, exactly as the packvium command line writes it.
// A refusal is an outcome, not a failure, so the probe exits 0 unless it cannot run at all,
// and then 255.
//
// "packvium-revision-probe validate" answers result-validation cases instead: stdin is a JSON
// list of {"request": text, "result": text}, and each line is {"issues": [{"code", "detail"}]}
// or {"refusal": {"kind", "message"}}.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/intelligence/revisionoutcomes"
	"github.com/packvium/packvium-go/internal/canonicaljson"
	"github.com/packvium/packvium-go/internal/jsonvalue"
	"github.com/packvium/packvium-go/revisions"
	"github.com/packvium/packvium-go/serialization"
	"github.com/packvium/packvium-go/validation"
)

const fatalStatus = 255

func main() {
	if len(os.Args) > 1 && os.Args[1] == "validate" {
		os.Exit(validateCases(os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(run(os.Stdin, os.Stdout, os.Stderr))
}

func validateCases(stdin io.Reader, stdout, stderr io.Writer) int {
	var cases []struct {
		Request string `json:"request"`
		Result  string `json:"result"`
	}
	if err := json.NewDecoder(stdin).Decode(&cases); err != nil {
		return fatal(stderr, err)
	}
	encoder := json.NewEncoder(stdout)
	for _, testCase := range cases {
		if err := encoder.Encode(validationOutcome(testCase.Request, testCase.Result)); err != nil {
			return fatal(stderr, err)
		}
	}
	return 0
}

func validationOutcome(request, result string) map[string]interface{} {
	issues, err := validation.ValidateResult([]byte(request), []byte(result))
	if refusal, refused := err.(*validation.MalformedResult); refused {
		return map[string]interface{}{"refusal": map[string]interface{}{"kind": refusal.Kind, "message": refusal.Message}}
	}
	listed := make([]map[string]interface{}, len(issues))
	for index, issue := range issues {
		listed[index] = map[string]interface{}{"code": issue.Code, "detail": issue.Detail}
	}
	return map[string]interface{}{"issues": listed}
}

func run(stdin io.Reader, stdout, stderr io.Writer) int {
	decoded, err := jsonvalue.Decode(stdin)
	if err != nil {
		return fatal(stderr, err)
	}
	cases, ok := decoded.([]interface{})
	if !ok {
		return fatal(stderr, fmt.Errorf("stdin is not a JSON list of cases"))
	}
	encoder := json.NewEncoder(stdout)
	for _, raw := range cases {
		testCase, ok := raw.(map[string]interface{})
		if !ok {
			return fatal(stderr, fmt.Errorf("a case is not a JSON object"))
		}
		outcome, err := answer(testCase)
		if err != nil {
			return fatal(stderr, err)
		}
		// Encode writes the line's LF; U+2028 and U+2029 are escaped, so a reader splitting
		// lines on them cannot break one.
		if err := encoder.Encode(outcome); err != nil {
			return fatal(stderr, err)
		}
	}
	return 0
}

// answer is one case's outcome, or an error when the case itself cannot be answered.
func answer(testCase map[string]interface{}) (map[string]interface{}, error) {
	switch testCase["op"] {
	case "admit":
		return admit(testCase["request"]), nil
	case "pack":
		return pack(testCase["request"]), nil
	}
	text, err := revisionAnswer(testCase)
	if refusal, refused := err.(*revisions.Error); refused {
		return map[string]interface{}{"error": refusal.Code, "message": refusal.Message, "json": nil}, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"error": nil, "message": nil, "json": text}, nil
}

func revisionAnswer(testCase map[string]interface{}) (string, error) {
	switch testCase["op"] {
	case "root":
		return canonical(revisions.RootRevision(testCase["request"]))
	case "derive":
		return canonical(revisions.DeriveRevision(testCase["parent"], testCase["artifact"], testCase["events"]))
	case "apply":
		return canonical(revisions.ApplyEvents(testCase["request"], testCase["events"]))
	case "verify":
		issues, err := revisions.VerifyRevisionChain(testCase["revisions"], testCase["artifacts"])
		if err != nil {
			return "", err
		}
		listed := make([]interface{}, len(issues))
		for index, issue := range issues {
			listed[index] = map[string]interface{}{"code": issue.Code, "revision": issue.Revision, "detail": issue.Detail}
		}
		return revisions.CanonicalJSON(listed)
	case "digest":
		return revisions.DocumentDigest(testCase["document"])
	case "outcome_events":
		return outcomeEvents(testCase)
	}
	return "", fmt.Errorf("unknown op %v", testCase["op"])
}

func outcomeEvents(testCase map[string]interface{}) (string, error) {
	recordedAt, _ := canonicaljson.Integer(testCase["recorded_at"])
	decisionID, _ := testCase["decision_id"].(string)
	events, err := revisionoutcomes.RevisionOutcomeEvents(testCase["revision"], decisionID, recordedAt)
	if err != nil {
		return "", err
	}
	listed := make([]interface{}, len(events))
	for index, event := range events {
		listed[index] = map[string]interface{}{"event_id": event.EventID(), "decision_id": event.DecisionID(),
			"event_type": string(event.EventType()), "payload": event.Payload(), "recorded_at": event.RecordedAt()}
	}
	return revisions.CanonicalJSON(listed)
}

func canonical(document map[string]interface{}, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return revisions.CanonicalJSON(document)
}

func admit(request interface{}) map[string]interface{} {
	if _, err := serialization.Pack(request); err != nil {
		return refusalOutcome(err)
	}
	return map[string]interface{}{"error": nil, "message": nil, "json": "admitted"}
}

// pack answers the document the command line writes for the request: the same Pack call, then
// the same indentation, without the command line's trailing newline.
func pack(request interface{}) map[string]interface{} {
	result, err := serialization.Pack(request)
	if err != nil {
		return refusalOutcome(err)
	}
	encoded, err := jsonvalue.Indented(result)
	if err != nil {
		return refusalOutcome(err)
	}
	return map[string]interface{}{"error": nil, "message": nil, "json": encoded}
}

// refusalOutcome maps a packing error to the probe's refusal shape, with reason and field when
// the refusal carries them.
func refusalOutcome(err error) map[string]interface{} {
	if refusal, refused := err.(*domain.InvalidRequestError); refused {
		return map[string]interface{}{"error": refusal.Code, "message": refusal.Error(), "json": nil,
			"reason": refusal.Reason, "field": refusal.Field}
	}
	if refusal, refused := err.(*domain.ObjectRefusal); refused {
		return map[string]interface{}{"error": domain.InvalidRequestCode, "message": refusal.Error(), "json": nil,
			"reason": refusal.Reason, "field": ""}
	}
	if _, unsupported := err.(*serialization.UnsupportedFeatureError); unsupported {
		return map[string]interface{}{"error": "unsupported_feature", "message": err.Error(), "json": nil}
	}
	return map[string]interface{}{"error": "other", "message": err.Error(), "json": nil}
}

func fatal(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "packvium-revision-probe: %v\n", err)
	return fatalStatus
}
