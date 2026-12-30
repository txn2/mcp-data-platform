//go:build integration

package workattr

import (
	"strconv"
	"strings"
)

// Sample is what a filter by an attribute of work items and one of epics keeps,
// for the gate that hands store SQL to a real PostgreSQL to parse and plan
// (#1512).
func Sample() Held {
	return Held{{column: itself, ids: []string{"kp_a"}}, {column: itsEpic, ids: []string{"kp_e"}}}
}

// SQLSamples renders the conditions this package adds to a list of work, as the
// list reads them.
func SQLSamples() map[string]string {
	where, _ := Sample().Where()
	for n := 1; strings.Contains(where, "?"); n++ {
		where = strings.Replace(where, "?", "$"+strconv.Itoa(n), 1)
	}
	return map[string]string{"Held.Where": "SELECT 1 FROM project_work w WHERE TRUE" + where}
}
