//go:build integration

package logreport

import (
	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
)

// SQLSamples renders every statement this package assembles, with each filter
// in force, for the gate that hands store SQL to a real PostgreSQL to parse and
// plan (#1512).
func SQLSamples() map[string]string {
	p := &plan{
		r: &worklog.Reader{}, show: &attribute.Attribute{ID: "a1"}, currency: "USD",
		filter: worklog.Filter{Person: "sam@example.com", From: "2027-01-01", To: "2027-01-31"},
	}
	grid := p.kept()
	added := `SUM(` + grid.holds(p.show, "number_value", "shown") + `)`
	return map[string]string{
		"elsewhereSQL":  elsewhereSQL(p.r.Keep(p.filter), []string{"p1"}),
		"currenciesSQL": currenciesSQL(&reading{Kept: p.r.Keep(p.filter)}, p.show),
		"gridSQL":       gridSQL(grid, "e.person", grid.holds(p.show, "text_value", "across"), added),
		"countSQL":      countSQL(p.kept()),
		"placesSQL":     placesSQL(p.r.Keep(p.filter)),
		"idsSQL":        idsSQL(p.kept()),
	}
}
