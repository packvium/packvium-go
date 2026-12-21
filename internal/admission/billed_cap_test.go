package admission

import (
	"math/big"
	"testing"
)

// A limit on the containers caps the boxes the billed weight ceiling charges.
func TestTheBilledWeightChargesOnlyAsManyBoxesAsTheLimitOpens(t *testing.T) {
	const millimetre = int64(16000)
	cube := func(count *int64, sideMM int64) ContainerBilled {
		side := sideMM * millimetre
		return ContainerBilled{Quantity: count, Inner: [3]int64{side, side, side}}
	}
	termsWith := func(limit *int64) BillingTerms {
		return BillingTerms{Divisor: 1, LengthUnit: "mm", WeightUnit: "lb", MaxContainers: limit}
	}
	one, two, three, five := int64(1), int64(2), int64(3), int64(5)
	stock := []ContainerBilled{cube(&three, 1000)}
	for _, limit := range []*int64{&one, &two} {
		if err := TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(limit), stock); err != nil {
			t.Errorf("a limit of %d refused: %v", *limit, err)
		}
	}
	for name, limit := range map[string]*int64{"equal": &three, "above the stock": &five, "none": nil} {
		if refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(limit), stock)).Field != "/containers" {
			t.Errorf("%s: wrong field", name)
		}
	}
	unlimited := []ContainerBilled{cube(nil, 1000)}
	if err := TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(&one), unlimited); err != nil {
		t.Errorf("unlimited stock under a limit of one refused: %v", err)
	}
	refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(&three), unlimited))
	refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(nil), unlimited))
	// The dearest types are charged first, whatever the catalogue order.
	for _, order := range [][]ContainerBilled{{cube(&one, 1300), cube(&three, 1000)}, {cube(&three, 1000), cube(&one, 1300)}} {
		if err := TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(&one), order); err != nil {
			t.Errorf("one dearest box refused: %v", err)
		}
		refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(&two), order))
	}
	refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(&one), []ContainerBilled{cube(&three, 1000), cube(&one, 2000)}))
	refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), termsWith(&one), []ContainerBilled{cube(&three, 2000)}))
}

func TestTheBilledWeightTotalStopsExactlyAtTheCeiling(t *testing.T) {
	one, two := int64(1), int64(2)
	terms := func(limit *int64) BillingTerms {
		return BillingTerms{Divisor: 1, LengthUnit: "mm", WeightUnit: "lb", MaxContainers: limit}
	}
	tare := func(ticks int64) []ContainerBilled { return []ContainerBilled{{Tare: ticks}} }
	maximum := int64(1<<63 - 1)
	if err := TotalBilledWeight(big.NewInt(3), new(big.Int), terms(&one), tare(maximum)); err != nil {
		t.Errorf("the ceiling itself refused: %v", err)
	}
	refusalOf(t, TotalBilledWeight(big.NewInt(3), big.NewInt(1), terms(&one), tare(maximum)))
	if err := TotalBilledWeight(big.NewInt(3), new(big.Int), terms(&two), tare(maximum/2)); err != nil {
		t.Errorf("two halves refused: %v", err)
	}
	refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), terms(&two), tare(maximum/2+1)))
	refusalOf(t, TotalBilledWeight(big.NewInt(3), new(big.Int), terms(nil), tare(maximum/2+1)))
}
