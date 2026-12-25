package knowledgewire

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func TestReach(t *testing.T) {
	const payroll, sales, term = "mcp:dataset:(trino,payroll,hr.pay.people)", "mcp:dataset:(trino,sales,hive.shop.orders)", "mcp:glossary_term:sale"
	deps := &portal.Deps{}
	reaches := reach(deps)
	as := func(role string) func(string) bool { return reaches(&access.User{Roles: []string{role}}) }
	assert.True(t, as("nobody")(payroll), "without personas everybody reaches everything")

	// The personas are put into deps after the routes are wired.
	deps.AdminRule = func(roles []string) bool { return roles[0] == "admin" }
	deps.PersonaResolver = func(roles []string) *portal.PersonaInfo {
		switch roles[0] {
		case "analyst":
			return &portal.PersonaInfo{ReachesCatalogRef: func(ref string) bool { return !strings.Contains(ref, "payroll") }}
		case "engineer":
			return &portal.PersonaInfo{}
		}
		return nil
	}
	for role, want := range map[string][]bool{
		"admin": {true, true, true}, "engineer": {true, true, true}, "analyst": {false, true, true}, "nobody": {false, false, true},
	} {
		assert.Equal(t, want, []bool{as(role)(payroll), as(role)(sales), as(role)(term)}, role)
	}
}
