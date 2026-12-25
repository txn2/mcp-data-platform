package consentwire

import (
	"context"
	"reflect"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/oauthconsent"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func served(context.Context) personaaccess.Inventory {
	return personaaccess.Inventory{
		Tools: []personaaccess.Tool{
			{Name: "trino_query", Kind: "trino"},
			{Name: "trino_execute", Kind: "trino"},
			{Name: "api_invoke_endpoint", Kind: "api"},
			{Name: "crm__find", Kind: "mcp", Connection: "crm"},
			{Name: "manage_asset"},
			{Name: "run_script"},
			{Name: "notify"},
		},
		Connections: []personaaccess.Connection{
			{Name: "crm", Kind: "mcp"}, {Name: "lake", Kind: "trino", ReadOnly: true}, {Name: "orders", Kind: "api"}, {Name: "sales", Kind: "trino"}, {Name: "weather", Kind: "api"},
		},
		Operations: []personaaccess.Operation{{Connection: "orders", Method: "GET", Path: "/a"}, {Connection: "weather", Method: "post", Path: "/a"}},
	}
}

func TestReachIsWhatThePersonasPeopleMayCall(t *testing.T) {
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "all", Roles: []string{"dp_all"}, Tools: persona.ToolRules{Allow: []string{"*"}}, Connections: persona.ConnectionRules{Allow: []string{"*"}}},
		{Name: "reader", Roles: []string{"dp_reader"}, Tools: persona.ToolRules{Allow: []string{"trino_query"}}, Connections: persona.ConnectionRules{Allow: []string{"sales"}}},
	} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	r := reader{claims: auth.ClaimsExtractor{RoleClaimPath: "realm_access.roles", RolePrefix: "dp_"}, personas: reg, serves: served}
	for name, tc := range map[string]struct {
		role string
		want oauthconsent.Reach
	}{
		"everything": {"dp_all", oauthconsent.Reach{Known: true, Read: []string{"crm", "lake", "orders", "sales", "weather"}, Change: []string{"crm", "sales", "weather"}, Own: true, Act: true}},
		"reading":    {"dp_reader", oauthconsent.Reach{Known: true, Read: []string{"sales"}}},
		"no persona": {"dp_nobody", oauthconsent.Reach{Known: true}},
		"no role":    {"other", oauthconsent.Reach{Known: true}},
	} {
		got := r.reach(context.Background(), map[string]any{"sub": "s", "realm_access": map[string]any{"roles": []any{tc.role}}})
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
	if got := r.reach(context.Background(), nil); !got.Empty() {
		t.Errorf("no claims reach %+v", got)
	}
}

func TestWireNeedsAnOAuthServer(_ *testing.T) { Wire(nil) }
