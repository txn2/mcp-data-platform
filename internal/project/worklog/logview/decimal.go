package logview

import (
	"cmp"
	"math/big"
	"strings"
)

// decimals is how many digits after the point a number is kept with.
const decimals = 9

// Decimal is a sum as a number is stored.
func Decimal(n *big.Rat) string { return Plain(n.FloatString(decimals)) }

// Plain is a decimal number without the zeros a sum ends in: 15.0 is 15.
func Plain(n string) string {
	if !strings.Contains(n, ".") {
		return cmp.Or(n, "0")
	}
	return strings.TrimSuffix(strings.TrimRight(n, "0"), ".")
}
