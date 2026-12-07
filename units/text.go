package units

import (
	"strings"
	"unicode"
)

// The reference engine strips a quantity and finds its unit suffix with Unicode-aware
// whitespace: every character `str.isspace` admits. The set is reproduced here so the same
// spellings are accepted; the number itself is ASCII only (rational.go).
const spaceClass = `[\t\n\v\f\r \x1c-\x1f\x85\p{Z}]`

func isReferenceSpace(r rune) bool {
	if r >= 0x1c && r <= 0x1f {
		return true
	}
	return unicode.IsSpace(r) || unicode.Is(unicode.Z, r)
}

func stripReferenceSpace(text string) string {
	return strings.TrimFunc(text, isReferenceSpace)
}
