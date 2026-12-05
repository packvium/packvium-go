// Package measure reads a length or a weight from its wire spellings: an integer, a decimal or
// fraction string, an integral float, or the {value, unit} object. It is shared by the request
// decoder and the plan revisions, so both read a measure exactly alike.
package measure

import (
	"errors"
	"fmt"
	"math"
	"math/big"

	"github.com/packvium/packvium-go/internal/jsonvalue"
	objectrefusal "github.com/packvium/packvium-go/internal/refusal"
	"github.com/packvium/packvium-go/units"
)

// quantity turns a JSON magnitude into a units.Quantity, keeping floats out of geometry.
func quantity(value interface{}, kind string) (units.Quantity, error) {
	switch typed := value.(type) {
	case int64:
		return units.IntQuantity(typed), nil
	case *big.Int:
		return units.BigQuantity(typed), nil
	case bool:
		// A boolean is a number to the reference's arithmetic, but never a measure anyone wrote.
		return units.Quantity{}, objectrefusal.New("wrong_type", "a boolean is not a measure")
	case string:
		return units.TextQuantity(typed), nil
	case float64:
		// A fraction in binary floating point is not the decimal the caller wrote; an integral
		// float is exact, and JavaScript cannot send anything else for 100.
		if typed != math.Trunc(typed) || math.IsInf(typed, 0) {
			return units.Quantity{}, objectrefusal.New("wrong_type", fmt.Sprintf("float %s input is intentionally rejected; use a decimal string", kind))
		}
		whole, _ := big.NewFloat(typed).Int(nil)
		return units.BigQuantity(whole), nil
	}
	return units.TextQuantity(jsonvalue.Text(value)), nil
}

// objectQuantity is the magnitude of the {value, unit} form, which the reference reads as the
// text of the value, so a float there is its shortest spelling rather than a refusal.
func objectQuantity(value interface{}, kind string) (units.Quantity, error) {
	if typed, ok := value.(float64); ok {
		return units.TextQuantity(jsonvalue.FloatRepr(typed)), nil
	}
	return quantity(value, kind)
}

// Reader reads one kind of measure from the wire, in every spelling a request may use.
type Reader struct {
	kind  string
	of    func(units.Quantity, string, units.Rounding) (*big.Int, error)
	parse func(units.Quantity, string, units.Rounding) (*big.Int, error)
}

// Lengths and Weights read the two kinds of measure.
var (
	Lengths = Reader{"length", units.LengthTicksOf, units.ParseLengthTicks}
	Weights = Reader{"weight", units.WeightTicksOf, units.ParseWeightTicks}
)

// Read is the reference's parse over a wire value, the {value, unit} object form included,
// with the tick count unbounded so a rule can hold it to its ceiling.
func (r Reader) Read(value interface{}, defaultUnit string) (*big.Int, error) {
	if typed, ok := value.(map[string]interface{}); ok {
		raw, present := typed["value"]
		if !present {
			return nil, errors.New("'value'")
		}
		magnitude, err := objectQuantity(raw, r.kind)
		if err != nil {
			return nil, err
		}
		unit := defaultUnit
		if given, ok := typed["unit"]; ok {
			unit = jsonvalue.Text(given)
		}
		return r.of(magnitude, unit, units.Nearest)
	}
	magnitude, err := quantity(value, r.kind)
	if err != nil {
		return nil, err
	}
	return r.parse(magnitude, defaultUnit, units.Nearest)
}

// Native is Read as the int64 tick count a Length or a Weight holds.
func (r Reader) Native(value interface{}, defaultUnit string) (int64, error) {
	ticks, err := r.Read(value, defaultUnit)
	if err != nil {
		return 0, err
	}
	if !ticks.IsInt64() {
		return 0, fmt.Errorf("%s exceeds the 64-bit tick range", r.kind)
	}
	return ticks.Int64(), nil
}
