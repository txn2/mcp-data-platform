//go:build integration

package apprlist

import (
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{"namesSQL": namesSQL}
	for purpose, stmt := range around {
		out["around "+purpose] = stmt
	}
	actor := approval.Actor{Email: "ann@example.com", Persona: "finance"}
	out["decidable"] = listquery.Render(decidableSQL(listOf(PartDecide, actor)))
	for _, part := range []string{PartDecide, PartAsked, PartAll} {
		l := listOf(part, actor)
		out[part] = l.Sample(itemColumns...)
		q, err := itemsSQL(actor, l, listquery.Request{Page: 1, PerPage: 1})
		if err != nil {
			out[part+"Items"] = "cannot be built: " + err.Error()
			continue
		}
		out[part+"Items"] = listquery.Render(q)
	}
	return out
}
