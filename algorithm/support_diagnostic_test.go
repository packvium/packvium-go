package algorithm

import (
	"testing"

	"github.com/packvium/packvium-go/constraint"
	"github.com/packvium/packvium-go/domain"
)

// readsTheInstance stands for a caller's own constraint, which may judge each instance apart.
type readsTheInstance struct{}

func (readsTheInstance) Evaluate(constraint.Context) constraint.Result { return constraint.Result{} }

func twoCubes(t *testing.T) []domain.ItemInstance {
	t.Helper()
	spec := domain.NewItemSpec("cube", domain.MustDimensions(10, 10, 10))
	spec.Quantity = 2
	item, err := domain.NewItem(spec)
	if err != nil {
		t.Fatal(err)
	}
	return item.Instances()
}

func TestTheSupportVerdictIsSharedByEveryInstanceOfAType(t *testing.T) {
	cubes := twoCubes(t)
	diagnostic := newSupportDiagnostic(nil)
	diagnostic.verdicts["cube"] = true
	reasons := &unpackedReasons{}
	for _, cube := range cubes {
		if !reasons.supportIsTheBlocker(cube, diagnostic, nil) {
			t.Fatalf("%s did not reuse its type's verdict", cube.ID())
		}
	}
}

func TestACustomConstraintAsksEachInstance(t *testing.T) {
	cubes := twoCubes(t)
	diagnostic := newSupportDiagnostic(nil)
	diagnostic.verdicts["cube"] = true
	diagnostic.verdicts[cubes[0].ID()] = true
	diagnostic.verdicts[cubes[1].ID()] = false
	reasons := &unpackedReasons{customConstraints: []constraint.PlacementConstraint{readsTheInstance{}}}
	if !reasons.supportIsTheBlocker(cubes[0], diagnostic, nil) {
		t.Fatalf("%s lost its own verdict", cubes[0].ID())
	}
	if reasons.supportIsTheBlocker(cubes[1], diagnostic, nil) {
		t.Fatalf("%s read its type's verdict, not its own", cubes[1].ID())
	}
}

func TestTheDiagnosticDeadlineNeverExpires(t *testing.T) {
	if newSupportDiagnostic(nil).budget.Expired() {
		t.Fatal("the frozen-clock deadline expired")
	}
}
