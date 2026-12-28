//go:build integration

package linkfilter

import (
	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	trees := [][]project.Ref{{{ID: "prj_a", Name: "A"}, {ID: "prj_b", Name: "B"}}, {{ID: "prj_b", Name: "B"}}}
	assets := &Projects{kind: "asset", column: "portal_assets.id", trees: trees, all: []string{"prj_a", "prj_b"}}
	pages := (&Projects{kind: "knowledge_page", column: "p.id", trees: trees, all: assets.all}).WithOwn("p.project_id", "(SELECT own.id FROM portal_knowledge_pages own WHERE own.project_id = ANY(?::text[]))")
	out := map[string]string{}
	keep := func(name string, q sq.Sqlizer, err error) {
		if err == nil {
			out[name], _, err = q.ToSql()
		}
		if err != nil {
			out[name] = "cannot be built: " + err.Error()
		}
	}
	list := listquery.SQL{From: "portal_assets", Reach: sq.Expr("portal_assets.deleted_at IS NULL")}
	q, err := assets.countSQL(list, listquery.Request{})
	keep("Count", q, err)
	for name, p := range map[string]struct {
		projects *Projects
		from     string
	}{"Filter": {assets, "portal_assets"}, "FilterWithOwn": {pages, "portal_knowledge_pages p"}} {
		cond, err := p.projects.match([]string{"prj_a", onlyItself + "prj_a", InNone})
		keep(name, sq.Select("1").From(p.from).Where(cond).PlaceholderFormat(sq.Dollar), err)
	}
	return out
}
