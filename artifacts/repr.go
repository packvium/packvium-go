package artifacts

import (
	"fmt"

	"github.com/packvium/packvium-go/internal/jsonvalue"
)

// repr quotes a decoded value in a message the way the reference's repr() does for scalars.
func repr(value interface{}) string { return jsonvalue.Repr(value) }

// typeName is the reference's type(value).__name__ for a decoded value.
func typeName(value interface{}) string {
	switch value.(type) {
	case bool:
		return "bool"
	case float64:
		return "float"
	case map[string]interface{}:
		return "dict"
	case []interface{}:
		return "list"
	}
	return fmt.Sprintf("%T", value)
}
