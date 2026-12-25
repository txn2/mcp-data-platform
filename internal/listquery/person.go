package listquery

import "github.com/txn2/mcp-data-platform/pkg/user"

// ByName is the order of a list by the person whose address column holds: by
// the name the pages show, first name first, or the address of somebody the
// directory has no name for.
func ByName(column string) string { return "lower(" + NameOf(column) + ")" }

// NameOf is the name the pages show of the person whose address column holds,
// as user.Shown writes it: an address the platform made for somebody whose own
// is not confirmed is never the name.
func NameOf(column string) string {
	name := "(SELECT NULLIF(TRIM(u.first_name || ' ' || u.last_name), '') FROM users u WHERE u.email = " +
		"COALESCE((SELECT a.email FROM user_aliases a WHERE a.alias = lower(" + column + ")), lower(" + column + ")))"
	return "CASE WHEN lower(" + column + ") LIKE '%@" + user.UnconfirmedDomain + "' THEN " +
		"COALESCE(" + name + ", 'Somebody') || ' (address not confirmed)' ELSE COALESCE(" + name + ", " + column + ") END"
}
