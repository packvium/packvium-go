package units

import (
	"strings"
	"unicode"
)

// asciiSpaceCharacters is the only padding a measure or a unit code may carry: what `\s`
// matches over ASCII text. U+00A0, U+0085, U+2003 and the separators U+001C..U+001F are not
// padding, so a measure written with them is refused in every engine.
const asciiSpaceCharacters = " \t\n\r\f\v"

// spaceClass is asciiSpaceCharacters as a regular-expression class.
const spaceClass = `[\t\n\v\f\r ]`

func stripASCIISpace(text string) string {
	return strings.Trim(text, asciiSpaceCharacters)
}

// asciiCaseless spells a pattern of ASCII letters and `|`, `?` so that it matches either
// case of each ASCII letter and nothing else: `(?i)` would also fold the Kelvin sign into `k`
// and the long s into `s`, which no unit suffix accepts. O(len(pattern)).
func asciiCaseless(pattern string) string {
	var builder strings.Builder
	for _, r := range pattern {
		if r >= 'a' && r <= 'z' {
			builder.WriteString("[" + string(r) + string(unicode.ToUpper(r)) + "]")
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

// unitKey is a unit code as the tables key it: its ASCII padding trimmed, then lowered as
// the reference lowers text. Lowering U+0130 gives the reference two characters, `i` and a
// combining dot, so it is kept as it is: either way no unit code matches it.
func unitKey(unit string) string {
	return strings.Map(func(r rune) rune {
		if r == 'İ' {
			return r
		}
		return unicode.ToLower(r)
	}, stripASCIISpace(unit))
}
