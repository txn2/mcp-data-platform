//go:build integration

package acceptance

// Acceptance for #2269: personas assigned in the platform, people added
// before they sign in, and No access.
//
// Each criterion signs people in through the dev stack's Keycloak. sales and
// csr are the personas #2882's criteria use (org2882): sales reaches the CRM
// connection and csr the ticketing one. The last-administrator rule needs a
// deployment where one person holds the admin persona, so that criterion
// starts a platform of its own on a fresh database.
//
// Wire forms: the admin REST bodies are JSON objects: a person with email,
// first_name, last_name and personas; personas with personas, an array of
// strings; the personas setting with combine; an API key with name and
// user_email, and with name, roles and expires_in. No access and Return to
// identity provider roles carry no body. api_invoke_endpoint takes
// connection, method, path and purpose strings and headers an object;
// manage_script takes command, name and source strings and params an array
// of objects; run_script takes name a string, args an object and
// wait_seconds a number; platform_info takes no arguments. People sign in
// through the portal's browser sign-in and the token endpoint's password
// grant, whose id_token an MCP client presents.

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// person2269 is one Keycloak person of org2882's personas.
type person2269 struct {
	o     *org2882
	email string
}

// kcPerson2269 makes a Keycloak person holding roles (verified unless
// unverified is set); the person's directory row goes when the test ends.
func (o *org2882) kcPerson2269(label string, verified bool, roles ...string) *person2269 {
	o.t.Helper()
	email := fmt.Sprintf("acc-2269-%s-%s@example.org", label, o.stamp)
	reps := []any{}
	if len(roles) > 0 {
		reps = kcRoles2883(o.t, roles...)
	}
	kcUser2883(o.t, email, verified, reps)
	o.t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
	return &person2269{o: o, email: email}
}

func (p *person2269) path(rest string) string {
	return "/api/v1/admin/people/" + url.PathEscape(p.email) + rest
}

// persona is the persona the portal resolves s to.
func persona2269(t *testing.T, s externalSession) string {
	t.Helper()
	_, me := s.do(t, http.MethodGet, "/api/v1/portal/me", nil)
	name, _ := me["persona"].(string)
	return name
}

// awaitPersona waits until s's next request resolves to want, on the same
// session: no new sign-in.
func awaitPersona2269(t *testing.T, s externalSession, want string) {
	t.Helper()
	waitFor(t, s.email+" resolving to "+want+" with no new sign-in", func() (bool, string) {
		got := persona2269(t, s)
		return got == want, got
	})
}

func (o *org2882) reaches2269(c *client, crm, ticketing bool) {
	o.t.Helper()
	for conn, want := range map[string]bool{o.crm: crm, o.ticketing: ticketing} {
		text, refused := echo2882(c, conn, "/v1/echo", "2269")
		if refused == want {
			o.t.Errorf("a call on %s: refused=%v, want reached=%v: %s", conn, refused, want, firstRunes(text, 300))
		}
	}
}

func (o *org2882) assign2269(p *person2269, personas ...string) {
	o.t.Helper()
	if status, out := o.admin.rest(http.MethodPut, p.path("/personas"), jsonBody(o.t, map[string]any{"personas": personas})); status != http.StatusOK {
		o.t.Fatalf("assigning %v to %s: %d %v", personas, p.email, status, out)
	}
}

// awaitAudit2269 waits for an audit row of tool by the administrator naming
// the person, whose parameters hold each of has.
func awaitAudit2269(t *testing.T, start time.Time, tool, email string, has ...string) {
	t.Helper()
	db := devDB(t)
	waitFor(t, "an audit row of "+tool+" for "+email, func() (bool, string) {
		var params, user string
		err := db.QueryRowContext(t.Context(), `SELECT parameters::text, coalesce(user_id, '') FROM audit_logs
			WHERE tool_name = $1 AND parameters->>'person' = $2 AND timestamp >= $3 ORDER BY timestamp DESC LIMIT 1`,
			tool, email, start).Scan(&params, &user)
		if err != nil {
			return false, err.Error()
		}
		for _, h := range has {
			if !strings.Contains(params, h) {
				return false, params
			}
		}
		return user != "", user + " " + params
	})
}

// An identity-provider person keeps their roles' persona; an assignment
// replaces it on the next request, two assigned personas combine whatever
// personas.combine says, and returning to identity provider roles gives the
// roles' persona back. Each change is audited, and Admin > Users shows the
// source and what the roles would grant.
func TestIssue2269_AnAssignmentReplacesTheRolesUntilItIsReturned(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "priority")
	p := o.kcPerson2269("assign", true, o.salesRole)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.sales)
	c := connectAs(t, s.idToken)
	o.reaches2269(c, true, false)

	start := time.Now().Add(-time.Second)
	o.assign2269(p, o.csr)
	awaitPersona2269(t, s, o.csr)
	o.reaches2269(c, false, true)
	awaitAudit2269(t, start, "people.assign_personas", p.email, o.csr)

	_, detail := o.admin.rest(http.MethodGet, p.path(""), http.NoBody)
	if detail["source"] != "assigned" || !slices.Equal(personaRefNames2882(detail["identity_provider_personas"]), []string{o.sales}) {
		t.Errorf("Admin > Users shows source %v and identity provider personas %v; want assigned, and %s from the roles",
			detail["source"], personaRefNames2882(detail["identity_provider_personas"]), o.sales)
	}
	_, list := o.admin.rest(http.MethodGet, "/api/v1/admin/people?filter=assigned&q="+url.QueryEscape(p.email), http.NoBody)
	if raw := asJSON(list); !strings.Contains(raw, p.email) || !strings.Contains(raw, o.csr) {
		t.Errorf("the Assigned list does not show the person with csr: %s", firstRunes(raw, 500))
	}

	o.assign2269(p, o.csr, o.sales)
	awaitPersona2269(t, s, o.both())
	o.reaches2269(c, true, true)

	start = time.Now().Add(-time.Second)
	if status, out := o.admin.rest(http.MethodDelete, p.path("/personas"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("returning to identity provider roles: %d %v", status, out)
	}
	awaitPersona2269(t, s, o.sales)
	o.reaches2269(c, true, false)
	awaitAudit2269(t, start, "people.return_to_identity_provider", p.email)
}

// A person added with personas before signing in lands on them at the first
// sign-in and leaves Not signed in yet; an address whose email_verified is
// false gets no assigned persona on either path.
func TestIssue2269_APersonAddedBeforeSigningInLandsOnTheirPersonas(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("early", true)
	start := time.Now().Add(-time.Second)
	if status, out := o.admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": p.email, "first_name": "Early", "last_name": "Bird", "personas": []string{o.csr},
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding the person: %d %v", status, out)
	}
	awaitAudit2269(t, start, "people.add", p.email, o.csr)
	notSignedIn := func() string {
		_, list := o.admin.rest(http.MethodGet, "/api/v1/admin/people?filter=not_signed_in&q="+url.QueryEscape(p.email), http.NoBody)
		return asJSON(list)
	}
	if !strings.Contains(notSignedIn(), p.email) {
		t.Errorf("Not signed in yet does not list the person added: %s", firstRunes(notSignedIn(), 400))
	}
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.csr)
	waitFor(t, "the person leaving Not signed in yet", func() (bool, string) {
		raw := notSignedIn()
		return !strings.Contains(raw, p.email), raw
	})

	unverified := o.kcPerson2269("unverified", false)
	if status, out := o.admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": unverified.email, "first_name": "Not", "last_name": "Verified", "personas": []string{o.csr},
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding the unverified person: %d %v", status, out)
	}
	token := issue1759SignIn(t, unverified.email, issue2290Password)
	if _, me := me2883(t, token); me["persona"] == o.csr {
		t.Errorf("a bearer token with email_verified false reached the assigned persona: %v", me)
	}
	hc := browserSignIn(t, baseURL(), unverified.email, issue2290Password)
	browser := externalSession{hc: hc, email: unverified.email}
	if got := persona2269(t, browser); got == o.csr {
		t.Errorf("a browser session with email_verified false reached the assigned persona %s", got)
	}
}

// A key bound to a managed person reaches the assigned persona; a service
// key keeps the roles it was given.
func TestIssue2269_ABoundKeyFollowsTheAssignmentAndAServiceKeyDoesNot(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("key", true, o.salesRole)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.sales)
	awaitSignInRecorded(t, p.email)
	o.assign2269(p, o.csr)
	awaitPersona2269(t, s, o.csr)

	name := "acc2269-bound-" + o.stamp
	status, key := o.admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": name, "user_email": p.email}))
	if status != http.StatusCreated {
		t.Fatalf("issuing a key for %s: %d %v", p.email, status, key)
	}
	t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	bound := o.holding(fmt.Sprint(key["key"]), o.csr)
	o.reaches2269(bound, false, true)

	service := o.holding(o.key("service", o.salesRole), o.sales)
	o.reaches2269(service, true, false)
}

// A managed person's script runs with the personas assigned when it was
// saved; after the assignment changes, a new version runs with the new ones.
func TestIssue2269_AScriptRunsWithThePersonasAssignedAtItsSave(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("script", true)
	if status, out := o.admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": p.email, "first_name": "Script", "last_name": "Author", "personas": []string{o.csr},
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding the person: %d %v", status, out)
	}
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.csr)
	c := connectAs(t, s.idToken)
	name := "acc2269_" + strings.ReplaceAll(o.stamp, "-", "_")
	params := []map[string]any{{"name": "connection", "type": "string", "required": true}}
	c.saveScriptCovering(map[string]any{"command": "create", "name": name, "source": script2882, "params": params},
		map[string]any{"connection": o.ticketing})
	t.Cleanup(func() { _, _, _ = o.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	run := func(conn string) bool {
		res, text, err := c.callRaw("run_script", map[string]any{"name": name, "args": map[string]any{"connection": conn}, "wait_seconds": 60})
		return err == nil && !res.IsError && strings.Contains(text, `"succeeded"`)
	}
	if !run(o.ticketing) || run(o.crm) {
		t.Errorf("the version saved under csr: ticketing=%v crm=%v, want true and false", run(o.ticketing), run(o.crm))
	}

	o.assign2269(p, o.sales)
	awaitPersona2269(t, s, o.sales)
	if !run(o.ticketing) {
		t.Error("the version saved under csr stopped reaching ticketing when the assignment changed")
	}
	c.saveEdit(map[string]any{
		"command": "update", "name": name, "params": params,
		"source": strings.Replace(script2882, "Echoes through", "Echoes once through", 1),
	}, map[string]any{"connection": o.crm})
	if !run(o.crm) || run(o.ticketing) {
		t.Errorf("the version saved under sales: crm=%v ticketing=%v, want true and false", run(o.crm), run(o.ticketing))
	}
}

// No access refuses the person's next request, on the browser session and an
// agent's token, until an administrator clears it; both changes are audited.
func TestIssue2269_NoAccessRefusesThePersonUntilCleared(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("noaccess", true, o.salesRole)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.sales)
	c := connectAs(t, s.idToken)

	start := time.Now().Add(-time.Second)
	if status, out := o.admin.rest(http.MethodPut, p.path("/no-access"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("setting No access: %d %v", status, out)
	}
	awaitPersona2269(t, s, "")
	if text, refused := echo2882(c, o.crm, "/v1/echo", "noaccess"); !refused {
		t.Errorf("an agent's call under No access was answered: %s", firstRunes(text, 300))
	}
	awaitAudit2269(t, start, "people.set_no_access", p.email)

	start = time.Now().Add(-time.Second)
	if status, out := o.admin.rest(http.MethodDelete, p.path("/no-access"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("clearing No access: %d %v", status, out)
	}
	awaitPersona2269(t, s, o.sales)
	// No access is refused at the MCP endpoint (#2888), which ends the session
	// that met it; once it is cleared the person connects again. Three
	// answered initializes in a row: the proxy alternates replicas, and each
	// must have read the clear.
	answered := 0
	waitFor(t, "the person's initialize answered on every replica once No access is cleared", func() (bool, string) {
		code, _, body := initialize2888(t, s.idToken)
		if code != http.StatusOK {
			answered = 0
			return false, fmt.Sprintf("%d %s", code, firstRunes(body, 200))
		}
		answered++
		return answered >= 3, fmt.Sprintf("%d answered", answered)
	})
	o.reaches2269(connectAs(t, s.idToken), true, false)
	awaitAudit2269(t, start, "people.clear_no_access", p.email)
}

const config2269 = `
server:
  name: acceptance-2269
  transport: http
  address: "%%s"
auth:
  api_keys:
    enabled: true
    keys:
      - key: "acceptance-2269-key"
        name: "acceptance"
        roles: ["admin"]
admin:
  enabled: true
  persona: admin
personas:
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
  viewer:
    display_name: "Viewer"
    roles: ["viewer"]
    tools:
      allow: ["search"]
    connections:
      allow: []
database:
  dsn: "%s"
scripts:
  worker:
    enabled: false
notifications:
  enabled: false
thumbnails:
  enabled: false
`

// Taking the admin persona from the only person who holds it is refused, on
// a deployment of its own where that person is the only one.
func TestIssue2269_TheLastAdministratorKeepsTheAdminPersona(t *testing.T) {
	db := fmt.Sprintf("acceptance_2269_%d", time.Now().UnixNano())
	devPSQL(t, "mcp_platform", "CREATE DATABASE "+db)
	t.Cleanup(func() { devPSQL(t, "mcp_platform", "DROP DATABASE IF EXISTS "+db+" WITH (FORCE)") })
	dsn := "postgres://platform:platform_secret@localhost:" + devPostgresPort() + "/" + db + "?sslmode=disable"
	proc := startPlatform(t, fmt.Sprintf(config2269, dsn))
	proc.serving(t, 3*time.Minute)
	admin := &client{t: t, ctx: t.Context(), apiKey: "acceptance-2269-key", base: proc.base}

	email := "only-admin@example.org"
	if status, out := admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": email, "first_name": "Only", "last_name": "Admin", "personas": []string{"admin"},
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding the only administrator: %d %v", status, out)
	}
	person := "/api/v1/admin/people/" + url.PathEscape(email)
	status, out := admin.rest(http.MethodPut, person+"/personas", jsonBody(t, map[string]any{"personas": []string{"viewer"}}))
	if status != http.StatusConflict || out["code"] != "last_administrator" {
		t.Errorf("taking admin from the only person holding it answered %d %v, want 409 last_administrator", status, out)
	}
	if status, out := admin.rest(http.MethodPut, person+"/no-access", http.NoBody); status != http.StatusConflict {
		t.Errorf("setting No access on the only administrator answered %d %v, want 409", status, out)
	}

	second := "second-admin@example.org"
	if status, out := admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
		"email": second, "first_name": "Second", "last_name": "Admin", "personas": []string{"admin"},
	})); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("adding a second administrator: %d %v", status, out)
	}
	if status, out := admin.rest(http.MethodPut, person+"/personas", jsonBody(t, map[string]any{"personas": []string{"viewer"}})); status != http.StatusOK {
		t.Errorf("with a second administrator, changing the first answered %d %v, want 200", status, out)
	}
}
