//go:build integration

package acceptance

// Acceptance for #2882: a person holds every persona their roles grant, once
// an administrator sets personas.combine to all.
//
// The criteria run against the dev stack with personas sales (the CRM
// connection) and csr (the ticketing connection) and an ERP connection
// neither allows, each a catalog-less api connection to the api-test fixture.
// sales outranks csr, so priority leaves a person holding both with sales.
//
// Wire forms: api_invoke_endpoint takes connection, method, path and purpose
// as strings and headers as an object; memory_manage, trino_browse and notify
// are called with a command or connection string and purpose only to see
// whether the persona filter lets them through; manage_script takes command,
// name and source strings and params as an array of objects; run_script takes
// name a string, args an object and wait_seconds a number; platform_info takes
// no arguments. The admin and portal REST bodies are JSON objects: a persona
// with roles, tool and connection lists, priority, api_routes and external;
// an API key with name, roles and expires_in; the personas setting with
// combine; a person with email, first_name, last_name and personas; a share
// with shared_with_persona and permission; a secret with value,
// allow_connections and allow_personas. A Keycloak person holding both roles
// signs in through the portal's browser sign-in.

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

const purpose2882 = "Acceptance for #2882: a person holding two personas reaches what either allows and nothing neither does."

// org2882 is the three connections and the two personas the criteria share.
type org2882 struct {
	t                   *testing.T
	admin               *client
	stamp               string
	crm, ticketing, erp string
	sales, csr          string
	salesRole, csrRole  string
}

func newOrg2882(t *testing.T) *org2882 {
	t.Helper()
	admin := connect(t)
	o := &org2882{t: t, admin: admin, stamp: strings.ToLower(unique1579())}
	o.crm, o.ticketing, o.erp = o.connection("crm"), o.connection("ticketing"), o.connection("erp")
	// dp_ is the identity provider's role prefix, so the roles serve a key
	// and a Keycloak person alike.
	o.sales, o.salesRole = "acc2882-sales-"+o.stamp, "dp_acc2882_sales_"+o.stamp
	o.csr, o.csrRole = "acc2882-csr-"+o.stamp, "dp_acc2882_csr_"+o.stamp
	o.persona(o.sales, map[string]any{
		"roles": []string{o.salesRole}, "priority": 20,
		"allow_tools": []string{"*"}, "deny_tools": []string{"memory_manage", "notify"},
		"allow_connections": []string{o.crm}, "deny_connections": []string{o.ticketing},
	})
	o.persona(o.csr, map[string]any{
		"roles": []string{o.csrRole}, "priority": 10,
		"allow_tools": []string{"*"}, "deny_tools": []string{"trino_browse", "notify"},
		"allow_connections": []string{o.ticketing},
		"api_routes": []map[string]any{
			{"connection": o.ticketing, "methods": []string{"GET"}, "paths": []string{"/v1/echo"}, "action": "allow"},
			{"connection": o.ticketing, "methods": []string{"GET"}, "paths": []string{"/v1/whoami"}, "action": "deny"},
		},
	})
	return o
}

func (o *org2882) connection(label string) string {
	o.t.Helper()
	name := fmt.Sprintf("acc-2882-%s-%s", label, o.stamp)
	if code := o.admin.restJSON(http.MethodPut, "/api/v1/admin/connection-instances/api/"+name, map[string]any{
		"config": map[string]any{
			"base_url": handlerFixtureURL, "auth_mode": "none", "connection_name": name,
			"connect_timeout": "5s", "call_timeout": "10s", "trust_level": "untrusted",
		},
		"description": "Acceptance #2882: the " + label + " system.",
	}); code != http.StatusCreated && code != http.StatusOK {
		o.t.Fatalf("saving connection %s: HTTP %d", name, code)
	}
	o.t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+name, http.NoBody) })
	issue1736AwaitConnection(o.t, o.admin, name)
	return name
}

func (o *org2882) persona(name string, body map[string]any) {
	o.t.Helper()
	body["name"], body["display_name"] = name, "Acceptance "+name
	if code := o.admin.restJSON(http.MethodPost, "/api/v1/admin/personas", body); code != http.StatusCreated && code != http.StatusOK {
		o.t.Fatalf("creating persona %s: HTTP %d", name, code)
	}
	o.t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/personas/"+name, http.NoBody) })
}

// key mints an API key holding roles and returns its secret.
func (o *org2882) key(label string, roles ...string) string {
	o.t.Helper()
	name := fmt.Sprintf("acc2882-%s-%s", label, o.stamp)
	status, key := o.admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(o.t, map[string]any{"name": name, "roles": roles, "expires_in": "1h"}))
	if status != http.StatusCreated {
		o.t.Fatalf("minting key %s: %d %v", name, status, key)
	}
	o.t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	return fmt.Sprint(key["key"])
}

// holding waits until every replica resolves key to the persona name want
// (several personas join with "+", primary first), then connects with it.
func (o *org2882) holding(key, want string) *client {
	o.t.Helper()
	for _, r := range replicas(o.t) {
		rc := &client{t: o.t, ctx: o.t.Context(), apiKey: key, base: r.base}
		waitFor(o.t, r.name+" resolving the key to "+want, func() (bool, string) {
			_, me := rc.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
			return me["persona"] == want, asJSON(me)
		})
	}
	return connectAs(o.t, key)
}

func (o *org2882) both() string { return o.sales + "+" + o.csr }

// combine2882 sets personas.combine, restores the setting found when the test
// ends, and waits for every replica to apply it.
func combine2882(t *testing.T, admin *client, mode string) {
	t.Helper()
	_, was := admin.rest(http.MethodGet, "/api/v1/admin/settings/personas", http.NoBody)
	prev, _ := was["combine"].(string)
	if prev == "" {
		prev = "priority"
	}
	if status, out := admin.rest(http.MethodPut, "/api/v1/admin/settings/personas", jsonBody(t, map[string]any{"combine": mode})); status != http.StatusOK {
		t.Fatalf("setting personas.combine %s: %d %v", mode, status, out)
	}
	awaitCombine2882(t, mode)
	// The next test waits for the mode it sets; this one only puts back
	// what it found.
	t.Cleanup(func() {
		admin.rest(http.MethodPut, "/api/v1/admin/settings/personas", jsonBody(t, map[string]any{"combine": prev}))
	})
}

func awaitCombine2882(t *testing.T, mode string) {
	t.Helper()
	for _, r := range replicas(t) {
		rc := &client{t: t, ctx: t.Context(), apiKey: devAPIKey(), base: r.base}
		waitFor(t, r.name+" applying personas.combine "+mode, func() (bool, string) {
			_, got := rc.rest(http.MethodGet, "/api/v1/admin/settings/personas", http.NoBody)
			return got["combine"] == mode, asJSON(got)
		})
	}
}

// echo2882 calls GET path on connection; the text, and whether it was refused.
func echo2882(c *client, connection, path, tag string) (string, bool) {
	res, text, err := c.callRaw("api_invoke_endpoint", map[string]any{
		"connection": connection, "method": "GET", "path": path,
		"headers": map[string]any{"X-Acc-2882": tag}, "purpose": purpose2882,
	})
	if err != nil {
		return err.Error(), true
	}
	return text, res.IsError
}

// personaRefused reports whether the persona filter refused tool, and the text.
func personaRefused(c *client, tool string, args map[string]any) (bool, string) {
	args["purpose"] = purpose2882
	_, text, err := c.callRaw(tool, args)
	if err != nil {
		text = err.Error()
	}
	return strings.Contains(text, "not allowed for"), text
}

func toolNames2882(c *client) []string {
	var out []string
	for _, tl := range c.tools() {
		out = append(out, tl.Name)
	}
	return out
}

// With combine all, a key holding both personas lists the union, reaches the
// CRM and ticketing connections, and is refused the ERP connection and every
// tool neither persona allows, with a refusal naming both.
func TestIssue2882_TwoPersonasReachTheUnionAndNothingMore(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	c := o.holding(o.key("both", o.salesRole, o.csrRole), o.both())

	tools := toolNames2882(c)
	for _, want := range []string{"memory_manage", "trino_browse", "api_invoke_endpoint"} {
		if !slices.Contains(tools, want) {
			t.Errorf("tools/list lacks %s, which one held persona allows: %v", want, tools)
		}
	}
	if slices.Contains(tools, "notify") {
		t.Error("tools/list lists notify, which neither persona allows")
	}
	for _, conn := range []string{o.crm, o.ticketing} {
		if text, refused := echo2882(c, conn, "/v1/echo", "union"); refused {
			t.Errorf("a call on %s was refused: %s", conn, text)
		}
	}
	text, refused := echo2882(c, o.erp, "/v1/echo", "union")
	if !refused {
		t.Fatalf("a call on the ERP connection was answered: %s", text)
	}
	if !strings.Contains(text, o.sales) || !strings.Contains(text, o.csr) {
		t.Errorf("the ERP refusal does not name both personas: %s", text)
	}
	if refused, text := personaRefused(c, "notify", map[string]any{"message": "x"}); !refused {
		t.Errorf("notify, which neither persona allows, was not refused by the persona filter: %s", text)
	}
}

// With combine priority, the same key has the higher-priority persona alone,
// as before.
func TestIssue2882_PriorityKeepsTheHigherPersonaAlone(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "priority")
	c := o.holding(o.key("prio", o.salesRole, o.csrRole), o.sales)

	if text, refused := echo2882(c, o.crm, "/v1/echo", "prio"); refused {
		t.Errorf("the CRM connection sales allows was refused: %s", text)
	}
	if text, refused := echo2882(c, o.ticketing, "/v1/echo", "prio"); !refused {
		t.Errorf("the ticketing connection only csr allows was answered under priority: %s", text)
	}
	if slices.Contains(toolNames2882(c), "memory_manage") {
		t.Error("tools/list lists memory_manage, which sales denies, under priority")
	}
}

// A deny is its persona's: sales denies ticketing and memory_manage and csr
// allows both, so the combined key reaches them and a sales-only key does not.
func TestIssue2882_ADenyBindsOnlyItsOwnPersona(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	both := o.holding(o.key("deny-both", o.salesRole, o.csrRole), o.both())
	salesOnly := o.holding(o.key("deny-sales", o.salesRole), o.sales)

	if text, refused := echo2882(both, o.ticketing, "/v1/echo", "deny"); refused {
		t.Errorf("the combined key was refused ticketing, which csr allows: %s", text)
	}
	if refused, text := personaRefused(both, "memory_manage", map[string]any{"command": "list"}); refused {
		t.Errorf("the combined key was refused memory_manage, which csr allows: %s", text)
	}
	if text, refused := echo2882(salesOnly, o.ticketing, "/v1/echo", "deny"); !refused {
		t.Errorf("a sales-only key reached ticketing, which sales denies: %s", text)
	}
	if refused, text := personaRefused(salesOnly, "memory_manage", map[string]any{"command": "list"}); !refused {
		t.Errorf("a sales-only key was not refused memory_manage, which sales denies: %s", text)
	}
}

// An api route csr allows and sales has no rule for is allowed for the
// combined key; a route csr denies on its own connection is refused.
func TestIssue2882_RouteRulesAreReadPerPersona(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	c := o.holding(o.key("routes", o.salesRole, o.csrRole), o.both())

	if text, refused := echo2882(c, o.ticketing, "/v1/echo", "route"); refused {
		t.Errorf("GET /v1/echo, which csr's routes allow, was refused: %s", text)
	}
	if text, refused := echo2882(c, o.ticketing, "/v1/whoami", "route"); !refused {
		t.Errorf("GET /v1/whoami, which csr's routes deny, was answered: %s", text)
	}
}

// A share to csr opens for the combined key, and a stored secret allowed to
// csr fills its placeholder in the combined key's call.
func TestIssue2882_ASharedAssetAndASecretFollowEveryHeldPersona(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	key := o.key("share", o.salesRole, o.csrRole)
	c := o.holding(key, o.both())

	saved := o.admin.call("save_asset", map[string]any{
		"name": "acc-2882 " + o.stamp, "content_type": "text/html", "content": "<p>acc-2882</p>", "description": "Acceptance #2882.",
	})
	assetID, _ := saved["asset_id"].(string)
	t.Cleanup(func() {
		_, _, _ = o.admin.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": assetID})
	})
	if status, out := o.admin.rest(http.MethodPost, "/api/v1/portal/assets/"+assetID+"/shares", jsonBody(t, map[string]any{
		"shared_with_persona": o.csr, "permission": "viewer",
	})); status != http.StatusCreated {
		t.Fatalf("sharing with csr: %d %v", status, out)
	}
	rc := &client{t: t, ctx: t.Context(), apiKey: key, base: baseURL()}
	if status, out := rc.rest(http.MethodGet, "/api/v1/portal/assets/"+assetID, http.NoBody); status != http.StatusOK {
		t.Errorf("the combined key opening an asset shared with csr: %d %v", status, out)
	}

	name, value := secret2051(t, o.admin, []string{o.csr}, o.ticketing)
	text, refused := echo2882(c, o.ticketing, "/v1/echo", "{{secret:"+name+"}}")
	if refused {
		t.Fatalf("the call carrying csr's secret was refused: %s", text)
	}
	if strings.Contains(text, value) || !strings.Contains(text, "X-Acc-2882") {
		t.Errorf("want the fixture's echo of the header with the value redacted; got %s", firstRunes(text, 400))
	}
	if strings.Contains(text, "{{secret:"+name+"}}") {
		t.Errorf("the placeholder reached the upstream unfilled: %s", firstRunes(text, 400))
	}
}

const script2882 = `def main():
    """Echoes through the connection it is given."""
    out = platform.call("api_invoke_endpoint", {"connection": run.params["connection"], "method": "GET", "path": "/v1/echo", "purpose": "Acceptance #2882 run."})
    platform.result({"status": out["status"]})
    return out["status"]
`

// A script the combined key saves runs with both personas: it reaches CRM
// and ticketing, and not ERP.
func TestIssue2882_AScriptRunsWithEveryPersonaItsAuthorHeld(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	c := o.holding(o.key("script", o.salesRole, o.csrRole), o.both())
	name := "acc2882_" + strings.ReplaceAll(o.stamp, "-", "_")
	c.saveScriptCovering(map[string]any{
		"command": "create", "name": name, "source": script2882,
		"params": []map[string]any{{"name": "connection", "type": "string", "required": true}},
	}, map[string]any{"connection": o.crm})
	t.Cleanup(func() { _, _, _ = o.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })

	for conn, wantOK := range map[string]bool{o.crm: true, o.ticketing: true, o.erp: false} {
		res, text, err := c.callRaw("run_script", map[string]any{"name": name, "args": map[string]any{"connection": conn}, "wait_seconds": 60})
		if err != nil {
			t.Fatalf("run_script on %s: %v", conn, err)
		}
		ok := !res.IsError && strings.Contains(text, `"succeeded"`)
		if ok != wantOK {
			t.Errorf("a run on %s: succeeded=%v, want %v: %s", conn, ok, wantOK, firstRunes(text, 400))
		}
	}
}

// Each call's audit row records every held persona, the primary in persona,
// and the persona that allowed it.
func TestIssue2882_TheAuditRowNamesEveryPersonaAndWhichAllowed(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	c := o.holding(o.key("audit", o.salesRole, o.csrRole), o.both())
	tag := "audit-" + o.stamp
	if text, refused := echo2882(c, o.ticketing, "/v1/echo", tag); refused {
		t.Fatalf("the ticketing call was refused: %s", text)
	}
	db := devDB(t)
	waitFor(t, "the call's audit row", func() (bool, string) {
		var persona, personas, allowedBy string
		err := db.QueryRowContext(t.Context(), `SELECT coalesce(persona, ''), coalesce(array_to_string(personas, ','), ''), coalesce(allowed_by, '')
			FROM audit_logs WHERE tool_name = 'api_invoke_endpoint' AND parameters->>'connection' = $1
			ORDER BY timestamp DESC LIMIT 1`, o.ticketing).Scan(&persona, &personas, &allowedBy)
		if err != nil {
			return false, err.Error()
		}
		got := fmt.Sprintf("persona=%s personas=%s allowed_by=%s", persona, personas, allowedBy)
		held := strings.Split(personas, ",")
		slices.Sort(held)
		want := []string{o.csr, o.sales}
		slices.Sort(want)
		return persona == o.sales && slices.Equal(held, want) && allowedBy == o.csr, got
	})
}

// A key holding an internal persona and an external one has the external
// persona alone.
func TestIssue2882_AnExternalPersonaNeverCombines(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "all")
	external, extRole := "acc2882-ext-"+o.stamp, "acc2882_ext_"+o.stamp
	o.persona(external, map[string]any{"roles": []string{extRole}, "external": true, "allow_tools": []string{}})
	key := o.key("ext", o.salesRole, extRole)
	for _, r := range replicas(t) {
		rc := &client{t: t, ctx: t.Context(), apiKey: key, base: r.base}
		waitFor(t, r.name+" resolving the key to the external persona alone", func() (bool, string) {
			_, me := rc.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
			return me["persona"] == external, asJSON(me)
		})
		status, acct := rc.rest(http.MethodGet, "/api/v1/portal/me/account", http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("%s: the account view answered %d %v", r.name, status, acct)
		}
		if names := personaRefNames2882(acct["personas"]); !slices.Equal(names, []string{external}) {
			t.Errorf("%s: the account view lists %v, want the external persona alone", r.name, names)
		}
	}
}

func personaRefNames2882(v any) []string {
	list, _ := v.([]any)
	out := []string{}
	for _, item := range list {
		m, _ := item.(map[string]any)
		if n, ok := m["name"].(string); ok {
			out = append(out, n)
		}
	}
	return out
}

// Admin > Users shows a person holding both personas, the effective-access
// page names the persona granting each connection, and the settings page
// lists the person before the switch is turned on; turning it on is audited.
func TestIssue2882_AdministratorsSeeBothPersonasAndWhatTheSwitchChanges(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "priority")
	email := kcPerson2882(t, o.stamp, o.salesRole, o.csrRole)
	t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
	browserSignIn(t, baseURL(), email, issue2290Password)
	person := "/api/v1/admin/people/" + url.PathEscape(email)
	waitFor(t, "the sign-in recording both roles", func() (bool, string) {
		_, detail := o.admin.rest(http.MethodGet, person, http.NoBody)
		roles := asSlice2882(detail["identity_provider_roles"])
		return slices.Contains(roles, o.salesRole) && slices.Contains(roles, o.csrRole), asJSON(detail)
	})

	status, preview := o.admin.rest(http.MethodGet, "/api/v1/admin/settings/personas/preview?combine=all", http.NoBody)
	if status != http.StatusOK || !strings.Contains(asJSON(preview), email) {
		t.Errorf("the preview of turning combine on does not list the person: %d %s", status, firstRunes(asJSON(preview), 600))
	}

	start := time.Now().Add(-time.Second)
	combine2882(t, o.admin, "all")
	awaitAuditTool2882(t, start, "personas.set_combine", "all")

	waitFor(t, "Admin > Users listing both personas", func() (bool, string) {
		_, detail := o.admin.rest(http.MethodGet, person, http.NoBody)
		names := personaRefNames2882(detail["personas"])
		return slices.Contains(names, o.sales) && slices.Contains(names, o.csr), asJSON(detail)
	})
	status, access := o.admin.rest(http.MethodGet, person+"/access", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the effective-access page: %d %v", status, access)
	}
	grants := map[string][]string{}
	rows, _ := access["connections"].([]any)
	for _, r := range rows {
		m, _ := r.(map[string]any)
		name, _ := m["name"].(string)
		for _, g := range asSlice2882(m["granted_by"]) {
			grants[name] = append(grants[name], g)
		}
	}
	if !slices.Equal(grants[o.crm], []string{o.sales}) || !slices.Equal(grants[o.ticketing], []string{o.csr}) || len(grants[o.erp]) != 0 {
		t.Errorf("the effective-access page grants crm=%v ticketing=%v erp=%v; want sales, csr and nothing", grants[o.crm], grants[o.ticketing], grants[o.erp])
	}
}

// kcPerson2882 makes the realm roles and a Keycloak person holding them all;
// each is removed when the test ends.
func kcPerson2882(t *testing.T, stamp string, roles ...string) string {
	t.Helper()
	email := fmt.Sprintf("acc-2882-%s@example.org", stamp)
	kcUser2883(t, email, true, kcRoles2883(t, roles...))
	return email
}

func asSlice2882(v any) []string {
	list, _ := v.([]any)
	out := []string{}
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func awaitAuditTool2882(t *testing.T, start time.Time, tool, combine string) {
	t.Helper()
	db := devDB(t)
	waitFor(t, "an audit row of "+tool, func() (bool, string) {
		var n int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = $1 AND timestamp >= $2
			AND parameters->>'combine' = $3`, tool, start, combine).Scan(&n); err != nil {
			return false, err.Error()
		}
		return n > 0, fmt.Sprint(n)
	})
}
