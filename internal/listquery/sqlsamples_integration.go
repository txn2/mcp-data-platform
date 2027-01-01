//go:build integration

package listquery

import sq "github.com/Masterminds/squirrel"

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512): the numbers
// of a list with every form of filter, whole and up to a bound, and of one
// without any.
func SQLSamples() map[string]string {
	list := SQL{
		From: "portal_assets a", Reach: sq.Expr("a.deleted_at IS NULL"), Default: "a.created_at DESC",
		Filters: map[string]Filter{
			"kind": {Column: "a.content_type", Of: func(column string) string { return "split_part(" + column + ", ';', 1)" }},
			"tag":  {Column: "ARRAY(SELECT jsonb_array_elements_text(" + JSONList("a.tags") + "))", Array: true},
			"when": {Time: "a.updated_at"},
			"none": {Match: func([]string) (sq.Sqlizer, error) { return sq.Expr("TRUE"), nil }},
		},
	}
	bound := list
	bound.Bound = 10
	out := map[string]string{}
	for name, one := range map[string]struct {
		list  SQL
		names []string
	}{"whole": {list, keys(list.Filters)}, "bound": {bound, keys(list.Filters)}, "total": {list, nil}} {
		q, err := one.list.passSQL(&pass{names: one.names})
		if err != nil {
			out[name] = "cannot be built: " + err.Error()
			continue
		}
		out[name] = Render(q)
	}
	return out
}
