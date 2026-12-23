package peopleapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/people"
)

// Roles assigned in Admin > Users (#2902): checked before they are added,
// added and removed on the person's page, refused with the reserved prefix,
// and every change audited with the role.
func TestRoles(t *testing.T) {
	f := newFixture(t)
	const kim = "/api/v1/admin/people/kim@example.com"
	f.backend.people["kim@example.com"] = &people.Entry{Email: "kim@example.com", Roles: []string{"staff"}, Confirmed: true}
	require.NoError(t, f.svc.Resolver.Reload(t.Context()))

	var check RoleCheck
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, kim+"/roles/check?role=dp_finance", "", &check))
	assert.Equal(t, "dp_finance", check.Role)
	require.Len(t, check.Personas, 1)
	assert.Equal(t, "finance", check.Personas[0].Name)
	assert.False(t, check.PersonasAssigned)
	assert.Equal(t, []string{"Quarter close"}, check.Automations)
	require.Len(t, check.Folders, 1)
	assert.Equal(t, "finance", check.Folders[0].Name)
	assert.Nil(t, check.Refused)
	assert.Empty(t, f.backend.roles["kim@example.com"], "a check changes nothing")

	check = RoleCheck{}
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, kim+"/roles/check?role=platform-persona:admin", "", &check))
	require.NotNil(t, check.Refused)
	assert.Equal(t, "reserved_role", check.Refused.Code)
	assert.Equal(t, []string{}, check.Automations)
	assert.Equal(t, http.StatusNotFound, f.do(t, http.MethodGet, "/api/v1/admin/people/who@example.com/roles/check?role=x", "", nil))
	assert.Equal(t, http.StatusInternalServerError, f.do(t, http.MethodGet, kim+"/roles/check?role=broken", "", nil))

	var d PersonDetail
	require.Equal(t, http.StatusOK, f.do(t, http.MethodPost, kim+"/roles", `{"role":"dp_finance"}`, &d))
	require.Len(t, d.AssignedRoles, 1)
	assert.Equal(t, "dp_finance", d.AssignedRoles[0].Role)
	require.Len(t, d.Personas, 1)
	assert.Equal(t, "finance", d.Personas[0].Name, "the role gives its persona on the next request")
	assert.Equal(t, []RoleGrant{{Role: "staff"}, {Role: "dp_finance", Persona: "finance", Assigned: true}}, d.RoleGrants)
	f.backend.people["kim@example.com"].EmailVerified = new(false)
	require.Equal(t, http.StatusOK, f.do(t, http.MethodGet, kim+"/roles/check?role=dp_sales", "", &check))
	assert.True(t, check.UnverifiedAddress)
	assert.Empty(t, check.Personas, "a role assigned to an unverified address gives nothing yet")
	f.backend.people["kim@example.com"].EmailVerified = nil

	var refused Refused
	require.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, kim+"/roles", `{"role":"platform-persona:admin"}`, &refused))
	assert.Equal(t, "reserved_role", refused.Code)
	require.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, kim+"/roles", `{"role":"two words"}`, &refused))
	assert.Equal(t, "role_shape", refused.Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodPost, kim+"/roles", `{"rol":"x"}`, nil), "unknown fields refused")

	d = PersonDetail{}
	require.Equal(t, http.StatusOK, f.do(t, http.MethodDelete, kim+"/roles/dp_finance", "", &d))
	assert.Equal(t, []people.AssignedRole{}, d.AssignedRoles)
	require.Equal(t, http.StatusBadRequest, f.do(t, http.MethodDelete, kim+"/roles/dp_finance", "", &refused))
	assert.Equal(t, "role_not_held", refused.Code)

	var added, removed int
	for _, ev := range f.audit.events {
		switch ev.ToolName {
		case "people.add_role":
			added++
			assert.Equal(t, "kim@example.com", ev.Parameters["person"])
		case "people.remove_role":
			removed++
		}
	}
	assert.Equal(t, 3, added, "every add, refused ones too")
	assert.Equal(t, 2, removed)
}
