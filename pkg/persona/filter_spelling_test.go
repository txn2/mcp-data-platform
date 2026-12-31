package persona

import "testing"

// TestAPIRoutes_AnotherSpellingIsDeniedToo: a server that decodes a path before
// it routes answers "/v1/%61dmin/keys" as "/v1/admin/keys", so a deny rule for
// one refuses the other. An allow rule is never met by a decoded slash.
func TestAPIRoutes_AnotherSpellingIsDeniedToo(t *testing.T) {
	everything := APIRouteRule{Connection: "crm"}
	deny := func(path string) []APIRouteRule {
		return []APIRouteRule{everything, {Connection: "crm", Paths: []string{path}, Action: ActionDeny}}
	}
	for _, tc := range []struct {
		name           string
		rules          []APIRouteRule
		path, template string
		want           bool
	}{
		{"an escaped letter", deny("/v1/admin/*"), "/v1/%61dmin/keys", "", false},
		{"an escaped slash", deny("/v1/admin/*"), "/v1/admin%2Fkeys", "", false},
		{"an escaped colon", deny("/v1/items/*:cancel"), "/v1/items/42%3Acancel", "/v1/items/{id}", false},
		{"dots between escaped slashes", deny("/v1/admin/*"), "/v1/x%2F..%2Fadmin/keys", "", false},
		{"an escaped backslash", deny("/v1/admin/*"), "/v1%5Cadmin%5Ckeys", "", false},
		{"a path parameter after a semicolon", deny("/v1/admin/*"), "/v1/admin;x=1/keys", "", false},
		{"a trailing slash", deny("/v1/admin"), "/v1/admin/", "", false},
		{"a rule naming a template", deny("/v1/items/{id}/keys"), "/v1/items%2F42%2Fkeys", "", false},
		{"a rule naming a template with a verb", deny("/v1/items/{id}:cancel"), "/v1/items/42%3Acancel", "/v1/items/{id}", false},
		{"an escape in lower case", deny("/v1/files/a%2Fb"), "/v1/files/a%2fb", "", false},
		{"a rule with an escape in lower case", deny("/v1/files/a%2fb"), "/v1/files/a%2Fb", "", false},
		{"a rule with an escaped colon", deny("/v1/files/a%3Ab"), "/v1/files/a:b", "", false},
		{"a rule with an escaped space", deny("/v1/files/a%20b"), "/v1/files/a b", "", false},
		{"a rule with an escaped star is no pattern", deny("/v1/files/%2A"), "/v1/files/report", "", true},
		{"the literal sibling with a trailing slash", deny("/v1/orders/{id}/"), "/v1/orders/summary/", "/v1/orders/summary/", true},
		{"the sibling that says more, with an escaped value", deny("/v1/users/{id}/{section}"), "/v1/users/ana%40example.com/profile", "/v1/users/{id}/profile", true},
		{"the sibling that says less", deny("/v1/users/{id}/keys"), "/v1/users/42/keys;v=1", "/v1/users/{id}/{section}", false},
		{"the sibling with a verb and an escaped value", deny("/v1/items/{id}"), "/v1/items/a%20b:cancel", "/v1/items/{id}:cancel", true},
		{"a value with a slash below a denied part", deny("/v1/projects/{id}/{part}"), "/v1/projects/group%2Fapp", "/v1/projects/{id}", false},
		{"a percent sign that starts no escape", deny("/v1/admin/*"), "/v1/admin%2Fkeys%zz", "", false},
		{"another path", deny("/v1/admin/*"), "/v1/items/a%2Fb", "/v1/items/{id}", true},
		{"a template the path as written is not", deny("/v1/orders/{id}"), "/v1/orders/summary", "/v1/orders/summary", true},
		{"an allow rule a decoded slash would meet", []APIRouteRule{{Connection: "crm", Paths: []string{"/v1/public/keys"}}}, "/v1/public%2Fkeys", "", false},
		{"an allow rule a decoded template would meet", []APIRouteRule{{Connection: "crm", Paths: []string{"/v1/items/{id}/keys"}}}, "/v1/items%2F42%2Fkeys", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := RouteQuery{Connection: "crm", Method: "GET", Path: tc.path, Template: tc.template}
			if got := NewToolFilter(NewRegistry()).WhyAPIRouteAllowed(&Persona{Name: "p", APIRoutes: tc.rules}, q); got.Allowed != tc.want {
				t.Errorf("%s is allowed: %v; want %v (%+v)", tc.path, got.Allowed, tc.want, got)
			}
		})
	}
}

// TestAPIRoutes_ADenyRuleKeepsItsMethod: another spelling is refused for the
// methods the rule names and no other.
func TestAPIRoutes_ADenyRuleKeepsItsMethod(t *testing.T) {
	p := &Persona{Name: "p", APIRoutes: []APIRouteRule{
		{Connection: "crm"},
		{Connection: "crm", Methods: []string{"DELETE"}, Paths: []string{"/v1/items/{id}"}, Action: ActionDeny},
	}}
	for method, want := range map[string]bool{"GET": true, "DELETE": false} {
		q := RouteQuery{Connection: "crm", Method: method, Path: "/v1/items%2F42"}
		if got := NewToolFilter(NewRegistry()).WhyAPIRouteAllowed(p, q); got.Allowed != want {
			t.Errorf("%s is allowed: %v; want %v", method, got.Allowed, want)
		}
	}
}
