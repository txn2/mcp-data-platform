//go:build integration

package ftsquery

// SQLSamples renders the statement this package builds, for the gate that hands
// store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{"EachWord": EachWord("$1", 32), "PrefixQuery": "SELECT " + PrefixQuery("$1")}
}
