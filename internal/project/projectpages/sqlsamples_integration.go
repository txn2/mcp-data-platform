//go:build integration

package projectpages

import (
	"context"

	sq "github.com/Masterminds/squirrel"
)

// SQLSamples renders every statement this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	which := sq.Expr("p.project_id = ?", "prj_1")
	all, _, _ := rowsSQL(which, "")
	found, _, _ := rowsSQL(which, "card refused")
	above, _, _ := sectionsSQL(context.Background(), []string{"kp_1"})
	return map[string]string{"rowsSQL": all, "rowsSQL/search": found, "sectionsSQL": above}
}
