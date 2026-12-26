//go:build integration

package views

import (
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// SQLSamples renders each statement this package assembles at run time, for
// the gate that hands store SQL to a real PostgreSQL to parse and plan
// (#1512).
func SQLSamples() map[string]string {
	person := portaldomain.NewReach("550e8400-e29b-41d4-a716-446655440444", "analyst@example.com", "analyst+finance", portaldomain.ScopeAll)
	guest := *person
	guest.External = true
	list, _, _ := BuildList(person)
	get, _, _ := BuildGet(person, "view_1")
	guestList, _, _ := BuildList(&guest)
	return map[string]string{
		"List":      list,
		"Get":       get,
		"GuestList": guestList,
		"Names":     ownerNamesSQL(),
	}
}
