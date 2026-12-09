package algorithm

import (
	"encoding/json"
	"math/big"
	"os"
	"os/exec"
	"reflect"
	"testing"
)

type sceneCase struct {
	Fixture   string `json:"fixture"`
	Name      string `json:"name"`
	Bounds    []int64
	Instances []struct {
		Shrinks bool   `json:"shrinks"`
		Volume  string `json:"volume"`
		Weight  int64  `json:"weight"`
		Value   int64  `json:"value"`
	} `json:"instances"`
	// Objectives is each covered objective's bound, null where it is withheld; absent before
	// the v2 scene.
	Objectives map[string][]int64 `json:"objectives"`
	Containers []struct {
		BaseArea  int64  `json:"base_area"`
		CostMinor int64  `json:"cost_minor"`
		Height    int64  `json:"height"`
		Inner     string `json:"inner"`
		MaxItems  *int64 `json:"max_items"`
		Payload   *int64 `json:"payload"`
		Quantity  *int64 `json:"quantity"`
		Usable    string `json:"usable"`
		// Tare, Dimensional and Brackets are what a billed case's container bills.
		Tare        int64                `json:"tare"`
		Dimensional string               `json:"dimensional"`
		Brackets    [][2]json.RawMessage `json:"brackets"`
	} `json:"containers"`
	// Objective and Vector are a billed case's objective and the bound it states, null where
	// none is stated.
	Objective string  `json:"objective"`
	Vector    []int64 `json:"vector"`
}

func bigOf(t *testing.T, text string) *big.Int {
	value, ok := new(big.Int).SetString(text, 10)
	if !ok {
		t.Fatalf("not an integer: %s", text)
	}
	return value
}

// sceneRef is the milestone this tree implements; PACKVIUM_CONFORMANCE_REF replays another
// tag, as it does for the conformance corpus.
func sceneRef() string {
	if ref := os.Getenv("PACKVIUM_CONFORMANCE_REF"); ref != "" {
		return ref
	}
	return "v1.12.0"
}

// TestMatchesTheSharedBoundCorpus recomputes the vectors the reference wrote at the tag. It
// skips when the corpus cannot be read from git.
func TestMatchesTheSharedBoundCorpus(t *testing.T) {
	content, err := exec.Command("git", "show", sceneRef()+":conformance/scene/objective-bounds.json").Output()
	if err != nil {
		t.Skipf("objective-bounds scene unavailable: %v", err)
	}
	var document struct {
		Cases  []sceneCase `json:"cases"`
		Edges  []sceneCase `json:"edges"`
		Billed []sceneCase `json:"billed"`
	}
	if err := json.Unmarshal(content, &document); err != nil {
		t.Fatal(err)
	}
	objectiveVectors := 0
	for _, scene := range document.Cases {
		instances, containers := normalisedScene(t, scene)
		if got := BoundsFromNormalised(instances, containers); !reflect.DeepEqual(got, scene.Bounds) {
			t.Errorf("%s: %v, want %v", scene.Fixture, got, scene.Bounds)
		}
		objectiveVectors += checkObjectives(t, scene.Fixture, scene, containers)
	}
	// Every edge of the one refusal predicate, with the types in both orders: the order they
	// are listed in must never decide whether a request is answered.
	for _, edge := range document.Edges {
		instances, containers := normalisedScene(t, edge)
		for _, listed := range [][]NormalisedContainer{containers, reversed(containers)} {
			got, refused := boundsOrRefusal(instances, listed)
			switch {
			case edge.Bounds == nil && !refused:
				t.Errorf("%s: answered %v, must be refused", edge.Name, got)
			case edge.Bounds != nil && !reflect.DeepEqual(got, edge.Bounds):
				t.Errorf("%s: %v (refused %v), want %v", edge.Name, got, refused, edge.Bounds)
			}
		}
		objectiveVectors += checkObjectives(t, edge.Name, edge, containers)
	}
	for _, scene := range document.Billed {
		objectiveVectors += checkBilled(t, scene)
	}
	if document.Edges != nil && len(document.Edges) < 10 {
		t.Fatalf("the scene carries %d edges, too few to hold the predicate", len(document.Edges))
	}
	if len(document.Cases) == 0 {
		t.Fatal("no cases")
	}
	t.Logf("objective-bound scene (%s): %d cases recomputed, %d predicate edges, %d billed cases, %d objective vectors",
		sceneRef(), len(document.Cases), len(document.Edges), len(document.Billed), objectiveVectors)
}

// checkBilled holds a billed case's bound, read back with the case's own billing records, to
// the vector the scene states, nil where none is stated.
func checkBilled(t *testing.T, scene sceneCase) int {
	t.Helper()
	instances, containers := normalisedScene(t, scene)
	if got := BoundsFromNormalised(instances, containers); !reflect.DeepEqual(got, scene.Bounds) {
		t.Errorf("%s: %v, want %v", scene.Fixture, got, scene.Bounds)
	}
	valued := make([]ValuedInstance, len(instances))
	for index, instance := range instances {
		valued[index] = ValuedInstance{instance, scene.Instances[index].Value}
	}
	billings := make([]Billing, len(scene.Containers))
	for index, container := range scene.Containers {
		billings[index] = Billing{Tare: container.Tare, Dimensional: bigOf(t, container.Dimensional)}
		for _, bracket := range container.Brackets {
			var bound string
			var charge *int64
			if err := json.Unmarshal(bracket[0], &bound); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(bracket[1], &charge); err != nil {
				t.Fatal(err)
			}
			entry := BilledBracket{Bound: bigOf(t, bound), Charge: charge}
			billings[index].Brackets = append(billings[index].Brackets, entry)
		}
	}
	got := billedBoundFrom(valued, containers, floorsOf(containers), scene.Objective, billings)
	if !reflect.DeepEqual(got, scene.Vector) {
		t.Errorf("%s: %s %v, want %v", scene.Fixture, scene.Objective, got, scene.Vector)
	}
	return 1
}

// checkObjectives holds each covered objective's bound to the scene's, and returns how many
// it checked.
func checkObjectives(t *testing.T, name string, scene sceneCase, containers []NormalisedContainer) int {
	t.Helper()
	instances := make([]ValuedInstance, len(scene.Instances))
	for index, instance := range scene.Instances {
		instances[index] = ValuedInstance{NormalisedInstance{bigOf(t, instance.Volume), instance.Weight, instance.Shrinks},
			instance.Value}
	}
	for objective, want := range scene.Objectives {
		if got := ObjectiveBoundFromNormalised(instances, containers, objective); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %s %v, want %v", name, objective, got, want)
		}
	}
	return len(scene.Objectives)
}

func normalisedScene(t *testing.T, scene sceneCase) ([]NormalisedInstance, []NormalisedContainer) {
	instances := make([]NormalisedInstance, len(scene.Instances))
	for index, instance := range scene.Instances {
		instances[index] = NormalisedInstance{bigOf(t, instance.Volume), instance.Weight, instance.Shrinks}
	}
	containers := make([]NormalisedContainer, len(scene.Containers))
	for index, container := range scene.Containers {
		containers[index] = NormalisedContainer{bigOf(t, container.Usable), bigOf(t, container.Inner),
			container.BaseArea, container.Height, container.Payload, container.MaxItems, container.Quantity,
			container.CostMinor}
	}
	return instances, containers
}

func reversed(containers []NormalisedContainer) []NormalisedContainer {
	out := make([]NormalisedContainer, len(containers))
	for index, container := range containers {
		out[len(containers)-1-index] = container
	}
	return out
}

func boundsOrRefusal(instances []NormalisedInstance, containers []NormalisedContainer) (bounds []int64, refused bool) {
	var err error
	func() {
		defer RecoverRefusal(&err)
		bounds = BoundsFromNormalised(instances, containers)
	}()
	if _, ok := err.(*BoundOverflowError); ok {
		return nil, true
	}
	return bounds, false
}
