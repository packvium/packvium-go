package serialization

import (
	"testing"

	"github.com/packvium/packvium-go/internal/jsonvalue"
)

// DecodeItems reads item types without the request rules, so a malformed hull_vertices must
// be refused there rather than crash the reader: a list that is an object, a scalar, a
// vertex that is not an object, and a vertex missing a coordinate. A well-formed hull is
// read, so the refusals are the shapes' own.
func TestDecodeItemsRefusesMalformedHullVertices(t *testing.T) {
	decode := func(vertices string) error {
		request, err := jsonvalue.DecodeBytes([]byte(`{"items": [{"id": "a", "dimensions": {"length": "10",
			"width": "10", "height": "10"}, "shape_type": "convex_hull", "hull_vertices": ` + vertices + `}]}`))
		if err != nil {
			t.Fatal(err)
		}
		_, err = DecodeItems(request)
		return err
	}
	tetrahedron := `[{"x": "0", "y": "0", "z": "0"}, {"x": "10", "y": "0", "z": "0"}, {"x": "0", "y": "10", "z": "0"},
		{"x": "0", "y": "0", "z": "10"}]`
	if err := decode(tetrahedron); err != nil {
		t.Fatalf("a well-formed hull: %v", err)
	}
	for _, vertices := range []string{`{"0": {"x": "0", "y": "0", "z": "0"}}`, `5`, `"x"`, `[1, 2, 3, 4]`,
		`[[0, 0, 0]]`, `[{"x": "0", "y": "0"}]`, `[null]`} {
		if decode(vertices) == nil {
			t.Errorf("hull_vertices %s: accepted", vertices)
		}
	}
}
