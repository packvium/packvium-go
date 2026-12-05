package nested_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/jsonvalue"
	"github.com/packvium/packvium-go/nested"
	"github.com/packvium/packvium-go/result"
	"github.com/packvium/packvium-go/serialization"
)

// sceneRef is the milestone this tree implements; PACKVIUM_CONFORMANCE_REF replays another.
func sceneRef() string {
	if ref := os.Getenv("PACKVIUM_CONFORMANCE_REF"); ref != "" {
		return ref
	}
	return "v1.10.0"
}

type beamCase struct {
	Name   string `json:"name"`
	Width  int    `json:"level_beam_width"`
	Levels []struct {
		Name    string          `json:"name"`
		Request json.RawMessage `json:"request"`
	} `json:"levels"`
	Expected []levelProjection `json:"expected"`
}

// levelProjection is what the beam decides about a level, the scene's multiset view: sorted
// containers and placements, instance numbers dropped.
type levelProjection struct {
	Name       string                `json:"name"`
	Complete   bool                  `json:"complete"`
	Score      []int64               `json:"score"`
	Containers []containerProjection `json:"containers"`
	Unpacked   []string              `json:"unpacked"`
}

type containerProjection struct {
	ContainerType string          `json:"container_type"`
	Placements    [][]interface{} `json:"placements"`
}

// TestTheBeamAnswersTheSharedScene packs every case of the tag's nested-beam scene and holds
// each returned level to the reference's projection. The fixed_cases are full-request levels
// with locks, which a nested Level, like the reference's, cannot carry; they are not run.
func TestTheBeamAnswersTheSharedScene(t *testing.T) {
	content, err := exec.Command("git", "show", sceneRef()+":conformance/scene/nested-beam.json").Output()
	if err != nil {
		t.Skipf("nested-beam scene unavailable at %s: %v", sceneRef(), err)
	}
	var scene struct {
		Cases []beamCase `json:"cases"`
	}
	if err := json.Unmarshal(content, &scene); err != nil {
		t.Fatal(err)
	}
	for _, testCase := range scene.Cases {
		var items []*domain.Item
		levels := make([]nested.Level, len(testCase.Levels))
		for index, level := range testCase.Levels {
			decoded := decodeLevel(t, testCase.Name, level.Request)
			if index == 0 {
				items = decoded.Items
			}
			levels[index] = nested.Level{Name: level.Name, Containers: decoded.Containers, Config: decoded.Config}
		}
		outcome, err := nested.PackWithBeam(items, levels, testCase.Width)
		if err != nil {
			t.Fatalf("%s: %v", testCase.Name, err)
		}
		got := make([]levelProjection, len(outcome.Levels))
		for index, packed := range outcome.Levels {
			got[index] = project(testCase.Levels[index].Name, packed)
		}
		want := normalised(t, testCase.Expected)
		if !reflect.DeepEqual(normalised(t, got), want) {
			t.Errorf("%s:\n got %+v\nwant %+v", testCase.Name, got, testCase.Expected)
		}
	}
	if len(scene.Cases) == 0 {
		t.Fatal("the scene has no cases")
	}
	t.Logf("nested beam (%s): %d cases answered as the reference answers them", sceneRef(), len(scene.Cases))
}

func TestABeamNarrowerThanOneIsRefused(t *testing.T) {
	if _, err := nested.PackWithBeam(nil, nil, 0); err != nested.ErrBeamWidth {
		t.Fatalf("got %v", err)
	}
}

func decodeLevel(t *testing.T, name string, raw json.RawMessage) *serialization.DecodedRequest {
	t.Helper()
	request, err := jsonvalue.DecodeBytes(raw)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	decoded, err := serialization.Decode(request)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return decoded
}

// kind is a handed-up item's container type: its id is the packed container's, "quad#2", and
// the instance number is not part of the contract.
func kind(itemType string) string { return strings.SplitN(itemType, "#", 2)[0] }

func project(name string, packed *result.PackingResult) levelProjection {
	containers := make([]containerProjection, len(packed.Containers))
	for index, container := range packed.Containers {
		placements := make([][]interface{}, len(container.Placements()))
		for at, placement := range container.Placements() {
			position := placement.Position()
			placements[at] = []interface{}{kind(placement.Instance().Item().ID()), position.X(), position.Y(), position.Z(),
				string(placement.Rotation())}
		}
		containers[index] = containerProjection{container.Container().ID(), placements}
	}
	unpacked := make([]string, len(packed.Unpacked))
	for index, item := range packed.Unpacked {
		unpacked[index] = kind(item.Instance.Item().ID())
	}
	return levelProjection{name, packed.Complete(), packed.Score, containers, unpacked}
}

// normalised is a projection as sorted JSON text, so the comparison is the multiset one and
// numbers read alike whichever side they came from.
func normalised(t *testing.T, levels []levelProjection) string {
	t.Helper()
	for index := range levels {
		level := &levels[index]
		sort.Strings(level.Unpacked)
		for at := range level.Containers {
			placements := level.Containers[at].Placements
			sort.Slice(placements, func(i, j int) bool { return spelled(t, placements[i]) < spelled(t, placements[j]) })
		}
		sort.Slice(level.Containers, func(i, j int) bool {
			return spelled(t, level.Containers[i]) < spelled(t, level.Containers[j])
		})
	}
	return spelled(t, levels)
}

func spelled(t *testing.T, value interface{}) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var decoded interface{}
	if err := json.Unmarshal(text, &decoded); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	return string(canonical)
}
