package commerce

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"unicode"

	"github.com/packvium/packvium-go/internal/canonicaljson"
)

// The shape primitives the document loader and the request readers share. Each one
// reports a wrong type as an InputError labelled with the JSON path, in the reference's
// wording.

func mapping(value interface{}, path string) (*Object, error) {
	object, ok := value.(*Object)
	if !ok {
		return nil, inputError(path, "expected an object")
	}
	return object, nil
}

func sequence(value interface{}, path string) ([]interface{}, error) {
	list, ok := value.([]interface{})
	if !ok {
		return nil, inputError(path, "expected a list")
	}
	return list, nil
}

// maxExactInteger is 2^53 - 1: past it JavaScript has already rounded a JSON number, so
// every implementation holds commerce integers to it.
var maxExactInteger = big.NewInt(canonicaljson.MaxExactMagnitude)

// integer is the reference's exact_integer. A boolean is refused: true where an exact
// integer belongs is a caller mistake, not a one. A whole number written as a float (2.0)
// is that integer, because JavaScript cannot tell 2.0 from 2 once the JSON is parsed, so
// refusing it would make Go the one engine that does. A fraction is refused, and so is a
// magnitude past 2^53 - 1, before any quote arithmetic reads it.
func integer(value interface{}, path string) (*big.Int, error) {
	number, ok := value.(*big.Int)
	if whole, isFloat := value.(float64); isFloat {
		number, ok = wholeFloat(whole)
	}
	if !ok || new(big.Int).Abs(number).Cmp(maxExactInteger) > 0 {
		return nil, inputError(path, "expected an exact integer")
	}
	return number, nil
}

// wholeFloat is a float's exact integer value when it has no fractional part. Infinities
// and NaN are not whole, as float.is_integer() says.
func wholeFloat(value float64) (*big.Int, bool) {
	if math.IsInf(value, 0) || math.IsNaN(value) || value != math.Trunc(value) {
		return nil, false
	}
	whole, _ := new(big.Float).SetFloat64(value).Int(nil)
	return whole, true
}

// exactValue is the reference's exact_value: a predicate value or a context entry with
// every number in it held to integer. Text, booleans and null pass through; lists and
// objects are walked, an object's keys in code-point order (Go orders UTF-8 by bytes,
// which is code-point order) so the first refusal is the same one in every engine. The
// rebuilt object holds its keys in that order, as the reference's does. O(n log n) in the
// size of the value.
func exactValue(value interface{}, path string) (interface{}, error) {
	switch typed := value.(type) {
	case *big.Int, float64:
		return integer(typed, path)
	case []interface{}:
		return exactList(typed, path)
	case *Object:
		return exactObject(typed, path)
	}
	return value, nil
}

func exactList(values []interface{}, path string) (interface{}, error) {
	checked := make([]interface{}, len(values))
	for index, entry := range values {
		member, err := exactValue(entry, indexed(path, index))
		if err != nil {
			return nil, err
		}
		checked[index] = member
	}
	return checked, nil
}

func exactObject(object *Object, path string) (interface{}, error) {
	ordered := object.Keys()
	sort.Strings(ordered)
	checked := NewObject()
	for _, key := range ordered {
		member, err := exactValue(object.values[key], path+"["+pythonRepr(key)+"]")
		if err != nil {
			return nil, err
		}
		checked.Set(key, member)
	}
	return checked, nil
}

func optionalInteger(value interface{}, path string) (*big.Int, error) {
	if value == nil {
		return nil, nil
	}
	return integer(value, path)
}

func text(value interface{}, path string) (string, error) {
	word, ok := value.(string)
	if !ok {
		return "", inputError(path, "expected a string")
	}
	return word, nil
}

// orDefault collapses an omitted optional field and an explicit null, as every
// implementation of the contract does.
func orDefault(fields *Object, key string, fallback interface{}) interface{} {
	if value := fields.lookup(key); value != nil {
		return value
	}
	return fallback
}

// requireKeys refuses a missing required key first and an unrecognised key second, each
// listed in sorted order so the message is the same on every run.
func requireKeys(fields *Object, path string, required []string, optional []string) error {
	allowed := map[string]bool{}
	var missing []string
	for _, key := range required {
		allowed[key] = true
		if _, present := fields.Get(key); !present {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return inputError(path, "missing required key(s) "+pythonList(missing))
	}
	for _, key := range optional {
		allowed[key] = true
	}
	var unknown []string
	for _, key := range fields.keys {
		if !allowed[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return inputError(path, "unrecognised key(s) "+pythonList(unknown))
	}
	return nil
}

// pythonRepr spells a string the way Python's repr() does, so messages read the same
// as the reference's.
func pythonRepr(word string) string {
	quote := "'"
	if strings.Contains(word, "'") && !strings.Contains(word, `"`) {
		quote = `"`
	}
	var out strings.Builder
	out.WriteString(quote)
	for _, character := range word {
		switch {
		case character == '\\':
			out.WriteString(`\\`)
		case string(character) == quote:
			out.WriteString(`\` + quote)
		case character == '\n':
			out.WriteString(`\n`)
		case character == '\r':
			out.WriteString(`\r`)
		case character == '\t':
			out.WriteString(`\t`)
		case unicode.IsPrint(character) || character == ' ':
			out.WriteRune(character)
		case character < 0x100:
			fmt.Fprintf(&out, `\x%02x`, character)
		case character < 0x10000:
			fmt.Fprintf(&out, `\u%04x`, character)
		default:
			fmt.Fprintf(&out, `\U%08x`, character)
		}
	}
	out.WriteString(quote)
	return out.String()
}

func pythonList(words []string) string {
	spelled := make([]string, len(words))
	for index, word := range words {
		spelled[index] = pythonRepr(word)
	}
	return "[" + strings.Join(spelled, ", ") + "]"
}

func indexed(path string, index int) string {
	return fmt.Sprintf("%s[%d]", path, index)
}
