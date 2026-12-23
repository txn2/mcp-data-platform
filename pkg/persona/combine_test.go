package persona

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// combineRegistry holds sales (CRM, denies ticketing and manage_site), csr
// (ticketing and the support mailbox through api tools) and an ERP connection
// neither allows: the shape #2882's acceptance uses.
func combineRegistry(t *testing.T, mode string) *Registry {
	t.Helper()
	r := NewRegistry()
	require.NoError(t, r.Register(&Persona{
		Name: "sales", DisplayName: "Sales", Roles: []string{"dp_sales"}, Priority: 20,
		Tools:       ToolRules{Allow: []string{"trino_*", "save_asset"}, Deny: []string{"manage_site"}},
		Connections: ConnectionRules{Allow: []string{"crm"}, Deny: []string{"ticketing"}},
		Context:     ContextOverrides{DescriptionPrefix: "You help sales.", AgentInstructionsSuffix: "Sales rules."},
		Portal:      &PortalAccess{Knowledge: PortalRead, Resources: PortalShared},
	}))
	require.NoError(t, r.Register(&Persona{
		Name: "csr", DisplayName: "Customer service", Roles: []string{"dp_csr"}, Priority: 10,
		Tools:       ToolRules{Allow: []string{"api_*", "save_asset", "manage_site"}},
		Connections: ConnectionRules{Allow: []string{"ticketing", "support-mailbox"}},
		APIRoutes: []APIRouteRule{
			{Connection: "ticketing", Paths: []string{"/v1/admin/*"}, Action: ActionDeny},
			{Connection: "ticketing", Paths: []string{"/v1/*"}},
		},
		Context:        ContextOverrides{DescriptionPrefix: "You help sales.", AgentInstructionsSuffix: "Support rules."},
		Portal:         &PortalAccess{Knowledge: PortalRead, Resources: PortalPersonaFolders, History: new(true)},
		ServiceAccount: false,
	}))
	require.NoError(t, r.Register(&Persona{
		Name: "partner", Roles: []string{"dp_partner"}, Priority: 1, External: true,
		Tools: ToolRules{Allow: []string{"*"}}, Connections: ConnectionRules{Allow: []string{"*"}},
	}))
	require.NoError(t, r.Register(AdminPersona()))
	r.SetCombine(mode)
	return r
}

func TestGetForRoles_PriorityKeepsOnePersona(t *testing.T) {
	r := combineRegistry(t, "")
	assert.Equal(t, CombinePriority, r.Combine(), "an unset mode is priority")
	p, ok := r.GetForRoles([]string{"dp_sales", "dp_csr"})
	require.True(t, ok)
	assert.Equal(t, "sales", p.Name)
	assert.False(t, p.Combined())
	f := NewToolFilter(r)
	assert.False(t, f.IsConnectionAllowed(p, "ticketing"), "priority gives the higher persona alone")
}

func TestGetForRoles_AllCombines(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	p, ok := r.GetForRoles([]string{"dp_csr", "dp_sales"})
	require.True(t, ok)
	assert.Equal(t, "sales+csr", p.Name, "primary first, by priority")
	assert.Equal(t, "Sales + Customer service", p.DisplayName)
	assert.True(t, p.Combined())

	f := NewToolFilter(r)
	assert.True(t, f.IsConnectionAllowed(p, "crm"))
	assert.True(t, f.IsConnectionAllowed(p, "ticketing"), "sales' deny does not reach csr's allow")
	assert.False(t, f.IsConnectionAllowed(p, "erp"))
	assert.True(t, f.IsAllowed(p, "manage_site"), "a tool sales denies and csr allows is held")
	assert.False(t, f.IsAllowed(p, "memory_manage"))
	assert.ElementsMatch(t, []string{"trino_query", "api_invoke_endpoint", "save_asset", "manage_site"},
		f.FilterTools(p, []string{"trino_query", "api_invoke_endpoint", "save_asset", "manage_site", "memory_manage"}))

	d := f.WhyConnectionAllowed(p, "ticketing")
	assert.Equal(t, "csr", d.Persona)
	assert.Equal(t, "ticketing", d.MatchedPattern)
	assert.Equal(t, "", f.WhyConnectionAllowed(p, "erp").Persona)
	assert.Equal(t, "sales", f.WhyAllowed(p, "trino_query").Persona)
	assert.False(t, f.WhyAllowed(p, "memory_manage").Allowed)

	// A person holding sales alone stays bound by its deny.
	alone, ok := r.GetForRoles([]string{"dp_sales"})
	require.True(t, ok)
	assert.False(t, f.IsConnectionAllowed(alone, "ticketing"))
	assert.Equal(t, "", f.WhyAllowed(alone, "trino_query").Persona, "one persona names none")
}

func TestAuthorizer_CombinedNeedsOnePersonaForTheWholeCall(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	a := NewAuthorizer(r, &OIDCRoleMapper{Registry: r})
	roles := []string{"dp_sales", "dp_csr"}
	ctx := context.Background()

	ok, name, _ := a.IsAuthorized(ctx, "", roles, "trino_query", "crm")
	assert.True(t, ok)
	assert.Equal(t, "sales+csr", name)
	ok, _, _ = a.IsAuthorized(ctx, "", roles, "api_invoke_endpoint", "ticketing")
	assert.True(t, ok)

	ok, _, reason := a.IsAuthorized(ctx, "", roles, "trino_query", "ticketing")
	assert.False(t, ok, "sales has the tool, csr the connection: no persona allows the call")
	assert.Contains(t, reason, "sales, csr")
	ok, _, reason = a.IsAuthorized(ctx, "", roles, "memory_manage", "")
	assert.False(t, ok)
	assert.Contains(t, reason, "tool not allowed for any")
	ok, _, _ = a.IsAuthorized(ctx, "", roles, "api_invoke_endpoint", "erp")
	assert.False(t, ok)

	p, _ := r.GetForRoles(roles)
	assert.Equal(t, "csr", a.AllowedBy(p, "api_invoke_endpoint", "ticketing"))
	assert.Equal(t, "", a.AllowedBy(p, "trino_query", "ticketing"))

	ok, _, _ = a.IsConnectionAuthorized(ctx, roles, "support-mailbox")
	assert.True(t, ok)
	ok, _, _ = a.IsConnectionAuthorized(ctx, roles, "erp")
	assert.False(t, ok)
}

func TestAPIRoutes_CombinedPerPersona(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	p, _ := r.GetForRoles([]string{"dp_sales", "dp_csr"})
	f := NewToolFilter(r)
	allowed := f.WhyAPIRouteAllowed(p, RouteQuery{Connection: "ticketing", Method: "GET", Path: "/v1/tickets"})
	assert.True(t, allowed.Allowed, "csr allows the route on its own connection")
	assert.Equal(t, "csr", allowed.Persona)
	assert.False(t, f.IsAPIRouteAllowed(p, RouteQuery{Connection: "ticketing", Method: "GET", Path: "/v1/admin/users"}),
		"csr denies it on its own connection, and sales does not reach ticketing")
	assert.False(t, f.IsAPIRouteAllowed(p, RouteQuery{Connection: "erp", Method: "GET", Path: "/"}),
		"a route on a connection no persona reaches")
}

func TestCombined_ExternalAlone(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	p, ok := r.GetForRoles([]string{"dp_sales", "dp_partner"})
	require.True(t, ok)
	assert.Equal(t, "partner", p.Name, "an external persona never combines")
	assert.True(t, p.External)
	_, ok = r.Get("sales+partner")
	assert.False(t, ok, "a combined name holding an external persona resolves to nothing")
}

func TestCombined_AdminServiceAccountSharingContextPortal(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	isAdmin := r.AdminRule("admin")
	assert.True(t, isAdmin([]string{"admin", "dp_sales"}), "holding the admin persona makes an administrator")
	assert.False(t, isAdmin([]string{"dp_sales", "dp_csr"}))
	assert.False(t, isAdmin(nil))
	assert.True(t, r.IsAdminName("admin+sales", "admin"))
	assert.False(t, r.IsAdminName("sales+csr", "admin"))

	svc := &Persona{Name: "ingest", Roles: []string{"dp_ingest"}, ServiceAccount: true, Priority: 5}
	require.NoError(t, r.Register(svc))
	p, _ := r.GetForRoles([]string{"dp_sales", "dp_ingest"})
	assert.True(t, p.ServiceAccount, "any held persona marked a service account")
	assert.True(t, r.IsServiceAccount(p.Name))

	both, _ := r.GetForRoles([]string{"dp_sales", "dp_csr"})
	assert.Equal(t, "You help sales.", both.Context.DescriptionPrefix, "repeats are dropped")
	assert.Equal(t, "Sales rules.\n\nSupport rules.", both.Context.AgentInstructionsSuffix, "priority order")
	assert.Equal(t, "Sales rules.\n\nSupport rules.", both.ApplyAgentInstructions(""))
	assert.True(t, both.SharingAllowed())

	portal := both.PortalPermissions([]string{"save_asset"})
	assert.Equal(t, PortalPersonaFolders, portal.Resources, "the highest level across personas")
	assert.Equal(t, PortalRead, portal.Knowledge)
	assert.True(t, On(portal.History), "a switch any persona turns on")
	assert.True(t, r.HistoryAllowed(both.Name))
	assert.False(t, r.VerifyAllowed(both.Name))
	assert.True(t, r.SharingAllowed(both.Name))
	assert.True(t, r.ToolAllowed(both.Name, "manage_site"))
}

func TestCombined_GetRoundTripAndCache(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	p, _ := r.GetForRoles([]string{"dp_sales", "dp_csr"})
	again, ok := r.Get(p.Name)
	require.True(t, ok)
	assert.Same(t, p, again, "the built persona is cached")
	_, ok = r.Get("sales+nobody")
	assert.False(t, ok)
	_, ok = r.Get("nobody")
	assert.False(t, ok)

	require.NoError(t, r.Register(&Persona{Name: "csr", DisplayName: "Support", Roles: []string{"dp_csr"}, Priority: 10}))
	fresh, ok := r.Get(p.Name)
	require.True(t, ok)
	assert.NotSame(t, p, fresh, "a changed persona resets the cache")
	assert.Equal(t, "Sales + Support", fresh.DisplayName)
	require.NoError(t, r.Unregister("csr"))
	_, ok = r.Get(p.Name)
	assert.False(t, ok)
}

func TestAssignedRoles_AddToWhatRolesGrant(t *testing.T) {
	r := combineRegistry(t, CombinePriority)
	roles := []string{"dp_admin", AssignedRole("csr"), AssignedRole("sales"), AssignedRole("gone")}
	p, ok := r.GetForRoles(roles)
	require.True(t, ok)
	assert.Equal(t, "sales+csr", p.Name, "assigned personas combine whatever the mode")
	assert.True(t, IsAssignedRole(AssignedRole("x")))
	assert.False(t, IsAssignedRole("dp_sales"))

	// Priority chooses among what the roles grant; the assigned persona is
	// added to that choice (#3561).
	p, ok = r.GetForRoles([]string{"dp_csr", "dp_sales", AssignedRole("admin")})
	require.True(t, ok)
	assert.Equal(t, "admin+sales", p.Name)
	p, ok = r.GetForRoles([]string{"dp_sales", AssignedRole("sales")})
	require.True(t, ok)
	assert.Equal(t, "sales", p.Name, "one held both ways is held once")
	p, ok = r.GetForRoles([]string{"dp_partner", AssignedRole("sales")})
	require.True(t, ok)
	assert.Equal(t, "partner", p.Name, "an external persona is held alone, whatever is assigned")

	only, ok := r.GetForRoles([]string{AssignedRole("gone")})
	assert.False(t, ok, "an assigned persona no longer registered grants nothing")
	assert.Nil(t, only)
}

func TestHeldForRoles(t *testing.T) {
	r := combineRegistry(t, CombinePriority)
	held := r.HeldForRoles([]string{"dp_csr", "dp_sales"})
	require.Len(t, held, 1)
	assert.Equal(t, "sales", held[0].Name)
	all := r.HeldForRolesIf([]string{"dp_csr", "dp_sales"}, CombineAll)
	require.Len(t, all, 2)
	assert.Equal(t, CombinePriority, r.Combine(), "asking leaves the mode alone")

	r.SetRoleMapping(map[string]string{"grp_support": "csr"})
	mapped := r.HeldForRolesIf([]string{"grp_support", "dp_sales"}, CombineAll)
	require.Len(t, mapped, 2)
	assert.Equal(t, "sales", mapped[0].Name, "mapped and matched personas both combine, by priority")
	first := r.HeldForRoles([]string{"grp_support", "dp_sales"})
	require.Len(t, first, 1)
	assert.Equal(t, "csr", first[0].Name, "priority keeps today's rule: the first mapped role names the persona")

	var nilReg *Registry
	assert.Nil(t, nilReg.HeldForRoles(nil))
	assert.Nil(t, nilReg.HeldForRolesIf(nil, CombineAll))
	assert.Equal(t, CombinePriority, nilReg.Combine())
	nilReg.SetCombine(CombineAll)
}

func TestNamesHoldsPrimary(t *testing.T) {
	assert.Equal(t, []string{}, Names(""))
	assert.Equal(t, []string{"sales"}, Names("sales"))
	assert.Equal(t, []string{"sales", "csr"}, Names("sales+csr"))
	assert.True(t, Holds("sales+csr", "csr"))
	assert.True(t, Holds("csr", "csr"))
	assert.False(t, Holds("sales+csr", "cs"))
	assert.False(t, Holds("", "csr"))
	assert.False(t, Holds("csr", ""))
	assert.True(t, HoldsAny("sales+csr", []string{"x", "sales"}))
	assert.False(t, HoldsAny("sales", []string{"x"}))
	assert.Equal(t, "sales", Primary("sales+csr"))
	assert.Equal(t, "sales", Primary("sales"))
	var nilP *Persona
	assert.Nil(t, nilP.Held())
	assert.False(t, nilP.Combined())
}

func TestValidateName(t *testing.T) {
	require.Error(t, ValidateName(""))
	require.ErrorContains(t, ValidateName("a+b"), "reserved")
	require.NoError(t, ValidateName("sales"))
	r := NewRegistry()
	require.Error(t, r.Register(&Persona{Name: "a+b"}))
}

func TestAuthorizer_AllowedByName(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	a := NewAuthorizer(r, &OIDCRoleMapper{Registry: r})
	assert.Equal(t, "csr", a.AllowedByName("sales+csr", "api_invoke_endpoint", "ticketing"))
	assert.Equal(t, "sales", a.AllowedByName("sales", "trino_query", "crm"))
	assert.Equal(t, "", a.AllowedByName("sales+nobody", "trino_query", "crm"))
}

func TestOIDCRoleMapper_ResolveCombines(t *testing.T) {
	r := combineRegistry(t, CombineAll)
	m := &OIDCRoleMapper{Registry: r, PersonaMapping: map[string]string{"dp_sales": "sales"}}
	p, ok := m.Resolve([]string{"dp_sales", "dp_csr"})
	require.True(t, ok)
	assert.Equal(t, "sales+csr", p.Name, "all mode is the registry's resolution")

	r.SetCombine(CombinePriority)
	p, ok = m.Resolve([]string{"dp_csr", "dp_sales"})
	require.True(t, ok)
	assert.Equal(t, "sales", p.Name, "priority keeps the explicit mapping first")
	p, ok = m.Resolve([]string{"dp_sales", AssignedRole("csr")})
	require.True(t, ok)
	assert.Equal(t, "sales+csr", p.Name, "an assigned persona is added to a mapped role's (#3561)")
}

// A caller belongs to every persona their roles grant, whatever the combine
// setting makes a call run as.
func TestNamesForRoles(t *testing.T) {
	for _, mode := range []string{CombineAll, CombinePriority} {
		r := combineRegistry(t, mode)
		assert.ElementsMatch(t, []string{"sales", "csr"}, r.NamesForRoles([]string{"dp_csr", "dp_sales"}), mode)
		assert.Equal(t, []string{}, r.NamesForRoles([]string{"nobody"}), "none is an empty list")
	}
}
