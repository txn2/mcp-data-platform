// Package csvcell is the one rule for text the platform writes into a CSV
// cell a person opens in a spreadsheet: submissions (#2177) and audit events
// (#3557). A second copy is how one of them would come to run a formula.
package csvcell

import "strings"

// Text is s as a cell. A value a spreadsheet would read as a formula is
// prefixed with an apostrophe, so opening the file runs nothing its writer
// typed.
func Text(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
