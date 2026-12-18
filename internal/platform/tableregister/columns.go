package tableregister

import "strings"

// QuoteIdentifier renders a name as a Trino delimited identifier.
//
// Every identifier the registrar puts in a statement goes through this,
// including ones it derived itself: a column name comes from the first line of
// a file somebody uploaded, and the DDL is assembled as text because Trino has
// no parameter binding for identifiers. Doubling the quote is what closes
// that.
func QuoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// QuoteLiteral renders a value as a Trino string literal, for the table
// properties -- the external location -- that are values rather than names.
func QuoteLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
