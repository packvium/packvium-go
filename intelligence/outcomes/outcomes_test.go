package outcomes

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
)

// The distinction worth reading twice is ViewAsOf against CurrentView. Both fold the same
// immutable events; only one is safe to reconstruct a past belief with.

func shipped(t *testing.T, eventID, decisionID string, at int64, carton, supersedes string) OutcomeEvent {
	t.Helper()
	event, err := NewOutcomeEvent(OutcomeEventSpec{EventID: eventID, DecisionID: decisionID, EventType: ActualCarton,
		Payload: map[string]interface{}{"carton_id": carton, "catalog_version": 1}, RecordedAt: at, Supersedes: supersedes})
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func record(t *testing.T, ledger *OutcomeLedger, events ...OutcomeEvent) {
	t.Helper()
	for _, event := range events {
		if _, err := ledger.Record(event); err != nil {
			t.Fatal(err)
		}
	}
}

func ids(events []OutcomeEvent) []string {
	names := []string{}
	for _, event := range events {
		names = append(names, event.EventID())
	}
	return names
}

func expectIDs(t *testing.T, events []OutcomeEvent, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := ids(events); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// ------------------------------------------- recording is append-only and idempotent

func TestARecordedEventComesBackForItsDecision(t *testing.T) {
	ledger := NewOutcomeLedger()
	record(t, ledger, shipped(t, "e1", "d1", 100, "box-a", ""))
	expectIDs(t, ledger.EventsForDecision("d1"), "e1")
}

func TestAnUnknownDecisionHasAnEmptyHistoryRatherThanAnError(t *testing.T) {
	expectIDs(t, NewOutcomeLedger().EventsForDecision("never-shipped"))
}

// Duplicate delivery is a fact of every queue: repeating an event must neither double it nor
// be an error.
func TestRecordingTheIdenticalEventTwiceIsANoOp(t *testing.T) {
	ledger := NewOutcomeLedger()
	first, err := ledger.Record(shipped(t, "e1", "d1", 100, "box-a", ""))
	if err != nil {
		t.Fatal(err)
	}
	again, err := ledger.Record(shipped(t, "e1", "d1", 100, "box-a", ""))
	if err != nil || !again.Equal(first) || len(ledger.EventsForDecision("d1")) != 1 {
		t.Fatalf("%v %v", again, err)
	}
}

// Accepting different content under one id would make the ledger's history unreadable.
func TestReusingAnEventIDForDifferentContentIsRefused(t *testing.T) {
	ledger := NewOutcomeLedger()
	record(t, ledger, shipped(t, "e1", "d1", 100, "box-a", ""))
	_, err := ledger.Record(shipped(t, "e1", "d1", 100, "box-b", ""))
	var mismatch *DuplicateEventMismatchError
	var base *OutcomeError
	if !errors.As(err, &mismatch) || !errors.As(err, &base) || err.Error() != "event id 'e1' was already recorded with different content" {
		t.Fatalf("got %v", err)
	}
}

func TestEventsComeBackInRecordedOrder(t *testing.T) {
	ledger := NewOutcomeLedger()
	record(t, ledger, shipped(t, "e1", "d1", 300, "box-a", ""), shipped(t, "e2", "d1", 100, "box-a", ""),
		shipped(t, "e3", "d1", 200, "box-a", ""))
	expectIDs(t, ledger.EventsForDecision("d1"), "e1", "e2", "e3")
}

func TestDecisionsAreKeptApart(t *testing.T) {
	ledger := NewOutcomeLedger()
	record(t, ledger, shipped(t, "e1", "d1", 100, "box-a", ""), shipped(t, "e2", "d2", 100, "box-a", ""))
	expectIDs(t, ledger.EventsForDecision("d1"), "e1")
	expectIDs(t, ledger.EventsForDecision("d2"), "e2")
}

// ----------------------------------------- a correction supersedes rather than overwrites

func corrected(t *testing.T) *OutcomeLedger {
	ledger := NewOutcomeLedger()
	record(t, ledger, shipped(t, "e1", "d1", 100, "box-a", ""), shipped(t, "e2", "d1", 200, "box-b", "e1"))
	return ledger
}

func TestTheCorrectionReplacesTheOriginalInTheCurrentView(t *testing.T) {
	expectIDs(t, corrected(t).CurrentView("d1"), "e2")
}

// "Append-only" is the whole claim; a correction that erased what it corrected would make the
// ledger a mutable store wearing an immutable name.
func TestTheOriginalIsStillInTheUnfoldedHistory(t *testing.T) {
	expectIDs(t, corrected(t).EventsForDecision("d1"), "e1", "e2")
}

func TestSupersedingAnEventTheLedgerHasNeverSeenIsRefused(t *testing.T) {
	_, err := NewOutcomeLedger().Record(shipped(t, "e2", "d1", 200, "box-a", "ghost"))
	var missing *OutcomeEventNotFoundError
	if !errors.As(err, &missing) || err.Error() != "event 'e2' supersedes unknown event 'ghost'" {
		t.Fatalf("got %v", err)
	}
}

func TestAnEventCannotSupersedeItself(t *testing.T) {
	_, err := NewOutcomeEvent(OutcomeEventSpec{EventID: "e1", DecisionID: "d1", EventType: ActualCarton, RecordedAt: 100, Supersedes: "e1"})
	if err == nil || !strings.Contains(err.Error(), "cannot supersede itself") {
		t.Fatalf("got %v", err)
	}
}

// ---------------------------------------------- time travel is narrower than the current view

func history(t *testing.T) *OutcomeLedger {
	ledger := NewOutcomeLedger()
	record(t, ledger, shipped(t, "e1", "d1", 100, "box-a", ""), shipped(t, "e2", "d1", 300, "box-b", "e1"))
	return ledger
}

func viewAsOf(t *testing.T, ledger *OutcomeLedger, at int64) []OutcomeEvent {
	t.Helper()
	view, err := ledger.ViewAsOf("d1", at)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestBeforeAnythingWasRecordedTheViewIsEmpty(t *testing.T) {
	expectIDs(t, viewAsOf(t, history(t), 50))
}

func TestBetweenTheEventAndItsCorrectionTheOriginalStillStands(t *testing.T) {
	view := viewAsOf(t, history(t), 200)
	expectIDs(t, view, "e1")
	if view[0].Payload()["carton_id"] != "box-a" {
		t.Fatalf("%v", view[0].Payload())
	}
}

func TestAfterTheCorrectionTheCorrectionApplies(t *testing.T) {
	expectIDs(t, viewAsOf(t, history(t), 400), "e2")
}

// at is the instant the question is asked; an event recorded at that instant is not yet part
// of what was believed.
func TestTheBoundaryIsStrictlyBefore(t *testing.T) {
	expectIDs(t, viewAsOf(t, history(t), 100))
}

func TestTheCurrentViewDisagreesWithThePastOneOnPurpose(t *testing.T) {
	ledger := history(t)
	expectIDs(t, viewAsOf(t, ledger, 200), "e1")
	expectIDs(t, ledger.CurrentView("d1"), "e2")
}

func TestANegativeInstantIsRefused(t *testing.T) {
	if _, err := history(t).ViewAsOf("d1", -1); err == nil || err.Error() != "as-of time cannot be negative" {
		t.Fatalf("got %v", err)
	}
}

// -------------------------------------------- several event kinds coexist on one decision

func TestAShipmentAndItsDamageBothStand(t *testing.T) {
	ledger := NewOutcomeLedger()
	damage, err := NewOutcomeEvent(OutcomeEventSpec{EventID: "e2", DecisionID: "d1", EventType: Damage,
		Payload: map[string]interface{}{"reason_code": "crushed_corner", "severity": "minor"}, RecordedAt: 200})
	if err != nil {
		t.Fatal(err)
	}
	record(t, ledger, shipped(t, "e1", "d1", 100, "box-a", ""), damage)
	var kinds []string
	for _, event := range ledger.CurrentView("d1") {
		kinds = append(kinds, string(event.EventType()))
	}
	if !reflect.DeepEqual(kinds, []string{"actual_carton", "damage"}) {
		t.Fatalf("%v", kinds)
	}
}

// ---------------------------------------------- an event must name its decision

// The decision id is the only index the ledger has; an event without one could never be read
// back.
func TestAnEventWithoutADecisionIDIsRefused(t *testing.T) {
	_, err := NewOutcomeEvent(OutcomeEventSpec{EventID: "e1", EventType: ActualCarton,
		Payload: map[string]interface{}{"carton_id": "box-a", "catalog_version": 1}, RecordedAt: 100})
	if err == nil || !strings.Contains(err.Error(), "decision_id is required") {
		t.Fatalf("got %v", err)
	}
}

// ---------------------------------------------- the closed payload vocabulary

// A field the ledger does not know -- a free-text note that might hold a name -- is refused,
// never silently stored or dropped.
func TestAFieldOutsideTheVocabularyIsRefusedByName(t *testing.T) {
	_, err := NewOutcomeEvent(OutcomeEventSpec{EventID: "e1", DecisionID: "d1", EventType: Damage,
		Payload: map[string]interface{}{"reason_code": "crushed_corner", "note": "Ms Smith, 4 High St"}, RecordedAt: 100})
	var unsupported *UnsupportedOutcomeFieldError
	if !errors.As(err, &unsupported) ||
		err.Error() != "event type 'damage' does not support field(s) ['note']; allowed: ['reason_code', 'severity']" {
		t.Fatalf("got %v", err)
	}
	_, err = NewOutcomeEvent(OutcomeEventSpec{EventID: "e1", DecisionID: "d1", EventType: "weather", RecordedAt: 100})
	if !errors.As(err, &unsupported) || err.Error() != "unsupported event type 'weather'" {
		t.Fatalf("got %v", err)
	}
}

func TestAnEventGuardsItsOwnFields(t *testing.T) {
	for _, c := range []struct {
		spec    OutcomeEventSpec
		message string
	}{
		{OutcomeEventSpec{DecisionID: "d1", EventType: Return}, "event_id is required"},
		{OutcomeEventSpec{EventID: "e1", DecisionID: "d1", EventType: Return, RecordedAt: -1}, "recorded_at cannot be negative"},
	} {
		if _, err := NewOutcomeEvent(c.spec); err == nil || err.Error() != c.message {
			t.Errorf("got %v, want %q", err, c.message)
		}
	}
}

// An event keeps its own copy of its payload, so a recorded fact cannot change afterwards.
func TestARecordedFactCannotBeChangedFromOutside(t *testing.T) {
	payload := map[string]interface{}{"reason_code": "crushed_corner"}
	event, err := NewOutcomeEvent(OutcomeEventSpec{EventID: "e1", DecisionID: "d1", EventType: Return, Payload: payload, RecordedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	payload["reason_code"] = "changed"
	event.Payload()["reason_code"] = "changed"
	if event.Payload()["reason_code"] != "crushed_corner" {
		t.Fatal("the event changed")
	}
	if fields, known := AllowedFields(MeasuredDimensions); !known || !reflect.DeepEqual(fields, []string{"height_mm", "length_mm", "width_mm"}) {
		t.Fatalf("%v", fields)
	}
}

// D-6: identical content is compared after the integer admission commerce and
// revisions use.
func missing(quantity interface{}) (OutcomeEvent, error) {
	return NewOutcomeEvent(OutcomeEventSpec{EventID: "e1", DecisionID: "d1", EventType: ItemMissing,
		Payload: map[string]interface{}{"item_type": "cube", "quantity": quantity}, RecordedAt: 100})
}

func mustMissing(t *testing.T, quantity interface{}) OutcomeEvent {
	t.Helper()
	event, err := missing(quantity)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func TestAWholeNumberIsOneValueWhateverItsType(t *testing.T) {
	ledger := NewOutcomeLedger()
	first, err := ledger.Record(mustMissing(t, 5))
	if err != nil {
		t.Fatal(err)
	}
	for _, quantity := range []interface{}{int64(5), 5.0} {
		again, err := ledger.Record(mustMissing(t, quantity))
		if err != nil || !again.Equal(first) {
			t.Fatalf("%#v: %v", quantity, err)
		}
	}
	zero := NewOutcomeLedger()
	if _, err := zero.Record(mustMissing(t, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := zero.Record(mustMissing(t, math.Copysign(0, -1))); err != nil {
		t.Fatalf("negative zero: %v", err)
	}
	if _, err := ledger.Record(mustMissing(t, 5.5)); err == nil {
		t.Fatal("a different number was accepted under the same id")
	}
}

// A float past the range is admitted as given. This replaces
// TestAFloatPastTheExactRangeIsRefused, which pinned the refusal.
func TestAFloatPastTheExactRangeIsAdmittedAsGiven(t *testing.T) {
	for _, quantity := range []interface{}{float64(1 << 53), -float64(1 << 53), 1e300, 3628738960000000000.0} {
		if got := mustMissing(t, quantity).Payload()["quantity"]; got != quantity {
			t.Fatalf("%#v came back as %#v", quantity, got)
		}
	}
	if got := mustMissing(t, int64(1<<53-1)).Payload()["quantity"]; got != int64(1<<53-1) {
		t.Fatalf("edge: %#v", got)
	}
}

// oneBoxScore is the second component of the score a packer really emits for one box under a
// billed-weight objective, as the Python, PHP, JavaScript and Rust tests read it from
// the engine's own answer.
const oneBoxScore int64 = 3628738960000000000

func chosen(eventID string, score interface{}, supersedes string) (OutcomeEvent, error) {
	return NewOutcomeEvent(OutcomeEventSpec{EventID: eventID, DecisionID: "d1", EventType: AlternativeChosen,
		Payload: map[string]interface{}{"objective_score": score}, RecordedAt: 0, Supersedes: supersedes})
}

func mustChosen(t *testing.T, eventID string, score interface{}) OutcomeEvent {
	t.Helper()
	event, err := chosen(eventID, score, "")
	if err != nil {
		t.Fatalf("%v: %v", score, err)
	}
	return event
}

// An exact integer past the range is not ambiguous and replays as it was stored.
func TestAnExactIntegerPastTheRangeKeepsItsValue(t *testing.T) {
	for _, score := range []int64{1 << 53, -(1 << 53), 1<<53 + 1, -(1 << 53) - 1, oneBoxScore, oneBoxScore + 1, math.MaxInt64, math.MinInt64} {
		if got := mustChosen(t, "e1", score).Payload()["objective_score"]; got != score {
			t.Fatalf("%d came back as %#v", score, got)
		}
	}
	beyond := new(big.Int).Lsh(big.NewInt(1), 70)
	if got := mustChosen(t, "e1", beyond).Payload()["objective_score"]; got.(*big.Int).Cmp(beyond) != 0 {
		t.Fatalf("2^70 came back as %#v", got)
	}
	if got := mustChosen(t, "e1", new(big.Int).SetInt64(oneBoxScore)).Payload()["objective_score"]; got != oneBoxScore {
		t.Fatalf("one integer has one spelling: %#v", got)
	}
}

func TestAnEqualRepeatOfTheScoreIsIdempotentAndANeighbourIsDifferentContent(t *testing.T) {
	ledger := NewOutcomeLedger()
	record(t, ledger, mustChosen(t, "e1", oneBoxScore), mustChosen(t, "e1", int(oneBoxScore)))
	for _, other := range []int64{oneBoxScore + 1, oneBoxScore - 1, -oneBoxScore} {
		if _, err := ledger.Record(mustChosen(t, "e1", other)); err == nil {
			t.Fatalf("%d was accepted under the same id", other)
		}
	}
	if got := len(ledger.EventsForDecision("d1")); got != 1 {
		t.Fatalf("%d events", got)
	}
}

func TestAnIntegerAndTheEqualFloatAreOneContentAndANeighbourIsNot(t *testing.T) {
	pairs := [][2]interface{}{{oneBoxScore, 3628738960000000000.0}, {int64(1) << 60, float64(int64(1) << 60)},
		{int64(math.MinInt64), -9.223372036854775808e18}, {new(big.Int).Lsh(big.NewInt(1), 70), math.Pow(2, 70)}}
	for _, pair := range pairs {
		ledger := NewOutcomeLedger()
		record(t, ledger, mustChosen(t, "e1", pair[0]), mustChosen(t, "e1", pair[1]))
		reversed := NewOutcomeLedger()
		record(t, reversed, mustChosen(t, "e1", pair[1]), mustChosen(t, "e1", pair[0]))
	}
	score := NewOutcomeLedger()
	record(t, score, mustChosen(t, "e1", oneBoxScore))
	for _, neighbour := range []float64{3628738960000000512.0, 3628738959999999488.0} {
		if _, err := score.Record(mustChosen(t, "e1", neighbour)); err == nil {
			t.Fatalf("%v was accepted under the same id", neighbour)
		}
	}
	max := NewOutcomeLedger()
	record(t, max, mustChosen(t, "e1", int64(math.MaxInt64)))
	if _, err := max.Record(mustChosen(t, "e1", 9.223372036854775808e18)); err == nil {
		t.Fatal("2^63 was accepted beside MaxInt64")
	}
}

func TestARefusedEventLeavesTheLedgerUnchanged(t *testing.T) {
	ledger := NewOutcomeLedger()
	record(t, ledger, mustChosen(t, "e1", oneBoxScore))
	if _, err := chosen("", oneBoxScore, ""); err == nil {
		t.Fatal("an event without an id was admitted")
	}
	if _, err := ledger.Record(mustChosen(t, "e1", oneBoxScore+1)); err == nil {
		t.Fatal("a neighbour was recorded under the same id")
	}
	orphan, err := chosen("e3", oneBoxScore, "missing")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Record(orphan); err == nil {
		t.Fatal("an event superseding an unknown event was recorded")
	}
	if got := ids(ledger.EventsForDecision("d1")); !reflect.DeepEqual(got, []string{"e1"}) {
		t.Fatalf("%v", got)
	}
}

func TestEventsWithBigScoresReplayInRecordedOrder(t *testing.T) {
	ledger := NewOutcomeLedger()
	record(t, ledger, mustChosen(t, "e0", oneBoxScore), mustChosen(t, "e1", int64(5)), mustChosen(t, "e2", int64(1<<53+1)))
	if got := ids(ledger.EventsForDecision("d1")); !reflect.DeepEqual(got, []string{"e0", "e1", "e2"}) {
		t.Fatalf("%v", got)
	}
}

func scored(score interface{}) (OutcomeEvent, error) {
	return NewOutcomeEvent(OutcomeEventSpec{EventID: "e1", DecisionID: "d1", EventType: AlternativeChosen,
		Payload: map[string]interface{}{"objective_score": score}})
}

// A NaN equals nothing, so a redelivery of the event could never match the recorded one.
func TestANaNInAPayloadIsRefusedAtAnyDepth(t *testing.T) {
	for _, score := range []interface{}{math.NaN(), []interface{}{1, math.NaN()},
		map[string]interface{}{"a": []interface{}{float32(math.NaN())}}} {
		_, err := scored(score)
		if err == nil || err.Error() != "payload field 'objective_score' is not a number" {
			t.Errorf("%v: %v", score, err)
		}
	}
	if _, err := scored(math.Inf(1)); err != nil {
		t.Errorf("an infinity is a number: %v", err)
	}
}

func TestChangingANestedListAfterwardsChangesNothingRecorded(t *testing.T) {
	deep := map[string]interface{}{"deep": 2.0}
	score := []interface{}{1.0, deep}
	event, err := scored(score)
	if err != nil {
		t.Fatal(err)
	}
	score[0], deep["deep"] = 9, 9
	event.Payload()["objective_score"].([]interface{})[0] = 8
	want := []interface{}{int64(1), map[string]interface{}{"deep": int64(2)}}
	if got := event.Payload()["objective_score"]; !reflect.DeepEqual(got, want) {
		t.Errorf("recorded %#v", got)
	}
}
