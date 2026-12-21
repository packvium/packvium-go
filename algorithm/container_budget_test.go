package algorithm

import (
	"fmt"
	"math"
	"testing"

	"github.com/packvium/packvium-go/config"
	"github.com/packvium/packvium-go/domain"
)

// The container budget summed over every type's quantity never wraps.

const quantityCeiling = int64(1)<<53 - 1

func typesAtTheCeiling(t *testing.T, count int) []*domain.Container {
	t.Helper()
	containers := make([]*domain.Container, 0, count)
	for index := 0; index < count; index++ {
		quantity := quantityCeiling
		container, err := domain.NewContainer(domain.ContainerSpec{ID: fmt.Sprintf("box-%d", index),
			InnerDimensions: domain.MustDimensions(mm(10), mm(10), mm(10)), Quantity: &quantity})
		if err != nil {
			t.Fatal(err)
		}
		containers = append(containers, container)
	}
	return containers
}

func budgetOf(t *testing.T, containers []*domain.Container) int64 {
	t.Helper()
	cfg, err := config.New(config.Default(config.Fast))
	if err != nil {
		t.Fatal(err)
	}
	return maximumContainers(containers, nil, cfg)
}

func TestTheContainerBudgetIsExactBelowTheEdge(t *testing.T) {
	if got, want := budgetOf(t, typesAtTheCeiling(t, 1024)), 1024*quantityCeiling; got != want {
		t.Fatalf("budget %d, want %d", got, want)
	}
}

func TestTheContainerBudgetSaturatesPastTheEdge(t *testing.T) {
	// 1,025 * (2^53 - 1) is past 2^63 - 1; unchecked, it wrapped to a negative budget.
	if got := budgetOf(t, typesAtTheCeiling(t, 1025)); got != math.MaxInt64 {
		t.Fatalf("budget %d, want %d", got, int64(math.MaxInt64))
	}
}

func TestSaturatingAddHoldsAtTheEdge(t *testing.T) {
	for _, tc := range []struct{ a, b, want int64 }{
		{math.MaxInt64 - 1, 1, math.MaxInt64},
		{math.MaxInt64 - 1, 2, math.MaxInt64},
		{math.MaxInt64, math.MaxInt64, math.MaxInt64},
		{math.MaxInt64 - 2, 1, math.MaxInt64 - 1},
	} {
		if got := saturatingAdd(tc.a, tc.b); got != tc.want {
			t.Fatalf("saturatingAdd(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
