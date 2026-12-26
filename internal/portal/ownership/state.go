// Package ownership is who owns an asset or a collection when that is an
// administrator's question (#3449, #3450): whether the owner can still sign in,
// and giving an item to someone else.
package ownership

import "github.com/txn2/mcp-data-platform/internal/listquery"

// What an owner can be besides a person who signs in.
const (
	// Left is an owner whose access to the platform was taken away.
	Left = "left"
	// Key is an API key.
	Key = "key"
	// SignsIn is everybody else.
	SignsIn = "person"
)

// keyPrefix starts the id of an API key that owns something.
const keyPrefix = "apikey:"

// State is the expression naming which of these the owner in table is. An
// address the platform knows as another address of a person is that person.
func State(table string) string {
	owner := "LOWER(" + table + ".owner_email)"
	return "CASE WHEN starts_with(" + table + ".owner_id, '" + keyPrefix + "') THEN '" + Key + "'" +
		" WHEN EXISTS (SELECT 1 FROM users u WHERE u.no_access AND (u.email = " + owner +
		" OR u.email IN (SELECT al.email FROM user_aliases al WHERE al.alias = " + owner + "))) THEN '" + Left + "'" +
		" ELSE '" + SignsIn + "' END"
}

// Labels fills in what a person reads for the values of a filter by State.
func Labels(values []listquery.Value) {
	for i := range values {
		switch values[i].Value {
		case Left:
			values[i].Label = "Owner is no longer active"
		case Key:
			values[i].Label = "Owned by an API key"
		default:
			values[i].Label = "Owner is active"
		}
	}
}
