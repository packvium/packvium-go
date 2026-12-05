package orientation

import (
	"strings"
	"testing"
)

// The literal list the reference's request-error runner and docs/IRREGULAR-ITEMS.md pin.
const pinned = "LWH LHW WLH WHL HLW HWL +L-W-H -L+W-H -L-W+H +L-H+W +L+H-W -L-H-W " +
	"+W-L+H +W+L-H -W-L-H +W-H-L -W+H-L -W-H+L +H-L-W -H+L-W -H-L+W +H-W+L +H+W-L -H-W-L"

func TestTableOrderIsThePinnedOrder(t *testing.T) {
	if got := strings.Join(Codes(), " "); got != pinned {
		t.Fatalf("table order\n got %s\nwant %s", got, pinned)
	}
}

func TestEveryCodeIsAProperRotation(t *testing.T) {
	for _, code := range Codes() {
		axes, _ := SourceAxes(code)
		signs, _ := AxisSigns(code)
		determinant := signs[0] * signs[1] * signs[2]
		if isOdd(axes) {
			determinant = -determinant
		}
		if determinant != 1 {
			t.Errorf("%s has determinant %d", code, determinant)
		}
	}
}

func TestUprightAndRefusals(t *testing.T) {
	if got := strings.Join(UprightCodes(), " "); got != "LWH WLH -L-W+H +W-L+H" {
		t.Fatalf("upright codes %s", got)
	}
	cases := []struct {
		value  interface{}
		hull   bool
		reason string
	}{{"LWH", false, ""}, {"-L-W+H", false, "invalid_value"}, {"-L-W+H", true, ""},
		{"lwh", true, "not_allowed"}, {1, false, "not_allowed"}, {"+L+W+H", true, "not_allowed"}}
	for _, c := range cases {
		if got := RefusalReason(c.value, c.hull); got != c.reason {
			t.Errorf("RefusalReason(%v, %v) = %q, want %q", c.value, c.hull, got, c.reason)
		}
	}
}
