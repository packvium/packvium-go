package serialization

import (
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/packvium/packvium-go/domain"
	"github.com/packvium/packvium-go/internal/jsonvalue"
)

const longIntegerRequest = `{"items":[{"id":"cube","quantity":%s,"weight":"1000","dimensions":{"length":"100",` +
	`"width":"100","height":"100"}}],"containers":[{"id":"box","quantity":2,"inner_dimensions":` +
	`{"length":"200","width":"100","height":"200"}}],"configuration":{"solver_profile":"fast"}}`

// TestAnIntegerLongerThanPythonHoldsIsReadAsTheFirstNumberPastThatLength: past
// Python's int() limit a literal is not converted, and stays past every bound.
func TestAnIntegerLongerThanPythonHoldsIsReadAsTheFirstNumberPastThatLength(t *testing.T) {
	exact := "1" + strings.Repeat("0", jsonvalue.LongestExactInteger-1)
	longer := "1" + strings.Repeat("0", 5000)
	decoded, err := jsonvalue.DecodeBytes([]byte("[" + exact + "," + longer + ",-" + longer + "]"))
	if err != nil {
		t.Fatal(err)
	}
	past := new(big.Int).Exp(big.NewInt(10), big.NewInt(jsonvalue.LongestExactInteger), nil)
	want, _ := new(big.Int).SetString(exact, 10)
	values := decoded.([]interface{})
	for index, expected := range []*big.Int{want, past, new(big.Int).Neg(past)} {
		if values[index].(*big.Int).Cmp(expected) != 0 {
			t.Errorf("value %d is not the expected integer", index)
		}
	}
}

func TestAMegabyteIntegerIsRefusedByItsSignInLinearTime(t *testing.T) {
	digits := "1" + strings.Repeat("0", 1<<20-1)
	for sign, reason := range map[string]string{"": "above_maximum", "-": "below_minimum"} {
		started := time.Now()
		request, err := jsonvalue.DecodeBytes([]byte(strings.Replace(longIntegerRequest, "%s", sign+digits, 1)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = Pack(request)
		refusal, ok := err.(*domain.InvalidRequestError)
		if !ok || refusal.Reason != reason || refusal.Field != "/items/0/quantity" {
			t.Errorf("%q: %#v", sign, err)
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			t.Errorf("%q: 1 MB took %v", sign, elapsed)
		}
	}
}
