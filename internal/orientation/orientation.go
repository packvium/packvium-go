// Package orientation is the table of the 24 proper rotations an item may be packed in, in
// canonical table order. The six legacy codes come first: each names the declared side every
// container axis takes (LHW: x spans the length, y the height, z the width) and keeps the
// matrix it always had, so an even permutation carries no sign and an odd one negates x. The
// 18 signed codes follow, spelling the sign per axis (-L-W+H is the half-turn about the
// vertical); only a convex hull may ask for one, because on a box it is a legacy box under
// another name.
//
// The table order is the tie-break order everywhere: the six legacy codes, then for each
// permutation in that order its three remaining determinant +1 sign patterns, even
// permutations in the order +++, +--, -+-, --+ and odd ones in -++, +-+, ++-, ---, the
// legacy pattern skipped. Codes are never compared as strings. This package is a leaf: the
// hull geometry and the box geometry both read it, so the two never disagree on a code.
package orientation

// sides names the declared sides in the order a source axis index names them.
const sides = "LWH"

// LegacyCodes are the six codes of a box, in table order.
var LegacyCodes = [6]string{"LWH", "LHW", "WLH", "WHL", "HLW", "HWL"}

// SignedCodeNeedsAHull is what a signed code on anything but a hull is refused with.
const SignedCodeNeedsAHull = "a signed rotation code requires shape_type convex_hull"

var (
	evenPatterns = [4][3]int64{{1, 1, 1}, {1, -1, -1}, {-1, 1, -1}, {-1, -1, 1}}
	oddPatterns  = [4][3]int64{{-1, 1, 1}, {1, -1, 1}, {1, 1, -1}, {-1, -1, -1}}
)

// entry is one code's source axes and signs.
type entry struct {
	axes  [3]int
	signs [3]int64
}

var (
	codes   []string
	byCode  = map[string]entry{}
	indexOf = map[string]int{}
	upright []string
)

func init() {
	for _, legacy := range LegacyCodes {
		axes := axesOf(legacy)
		add(legacy, entry{axes, legacySigns(axes)})
	}
	for _, legacy := range LegacyCodes {
		own := byCode[legacy]
		patterns := evenPatterns
		if isOdd(own.axes) {
			patterns = oddPatterns
		}
		for _, signs := range patterns {
			if signs == own.signs {
				continue
			}
			add(signedCode(own.axes, signs), entry{own.axes, signs})
		}
	}
	for _, code := range codes {
		if found := byCode[code]; found.axes[2] == 2 && found.signs[2] == 1 {
			upright = append(upright, code)
		}
	}
}

func add(code string, value entry) {
	indexOf[code] = len(codes)
	codes = append(codes, code)
	byCode[code] = value
}

func axesOf(legacy string) [3]int {
	var axes [3]int
	for index := 0; index < 3; index++ {
		for side := 0; side < 3; side++ {
			if sides[side] == legacy[index] {
				axes[index] = side
			}
		}
	}
	return axes
}

func isOdd(axes [3]int) bool {
	inversions := 0
	for first := 0; first < 3; first++ {
		for second := first + 1; second < 3; second++ {
			if axes[first] > axes[second] {
				inversions++
			}
		}
	}
	return inversions%2 == 1
}

func legacySigns(axes [3]int) [3]int64 {
	if isOdd(axes) {
		return [3]int64{-1, 1, 1}
	}
	return [3]int64{1, 1, 1}
}

func signedCode(axes [3]int, signs [3]int64) string {
	code := make([]byte, 0, 6)
	for index, axis := range axes {
		sign := byte('+')
		if signs[index] < 0 {
			sign = '-'
		}
		code = append(code, sign, sides[axis])
	}
	return string(code)
}

// Codes is every code in table order, a fresh copy.
func Codes() []string { return append([]string(nil), codes...) }

// Count is how many codes the table holds.
func Count() int { return len(codes) }

// Index is a code's position in the table, or -1 for an unknown code. O(1).
func Index(code string) int {
	if index, ok := indexOf[code]; ok {
		return index
	}
	return -1
}

// Known reports whether code is one of the 24.
func Known(code string) bool { _, ok := indexOf[code]; return ok }

// IsSigned reports whether code is one of the 18 codes past the legacy six.
func IsSigned(code string) bool { return Index(code) >= len(LegacyCodes) }

// IsUpright reports whether code keeps the item's own height vertical and pointing up: z
// takes +H.
func IsUpright(code string) bool {
	found, ok := byCode[code]
	return ok && found.axes[2] == 2 && found.signs[2] == 1
}

// UprightCodes are the codes IsUpright admits, in table order.
func UprightCodes() []string { return append([]string(nil), upright...) }

// SourceAxes says which declared side each container axis takes its extent from.
func SourceAxes(code string) ([3]int, bool) {
	found, ok := byCode[code]
	return found.axes, ok
}

// AxisSigns is the sign each container axis carries.
func AxisSigns(code string) ([3]int64, bool) {
	found, ok := byCode[code]
	return found.signs, ok
}

// Vocabulary is the codes an item may name: all 24 for a hull, the six legacy codes for
// anything else.
func Vocabulary(hull bool) []string {
	if hull {
		return Codes()
	}
	return append([]string(nil), LegacyCodes[:]...)
}

// RefusalReason is why value cannot orient an item of this shape, or "" when it can:
// invalid_value for a signed code beside a non-hull, a rule broken rather than an unknown
// word, and not_allowed for anything outside the item's vocabulary. O(1).
func RefusalReason(value interface{}, hull bool) string {
	code, isText := value.(string)
	known := isText && Known(code)
	if !hull && known && IsSigned(code) {
		return "invalid_value"
	}
	if known {
		return ""
	}
	return "not_allowed"
}
