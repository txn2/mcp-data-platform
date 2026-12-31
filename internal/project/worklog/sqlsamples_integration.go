//go:build integration

package worklog

import "github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"

// SQLSamples renders every statement this package assembles, with each filter
// in force, for the gate that hands store SQL to a real PostgreSQL to parse and
// plan (#1512).
func SQLSamples() map[string]string {
	r := &Reader{ids: []string{"p1"}}
	out := map[string]string{}
	for kind, f := range map[string]Filter{
		"all":     {},
		"project": {On: &Place{Kind: "project", ID: "p1"}, Under: true, Log: &logdef.Log{}, Person: "sam@example.com", From: "2027-01-01", To: "2027-01-31"},
		"epic":    {On: &Place{Kind: "epic", ID: "e1"}, Under: true},
		"item":    {On: &Place{Kind: "work_item", ID: "w1"}},
	} {
		list, sums := r.Keep(f), r.Keep(f)
		tail := newest + Part{}.sql(list)
		out["entriesSQL/"+kind] = entriesSQL(list, tail)
		sums.Arg("{}")
		out["tallySQL/"+kind] = tallySQL(keyDay, sums)
		out["countSQL/"+kind] = countSQL(r.Keep(f))
		out["anySQL/"+kind] = anySQL(r.Keep(f))
	}
	return out
}
