//go:build integration

package happened

import "github.com/txn2/mcp-data-platform/internal/project/timeline/change"

// SQLSamples renders every statement this package assembles, for a reader of
// every comment and for one of shared ones alone, for the gate that hands store
// SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{"itemsSQL": itemsSQL}
	for name, sharedOnly := range map[string]bool{"all": false, "shared": true} {
		args := func() *change.Args {
			return &change.Args{Reader: change.Reader{
				Projects: []string{"p1"}, Managed: []string{"p1"}, Discusses: true, SharedOnly: sharedOnly, Opens: func() []string { return []string{"asset/a1"} },
			}}
		}
		out["seenSQL/"+name] = seenSQL(args(), []int64{1})
		out["commentsSQL/"+name] = commentsSQL(args(), []string{"tev_1"})
	}
	return out
}
