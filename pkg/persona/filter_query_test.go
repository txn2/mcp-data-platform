package persona

import (
	"strings"
	"testing"
)

// TestAPIRoutes_AQueryInThePath is #3728: a call may carry its query after its
// path. A rule judges the path without it, a deny rule that fit the text with
// the query still fits it, and an allow rule never fits by what stands in the
// query.
func TestAPIRoutes_AQueryInThePath(t *testing.T) {
	allow := func(paths ...string) APIRouteRule { return APIRouteRule{Connection: "crm", Paths: paths} }
	deny := func(paths ...string) APIRouteRule {
		return APIRouteRule{Connection: "crm", Paths: paths, Action: ActionDeny}
	}
	everything := APIRouteRule{Connection: "crm"}
	for _, tc := range []struct {
		name           string
		rules          []APIRouteRule
		path, template string
		want           bool
	}{
		{"a deny rule on the path", []APIRouteRule{everything, deny("/v1/orders")}, "/v1/orders?limit=5", "/v1/orders", false},
		{"a deny rule on a path no catalog declares", []APIRouteRule{everything, deny("/v1/orders")}, "/v1/orders?limit=5", "", false},
		{"a deny rule on the text with its query", []APIRouteRule{everything, deny("/v1/orders?debug=*")}, "/v1/orders?debug=1", "", false},
		{"a deny rule on the template", []APIRouteRule{everything, deny("/v1/orders/{id}")}, "/v1/orders/42?expand=lines", "/v1/orders/{id}", false},
		{"a deny rule on another path", []APIRouteRule{everything, deny("/v1/admin")}, "/v1/orders?next=/v1/admin", "", true},
		{"an allow rule on the path", []APIRouteRule{allow("/v1/orders")}, "/v1/orders?limit=5", "", true},
		{"an allow rule whose glob ends at the path", []APIRouteRule{allow("/v1/orders/*")}, "/v1/orders/42?expand=lines", "", true},
		{"an allow rule the query would complete", []APIRouteRule{allow("/v1/*/public")}, "/v1/secret?x=/public", "", false},
		{"an allow rule for one character more", []APIRouteRule{allow("/v1/orders?*")}, "/v1/orders?limit=5", "", false},
		{"an escaped question mark stays in the path", []APIRouteRule{allow("/v1/orders/*")}, "/v1/orders/a%3Fb", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := RouteQuery{Connection: "crm", Method: "GET", Path: tc.path, Template: tc.template}
			got := NewToolFilter(NewRegistry()).WhyAPIRouteAllowed(&Persona{Name: "p", APIRoutes: tc.rules}, q)
			if got.Allowed != tc.want {
				t.Errorf("%s is allowed: %v; want %v (%+v)", tc.path, got.Allowed, tc.want, got)
			}
		})
	}
}

// TestIsAPIRouteAllowed_TheReasonLeavesTheQueryOut: a refusal is recorded with
// the call, and the query may hold a secret.
func TestIsAPIRouteAllowed_TheReasonLeavesTheQueryOut(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(&Persona{Name: "p", Roles: []string{"r"}, APIRoutes: []APIRouteRule{{Connection: "crm", Paths: []string{"/v1/users"}}}}); err != nil {
		t.Fatal(err)
	}
	allowed, _, reason := NewAuthorizer(reg, &OIDCRoleMapper{Registry: reg}).IsAPIRouteAllowed(t.Context(), []string{"r"},
		RouteQuery{Connection: "crm", Method: "GET", Path: "/v1/orders?api_key=k-998877"})
	if allowed || !strings.Contains(reason, "disallows GET /v1/orders on connection crm") || strings.Contains(reason, "998877") {
		t.Errorf("allowed %v, reason %q", allowed, reason)
	}
}
