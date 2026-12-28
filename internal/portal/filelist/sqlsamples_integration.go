//go:build integration

package filelist

import (
	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{"names": namesSQL, "where": whereSQL}
	for who, c := range map[string]Caller{
		"person": {Claims: resource.Claims{Sub: "sub-ann", Email: "ann@example.com", Personas: []string{"finance"}}, Key: "ann@example.com", Persona: "finance", Outside: []string{"guest"}},
		"admin":  {Claims: resource.Claims{Sub: "sub-root", IsAdmin: true}, Key: "root@example.com", External: true},
	} {
		all, stored := c.libraries(files), c.libraries(folders)
		for name, q := range map[string]sq.SelectBuilder{
			"scopes": c.scopes(), "shared": c.sharedCount(), "among": c.among([]string{"r1"}), "lost": c.lost("r1"),
			"folders": c.foldersOf(all, stored, Place{Path: "reports"}, ""), "folders/words": c.foldersOf(all, stored, Place{Path: "reports"}, "two words"),
		} {
			text, _, err := q.ToSql()
			if err != nil {
				text = "cannot be built: " + err.Error()
			}
			out[name+"/"+who] = text
		}
		out["list/"+who] = c.list(all).Sample(fileID)
		p := &prepared{list: c.list(all)}
		found := []upload{{id: "r1"}, {id: "r2", by: "ann@example.com", scope: "user", scopeID: "sub-ann", path: "photos", files: 2}}
		for name, q := range map[string]func(*prepared, []upload) (sq.SelectBuilder, error){"newest": newestQuery, "uploads": countQuery} {
			stmt, err := q(p, found)
			text := listquery.Render(stmt)
			if err != nil {
				text = "cannot be built: " + err.Error()
			}
			out[name+"/"+who] = text
		}
	}
	return out
}
