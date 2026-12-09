package packer

import (
	"reflect"
	"testing"

	"github.com/packvium/packvium-go/domain"
)

func TestUnpackedItemsAreListedInRequestOrderThenByNumber(t *testing.T) {
	later, first := cube(t, "zeta", 10, 12), cube(t, "alpha", 10, 2)
	order := requestOrder([]*domain.Item{later, first})
	var unpacked []domain.UnpackedItem
	// The order a search might give up on them in: interleaved, numbers out of order.
	for _, instance := range []domain.ItemInstance{first.Instances()[1], later.Instances()[9], later.Instances()[1],
		first.Instances()[0], later.Instances()[10]} {
		unpacked = append(unpacked, domain.NewUnpackedItem(instance, "no_feasible_placement", nil))
	}
	var listed []string
	for _, entry := range inRequestOrder(unpacked, order) {
		listed = append(listed, entry.Instance.ID())
	}
	want := []string{"zeta#2", "zeta#10", "zeta#11", "alpha#1", "alpha#2"}
	if !reflect.DeepEqual(listed, want) {
		t.Errorf("listed %v, want %v", listed, want)
	}
	if unpacked[0].Instance.ID() != "alpha#2" {
		t.Error("the solver's own list was reordered in place")
	}
}
