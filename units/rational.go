package units

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/packvium/packvium-go/internal/refusal"
)

// Quantity is a caller-supplied magnitude before it becomes ticks: an exact integer or
// text (a decimal, a fraction or a mixed fraction). Binary floating point is not a
// Quantity, which is how float input stays refused at the type level.
type Quantity struct {
	integer *big.Int
	text    string
}

// IntQuantity is an exact integer magnitude.
func IntQuantity(value int64) Quantity { return Quantity{integer: big.NewInt(value)} }

// BigQuantity is an exact integer magnitude of any size.
func BigQuantity(value *big.Int) Quantity { return Quantity{integer: new(big.Int).Set(value)} }

// TextQuantity is a decimal, fraction or mixed-fraction magnitude, optionally carrying a unit
// when parsed through ParseLength or ParseWeight.
func TextQuantity(text string) Quantity { return Quantity{text: text} }

// IsText reports whether the quantity was supplied as text.
func (q Quantity) IsText() bool { return q.integer == nil }

// Text returns the quantity's text form; empty for an integer quantity.
func (q Quantity) Text() string { return q.text }

// MaxFractionDigits is the shared cap on written fractional digits. PHP cannot hold 10^19
// in an integer, and a silently different accepted range between engines is the
// divergence this library exists to avoid. Eighteen digits is far past what a tick can
// express.
const MaxFractionDigits = 18

// significantDigits is how many significant digits a measure keeps before it saturates at
// 10^significantDigits: past that it is far above every admitted maximum (2^53 - 1 ticks is
// sixteen digits), so its exact value cannot change the verdict.
const significantDigits = 64

// maxFractionDigits is the longest side of a fraction read exactly: what Python's int converts.
const maxFractionDigits = 4300

// decisiveDigitGap: sides whose lengths differ by more digits than this name a value past every
// maximum, or one that rounds to no tick, in every unit: the largest multiplier has ten digits.
const decisiveDigitGap = 40

// The one measure grammar every engine shares: an optional sign and ASCII digits, with an
// optional fraction part holding a digit on each side of the point; or `n/d`; or a mixed
// `w n/d`. Spaces inside a fraction are ASCII whitespace. No exponent, underscore, bare `.5`
// or `5.`, hexadecimal or non-ASCII digit.
const asciiSpace = `[\t\n\v\f\r ]`

var (
	mixedPattern  = regexp.MustCompile(`^[+-]?([0-9]+)` + asciiSpace + `+([0-9]+)` + asciiSpace + `*/` + asciiSpace + `*([0-9]+)$`)
	simplePattern = regexp.MustCompile(`^[+-]?([0-9]+)` + asciiSpace + `*/` + asciiSpace + `*([0-9]+)$`)
	plainDecimal  = regexp.MustCompile(`^[+-]?([0-9]+)(?:\.([0-9]+))?$`)
)

// ErrDecimalSyntax reports text that is not a number at all; a quantity's refusal wraps it.
var ErrDecimalSyntax = errors.New("[<class 'decimal.ConversionSyntax'>]")

// Rational returns the exact value of a quantity.
func (q Quantity) Rational() (*big.Rat, error) {
	if !q.IsText() {
		return new(big.Rat).SetInt(q.integer), nil
	}
	return parseRational(q.text)
}

// parseRational reads the measure grammar in time linear in the length of the text.
func parseRational(raw string) (*big.Rat, error) {
	// ASCII padding is trimmed first; a no-break space left inside is then read as a space,
	// so it may separate a mixed fraction's parts but is never padding.
	text := strings.ReplaceAll(stripASCIISpace(raw), "\u00a0", " ")
	negative := strings.HasPrefix(text, "-")
	if groups := mixedPattern.FindStringSubmatch(text); groups != nil {
		numerator, denominator, err := fractionSides(groups[2], groups[3])
		if err != nil {
			return nil, err
		}
		// The sign comes from the written text, not from the value of the whole part, so
		// "-0 1/2" is minus one half rather than plus one half.
		magnitude := new(big.Int).Mul(digits(groups[1]), denominator)
		magnitude.Add(magnitude, numerator)
		return fraction(signed(magnitude, negative), denominator)
	}
	if groups := simplePattern.FindStringSubmatch(text); groups != nil {
		numerator, denominator, err := fractionSides(groups[1], groups[2])
		if err != nil {
			return nil, err
		}
		return fraction(signed(numerator, negative), denominator)
	}
	groups := plainDecimal.FindStringSubmatch(text)
	if groups == nil {
		return nil, refusal.Wrap("wrong_type", "invalid decimal or fraction: "+text, ErrDecimalSyntax)
	}
	places := groups[2]
	if len(places) > MaxFractionDigits {
		return nil, refusal.New("wrong_type", "decimal has more fractional digits than a tick can distinguish")
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(len(places))), nil)
	magnitude := new(big.Int).Mul(digits(groups[1]), scale)
	if places != "" {
		fractional, _ := new(big.Int).SetString(places, 10)
		magnitude.Add(magnitude, fractional)
	}
	return new(big.Rat).SetFrac(signed(magnitude, negative), scale), nil
}

func signed(magnitude *big.Int, negative bool) *big.Int {
	if negative {
		magnitude.Neg(magnitude)
	}
	return magnitude
}

func fraction(numerator, denominator *big.Int) (*big.Rat, error) {
	if denominator.Sign() == 0 {
		return nil, fmt.Errorf("Fraction(%s, 0)", numerator)
	}
	return new(big.Rat).SetFrac(numerator, denominator), nil
}

// fractionSides reads the two sides of a written fraction, whose quotient is the value's own: a
// quotient of two numbers each capped by digits is not the capped quotient. O(length) but for
// the sides read exactly, which are bounded.
func fractionSides(numerator, denominator string) (*big.Int, *big.Int, error) {
	top, bottom := len(strings.TrimLeft(numerator, "0")), len(strings.TrimLeft(denominator, "0"))
	longer := top
	if bottom > longer {
		longer = bottom
	}
	if top == 0 || bottom == 0 || longer <= significantDigits {
		return digits(numerator), digits(denominator), nil
	}
	if top-bottom > decisiveDigitGap {
		return saturated(), big.NewInt(1), nil
	}
	if bottom-top > decisiveDigitGap {
		return big.NewInt(1), saturated(), nil
	}
	if longer > maxFractionDigits {
		return nil, nil, refusal.New("wrong_type", fmt.Sprintf("a fraction has more than %d digits on a side", maxFractionDigits))
	}
	return exact(numerator), exact(denominator), nil
}

// digits reads a run of ASCII digits, saturated at 10^significantDigits past that many
// significant digits; leading zeros are not significant. O(len(text)), so a measure of
// thousands of digits costs no more than reading it.
func digits(text string) *big.Int {
	significant := strings.TrimLeft(text, "0")
	if len(significant) > significantDigits {
		return saturated()
	}
	return exact("0" + significant)
}

func saturated() *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(significantDigits), nil)
}

func exact(text string) *big.Int {
	value, ok := new(big.Int).SetString(text, 10)
	if !ok {
		panic("units: digit run did not parse: " + text)
	}
	return value
}

func scaleByPowerOfTen(coefficient *big.Int, exponent int) *big.Rat {
	power := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(abs(exponent))), nil)
	if exponent >= 0 {
		return new(big.Rat).SetInt(new(big.Int).Mul(coefficient, power))
	}
	return new(big.Rat).SetFrac(coefficient, power)
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
