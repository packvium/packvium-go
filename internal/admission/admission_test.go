package admission

import (
	"math"
	"math/big"
	"testing"

	"github.com/packvium/packvium-go/domain"
)

func refusalOf(t *testing.T, err error) *domain.InvalidRequestError {
	t.Helper()
	refusal, ok := err.(*domain.InvalidRequestError)
	if !ok {
		t.Fatalf("want an *InvalidRequestError, got %v", err)
	}
	return refusal
}

func TestEachCeilingAdmitsItselfAndRefusesOneMore(t *testing.T) {
	one := big.NewInt(1)
	maxLength, maxWeight := int64(1)<<53-1, int64(math.MaxInt64)
	if err := Length(big.NewInt(maxLength), "/l"); err != nil {
		t.Errorf("2^53 - 1 ticks refused: %v", err)
	}
	if refusal := refusalOf(t, Length(new(big.Int).Add(big.NewInt(maxLength), one), "/l")); refusal.Field != "/l" ||
		refusal.Detail != "must be at most 9007199254740991 ticks" {
		t.Errorf("2^53 ticks: %+v", refusal)
	}
	if err := Weight(big.NewInt(maxWeight), "/w"); err != nil {
		t.Errorf("2^63 - 1 ticks refused: %v", err)
	}
	refusalOf(t, Weight(new(big.Int).Add(big.NewInt(maxWeight), one), "/w"))
	if err := TotalWeight(big.NewInt(maxWeight-5), big.NewInt(5)); err != nil {
		t.Errorf("a total of 2^63 - 1 ticks refused: %v", err)
	}
	if refusal := refusalOf(t, TotalWeight(big.NewInt(maxWeight-5), big.NewInt(6))); refusal.Field != "/items" {
		t.Errorf("a total past 2^63 - 1: %+v", refusal)
	}
}

func TestABoxIsHeldSideBySideThenByWhatItEncloses(t *testing.T) {
	if err := Box([3]int64{10_000_000_000, 10_000_000_000, 10_000_000_000}, "/b"); err != nil {
		t.Errorf("10^30 cubic ticks refused: %v", err)
	}
	if refusal := refusalOf(t, Box([3]int64{10_000_000_000, 10_000_000_000, 10_000_000_001}, "/b")); refusal.Field != "/b" ||
		refusal.Detail != "must enclose at most 10^30 cubic ticks" {
		t.Errorf("past 10^30 cubic ticks: %+v", refusal)
	}
	if refusal := refusalOf(t, Box([3]int64{1, 1 << 53, 1}, "/b")); refusal.Field != "/b/width" {
		t.Errorf("a side past 2^53 - 1: %+v", refusal)
	}
}
