package serialization

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/packvium/packvium-go/internal/jsonvalue"
	objectrefusal "github.com/packvium/packvium-go/internal/refusal"
	"github.com/packvium/packvium-go/units"
)

// The reference reads request values with its own built-in conversions (str, int, float,
// bool); these helpers reproduce them over decoded JSON values.

type object map[string]interface{}

func asObject(value interface{}, scope string) (object, error) {
	if value == nil {
		return object{}, nil
	}
	typed, ok := value.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("%s must be an object", scope)
	}
	return object(typed), nil
}

func asList(value interface{}, scope string) ([]interface{}, error) {
	if value == nil {
		return nil, nil
	}
	typed, ok := value.([]interface{})
	if !ok {
		return nil, fmt.Errorf("%s must be an array", scope)
	}
	return typed, nil
}

// get treats an explicit null as absent, so a defaulted field reads the same whether it is
// omitted or null.
func (o object) get(key string) (interface{}, bool) {
	value, ok := o[key]
	return value, ok && value != nil
}

// toText is the reference's str() of a JSON scalar.
func toText(value interface{}) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(typed, 10)
	case *big.Int:
		return typed.String()
	case float64:
		return jsonvalue.FloatRepr(typed)
	case nil:
		return "None"
	}
	encoded, _ := jsonvalue.Canonical(value)
	return encoded
}

func (o object) text(key, fallback string) string {
	if value, ok := o.get(key); ok {
		return toText(value)
	}
	return fallback
}

// toInt is the reference's int(): integers as they are, floats truncated, numeric text
// parsed. Integers past int64 are refused, the same range PHP holds.
func toInt(value interface{}, name string) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case bool:
		if typed {
			return 1, nil
		}
		return 0, nil
	case *big.Int:
		return 0, fmt.Errorf("%s exceeds the 64-bit integer range", name)
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0, fmt.Errorf("cannot convert float %s to integer", jsonvalue.FloatRepr(typed))
		}
		truncated := math.Trunc(typed)
		if truncated >= 9.223372036854775807e18 || truncated < -9.223372036854775808e18 {
			return 0, fmt.Errorf("%s exceeds the 64-bit integer range", name)
		}
		return int64(truncated), nil
	case string:
		parsed, err := strconv.ParseInt(strings.ReplaceAll(strings.TrimSpace(typed), "_", ""), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid literal for int() with base 10: '%s'", typed)
		}
		return parsed, nil
	case []interface{}, map[string]interface{}:
		return 0, fmt.Errorf("int() argument must be a string, a bytes-like object or a real number, not '%s'",
			pythonType(value))
	}
	return 0, fmt.Errorf("%s must be an integer", name)
}

// pythonType is the reference's type name of a decoded JSON value.
func pythonType(value interface{}) string {
	switch value.(type) {
	case []interface{}:
		return "list"
	case map[string]interface{}:
		return "dict"
	case string:
		return "str"
	case bool:
		return "bool"
	case float64:
		return "float"
	case int64, *big.Int:
		return "int"
	}
	return "NoneType"
}

func (o object) integer(key string, fallback int64) (int64, error) {
	if value, ok := o.get(key); ok {
		return toInt(value, key)
	}
	return fallback, nil
}

func (o object) optionalInteger(key string) (*int64, error) {
	value, ok := o.get(key)
	if !ok {
		return nil, nil
	}
	parsed, err := toInt(value, key)
	return &parsed, err
}

// toFloat is the reference's float().
func toFloat(value interface{}, name string) (float64, error) {
	switch typed := value.(type) {
	case float64:
		return typed, nil
	case int64:
		return float64(typed), nil
	case *big.Int:
		converted, _ := new(big.Float).SetInt(typed).Float64()
		return converted, nil
	case bool:
		if typed {
			return 1, nil
		}
		return 0, nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, fmt.Errorf("could not convert string to float: '%s'", typed)
		}
		return parsed, nil
	}
	return 0, fmt.Errorf("%s must be a number", name)
}

func (o object) number(key string, fallback float64) (float64, error) {
	if value, ok := o.get(key); ok {
		return toFloat(value, key)
	}
	return fallback, nil
}

// truthy is the reference's bool().
func truthy(value interface{}) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case int64:
		return typed != 0
	case *big.Int:
		return typed.Sign() != 0
	case float64:
		return typed != 0
	case string:
		return typed != ""
	case []interface{}:
		return len(typed) > 0
	case map[string]interface{}:
		return len(typed) > 0
	}
	return true
}

func (o object) boolean(key string, fallback bool) bool {
	if value, ok := o.get(key); ok {
		return truthy(value)
	}
	return fallback
}

func (o object) strings(key string) ([]string, error) {
	value, _ := o.get(key)
	list, err := asList(value, key)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(list))
	for index, element := range list {
		texts[index] = toText(element)
	}
	return texts, nil
}

// iterated is the reference's tuple() of a value: a list's elements, a string's characters,
// an object's keys (in code point order: a decoded Go map has lost the order they were
// written in), and a refusal for a number or a boolean. Each element is spelled as str().
func (o object) iterated(key string) ([]string, error) {
	value, _ := o.get(key)
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []interface{}:
		return o.strings(key)
	case string:
		characters := make([]string, 0, len(typed))
		for _, character := range typed {
			characters = append(characters, string(character))
		}
		return characters, nil
	case map[string]interface{}:
		keys := make([]string, 0, len(typed))
		for name := range typed {
			keys = append(keys, name)
		}
		sort.Strings(keys)
		return keys, nil
	}
	return nil, fmt.Errorf("'%s' object is not iterable", pythonType(value))
}

// tagSet is the reference's frozenset() of a list: a list or an object among the members has
// no hash there, so it is refused rather than spelled as text.
func (o object) tagSet(key string) ([]string, error) {
	value, _ := o.get(key)
	list, err := asList(value, key)
	if err != nil {
		return nil, err
	}
	for _, element := range list {
		switch element.(type) {
		case []interface{}:
			return nil, errors.New("unhashable type: 'list'")
		case map[string]interface{}:
			return nil, errors.New("unhashable type: 'dict'")
		}
	}
	return o.strings(key)
}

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
	return units.TextQuantity(toText(value)), nil
}

// objectQuantity is the magnitude of the {value, unit} form, which the reference reads as the
// text of the value, so a float there is its shortest spelling rather than a refusal.
func objectQuantity(value interface{}, kind string) (units.Quantity, error) {
	if typed, ok := value.(float64); ok {
		return units.TextQuantity(jsonvalue.FloatRepr(typed)), nil
	}
	return quantity(value, kind)
}

// tickReader reads one kind of measure from the wire, in every spelling a request may use.
type tickReader struct {
	kind  string
	of    func(units.Quantity, string, units.Rounding) (*big.Int, error)
	parse func(units.Quantity, string, units.Rounding) (*big.Int, error)
}

var (
	lengthTicks = tickReader{"length", units.LengthTicksOf, units.ParseLengthTicks}
	weightTicks = tickReader{"weight", units.WeightTicksOf, units.ParseWeightTicks}
)

// read is the reference's parse over a wire value, the {value, unit} object form included,
// with the tick count unbounded so a rule can hold it to its ceiling.
func (r tickReader) read(value interface{}, defaultUnit string) (*big.Int, error) {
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
			unit = toText(given)
		}
		return r.of(magnitude, unit, units.Nearest)
	}
	magnitude, err := quantity(value, r.kind)
	if err != nil {
		return nil, err
	}
	return r.parse(magnitude, defaultUnit, units.Nearest)
}

// native is read as the int64 tick count a Length or a Weight holds.
func (r tickReader) native(value interface{}, defaultUnit string) (int64, error) {
	ticks, err := r.read(value, defaultUnit)
	if err != nil {
		return 0, err
	}
	if !ticks.IsInt64() {
		return 0, fmt.Errorf("%s exceeds the 64-bit tick range", r.kind)
	}
	return ticks.Int64(), nil
}

// parseLength is the reference's Length.parse over a wire value, including the
// {value, unit} object form.
func parseLength(value interface{}, defaultUnit string) (units.Length, error) {
	ticks, err := lengthTicks.native(value, defaultUnit)
	if err != nil {
		return units.Length{}, err
	}
	return units.MustLength(ticks), nil
}

func parseWeight(value interface{}, defaultUnit string) (units.Weight, error) {
	ticks, err := weightTicks.native(value, defaultUnit)
	if err != nil {
		return units.Weight{}, err
	}
	return units.MustWeight(ticks), nil
}
