package logview

import (
	"math/big"
	"testing"
)

func TestDecimal(t *testing.T) {
	for _, tc := range []struct {
		num, denom int64
		want       string
	}{
		{15, 1, "15"}, {3, 2, "1.5"}, {100, 1, "100"}, {0, 1, "0"}, {-1, 4, "-0.25"}, {1, 3, "0.333333333"},
	} {
		if got := Decimal(big.NewRat(tc.num, tc.denom)); got != tc.want {
			t.Errorf("Decimal(%d/%d) = %q, want %q", tc.num, tc.denom, got, tc.want)
		}
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{"": "0", "15.0": "15", "15.50": "15.5", "150": "150", "0.000": "0"} {
		if got := Plain(in); got != want {
			t.Errorf("Plain(%q) = %q, want %q", in, got, want)
		}
	}
}
