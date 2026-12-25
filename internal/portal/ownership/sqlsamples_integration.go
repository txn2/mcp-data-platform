//go:build integration

package ownership

import "fmt"

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	for kind, q := range perKind {
		out[string(kind)+"/hold"] = fmt.Sprintf(q.hold, State("a"))
	}
	return out
}
