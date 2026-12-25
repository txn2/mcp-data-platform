//go:build integration

package acceptance

// Acceptance for #3561: a persona assigned in the platform is added to what a
// person's identity provider roles grant. It replaced them before, and a
// sign-in whose address was not verified was left with nothing.
//
// Each criterion signs a Keycloak person in with sales' role and assigns csr
// (org2882's personas). sales lists trino_browse and reaches the CRM
// connection; csr lists memory_manage and reaches the ticketing one; both
// list search and neither lists notify.
//
// Wire forms: a persona assignment is a JSON object with personas, an array
// of strings; removing the assignments, setting No access and clearing it
// carry no body; a key is a JSON object with name and description strings,
// or with name and user_email. api_invoke_endpoint takes connection, method,
// path and purpose strings and headers an object; search takes intent and
// purpose strings and sources an array of strings. platform_info takes no
// arguments. People sign in through the portal's browser sign-in and the
// token endpoint's password grant, whose id_token an MCP client presents.

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	onlySales3561 = "trino_browse"
	onlyCSR3561   = "memory_manage"
)

// lists3561 checks which of the tools one persona alone allows c is listed,
// and what each answers when called: a tool that is not listed is refused by
// the persona filter.
func lists3561(t *testing.T, c *client, sales, csr bool) {
	t.Helper()
	names := toolNames2882(c)
	for tool, want := range map[string]bool{onlySales3561: sales, onlyCSR3561: csr} {
		if got := slices.Contains(names, tool); got != want {
			t.Errorf("tools/list holds %s: %v, want %v (%d tools)", tool, got, want, len(names))
		}
		args := map[string]any{"command": "list"}
		if tool == onlySales3561 {
			args = map[string]any{}
		}
		_, text := personaRefused(c, tool, args)
		// The tool is allowed when the refusal is about the connection it
		// would have read, which sales does not allow.
		if refused := strings.Contains(text, "tool not allowed for"); refused == want {
			t.Errorf("calling %s: the tool refused=%v, want %v: %s", tool, refused, !want, firstRunes(text, 300))
		}
	}
	if !slices.Contains(names, "search") {
		t.Errorf("tools/list does not hold search, which every persona here allows (%d tools)", len(names))
	}
}

// found3561 reports whether search's tools source names tool to c.
func found3561(t *testing.T, c *client, tool, intent string) bool {
	t.Helper()
	out := c.call("search", map[string]any{
		"intent": intent, "sources": []string{"tools"}, "purpose": "Acceptance #3561: which tool fits this task.",
	})
	return strings.Contains(asJSON(out), `"`+tool+`"`)
}

// detail3561 is what an administrator reads about the person.
func (p *person2269) detail3561() map[string]any {
	p.o.t.Helper()
	status, detail := p.o.admin.rest(http.MethodGet, p.path(""), http.NoBody)
	if status != http.StatusOK {
		p.o.t.Fatalf("reading %s: %d %v", p.email, status, detail)
	}
	return detail
}

// actsUnverified3561 goes on with the address the platform gives a person whose
// own is stated as not verified. What names their own address reaches nobody
// who signs in this way.
func (p *person2269) actsUnverified3561(s externalSession) {
	p.o.t.Helper()
	_, me := s.do(p.o.t, http.MethodGet, "/api/v1/portal/me", nil)
	own, _ := me["email"].(string)
	if own == p.email && me["unverified_email"] == nil {
		// Refused for want of a persona: they are told the address they signed
		// in with, and only the list of people holds the one they act as.
		known := strings.NewReplacer("@", ".", "-", ".").Replace(p.email)
		known = known[:min(len(known), 36)]
		waitFor(p.o.t, "their row in the list of people", func() (bool, string) {
			_, list := p.o.admin.rest(http.MethodGet, "/api/v1/admin/people?q="+url.QueryEscape(known), http.NoBody)
			for _, row := range rows(p.o.t, list, "people") {
				own = asString(row["email"])
			}
			return own != p.email, own
		})
	}
	if own == p.email || !strings.HasSuffix(own, "@unverified.local") {
		p.o.t.Fatalf("a person whose address %s is not verified acts as %q", p.email, own)
	}
	p.email = own
	p.o.t.Cleanup(func() { p.o.admin.rest(http.MethodDelete, "/api/v1/admin/users/"+own, http.NoBody) })
}

// row3561 is the person's row in the list of people.
func (p *person2269) row3561() map[string]any {
	p.o.t.Helper()
	_, list := p.o.admin.rest(http.MethodGet, "/api/v1/admin/people?q="+url.QueryEscape(p.email), http.NoBody)
	rows, _ := list["people"].([]any)
	if len(rows) != 1 {
		p.o.t.Fatalf("the list of people holds %d rows for %s, want 1", len(rows), p.email)
	}
	row, _ := rows[0].(map[string]any)
	return row
}

// awaitVerified3561 waits for the directory to hold what the sign-in said of
// the address: the row is written in the background.
func (p *person2269) awaitVerified3561(want bool) {
	p.o.t.Helper()
	waitFor(p.o.t, fmt.Sprintf("%s recorded with email_verified %v", p.email, want), func() (bool, string) {
		got := p.detail3561()["email_verified"]
		return got == want, fmt.Sprint(got)
	})
}

// A verified person lists, calls and searches the tools of the persona their
// role gives and of the one assigned to them, on the same session; the
// portal, their page in Admin > Users, the list and Effective access name
// both and where each came from. Removing the assigned persona leaves them
// what their identity provider grants.
func TestIssue3561_AnAssignedPersonaIsAddedToTheRoles(t *testing.T) {
	o := newOrg2882(t)
	combine2882(t, o.admin, "priority")
	p := o.kcPerson2269("adds", true, o.salesRole)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.sales)
	p.awaitVerified3561(true)
	c := connectAs(t, s.idToken)
	lists3561(t, c, true, false)

	o.assign2269(p, o.csr)
	awaitPersona2269(t, s, o.both())
	lists3561(t, c, true, true)
	lists3561(t, connectAs(t, s.idToken), true, true)
	o.reaches2269(c, true, true)
	if !found3561(t, c, onlySales3561, "browse the catalogs, schemas and tables of the warehouse") ||
		!found3561(t, c, onlyCSR3561, "list and manage stored memories") {
		t.Error("search's tools source does not name both personas' tools")
	}

	detail, row := p.detail3561(), p.row3561()
	for where, view := range map[string]map[string]any{"their page": detail, "the list": row} {
		for field, want := range map[string][]string{
			"personas": {o.sales, o.csr}, "assigned_personas": {o.csr}, "identity_provider_personas": {o.sales},
		} {
			if got := personaRefNames2882(view[field]); !slices.Equal(got, want) {
				t.Errorf("%s shows %s %v, want %v", where, field, got, want)
			}
		}
		if view["source"] != "assigned" || view["email_verified"] != true {
			t.Errorf("%s shows source %v and email_verified %v", where, view["source"], view["email_verified"])
		}
	}
	rows, _ := detail["persona_assignments"].([]any)
	if len(rows) != 1 {
		t.Fatalf("their page lists %d assignments, want 1: %v", len(rows), detail["persona_assignments"])
	}
	if a, _ := rows[0].(map[string]any); a["persona"] != o.csr || a["assigned_by"] == "" || a["assigned_at"] == nil {
		t.Errorf("the assignment reads %v; want %s with who assigned it and when", a, o.csr)
	}
	_, access := o.admin.rest(http.MethodGet, p.path("/access"), http.NoBody)
	if got := personaRefNames2882(access["personas"]); !slices.Equal(got, []string{o.sales, o.csr}) {
		t.Errorf("Effective access reads %v, want both", got)
	}
	_, acct := s.do(t, http.MethodGet, "/api/v1/portal/me/account", nil)
	if got := personaRefNames2882(acct["personas"]); !slices.Equal(got, []string{o.sales, o.csr}) || acct["source"] != "assigned" {
		t.Errorf("the person's own account reads %v from %v, want both, with one assigned", got, acct["source"])
	}
	for _, name := range []string{o.sales, o.csr} {
		_, held := o.admin.rest(http.MethodGet, "/api/v1/admin/personas/"+name+"/people", http.NoBody)
		assigned := strings.Contains(asJSON(held["assigned"]), p.email)
		if signedIn, _ := held["signed_in_with"].(float64); assigned != (name == o.csr) || (signedIn == 1) != (name == o.sales) {
			t.Errorf("the people of %s read %v; want the person under the source that gives it", name, held)
		}
	}

	if status, out := o.admin.rest(http.MethodDelete, p.path("/personas"), http.NoBody); status != http.StatusOK {
		t.Fatalf("removing the assigned personas: %d %v", status, out)
	}
	awaitPersona2269(t, s, o.sales)
	lists3561(t, c, true, false)
	if got := p.detail3561()["source"]; got != "identity_provider" {
		t.Errorf("after the removal their page shows source %v", got)
	}
}

// A person whose identity provider says the address is not verified keeps
// what their role grants and gains nothing assigned, persona or role, on the
// portal and as an agent; their page says the assignment does not apply. A
// key they issue themselves gains nothing assigned either.
func TestIssue3561_AnUnverifiedPersonKeepsTheirRolesAndGainsNothing(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("unverified", false, o.salesRole)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.sales)
	p.actsUnverified3561(s)
	p.awaitVerified3561(false)
	o.assign2269(p, o.csr)
	if status, out := o.admin.rest(http.MethodPost, p.path("/roles"), jsonBody(t, map[string]any{"role": o.csrRole})); status != http.StatusOK {
		t.Fatalf("assigning the role: %d %v", status, out)
	}
	for _, r := range replicas(t) {
		waitFor(t, r.name+" holding the assignment", func() (bool, string) {
			rc := &client{t: t, ctx: t.Context(), apiKey: devAPIKey(), base: r.base}
			_, detail := rc.rest(http.MethodGet, p.path(""), http.NoBody)
			got := personaRefNames2882(detail["assigned_personas"])
			return slices.Equal(got, []string{o.csr}), fmt.Sprint(got)
		})
	}

	if got := persona2269(t, s); got != o.sales {
		t.Errorf("the portal session resolves to %s, want %s alone", got, o.sales)
	}
	c := connectAs(t, s.idToken)
	lists3561(t, c, true, false)
	o.reaches2269(c, true, false)
	if roles := meRoles2902(t, c); slices.Contains(roles, o.csrRole) || strings.Contains(strings.Join(roles, " "), "platform-persona:") {
		t.Errorf("an unverified sign-in presents something assigned: %v", roles)
	}
	if found3561(t, c, onlyCSR3561, "list and manage stored memories") {
		t.Errorf("search's tools source names %s, which only the assigned persona allows", onlyCSR3561)
	}

	detail := p.detail3561()
	if got := personaRefNames2882(detail["personas"]); !slices.Equal(got, []string{o.sales}) || detail["email_verified"] != false ||
		!slices.Equal(personaRefNames2882(detail["assigned_personas"]), []string{o.csr}) {
		t.Errorf("their page reads personas %v, assigned %v, email_verified %v; want %s held, %s assigned and not verified",
			got, detail["assigned_personas"], detail["email_verified"], o.sales, o.csr)
	}

	key := issue1759CreateOwn(t, s, issue1759Name("3561-unverified"))
	own := o.holding(key, o.sales)
	lists3561(t, own, true, false)
	o.reaches2269(own, true, false)
}

// An unverified person whose roles map to no persona reaches none, whatever
// is assigned.
func TestIssue3561_AnUnverifiedPersonWithNoRolesReachesNothing(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("noroles", false)
	if status, out := o.admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{"email": p.email, "personas": []string{o.csr}})); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("adding the person: %d %v", status, out)
	}
	s := signIn2290(t, p.email)
	p.actsUnverified3561(s)
	p.awaitVerified3561(false)
	if got := persona2269(t, s); got != "" {
		t.Errorf("the portal resolves them to %s, want no persona", got)
	}
	if names := toolNames2888(t, s.idToken); len(names) != 0 {
		t.Errorf("they list %d tools, want none: %v", len(names), names)
	}
	if got := personaRefNames2882(p.detail3561()["personas"]); len(got) != 0 {
		t.Errorf("their page shows the personas %v, want none", got)
	}
}

// kcHolding3561 is kcPerson2269 for a second person holding the same roles:
// the realm has each once.
func (o *org2882) kcHolding3561(label string, verified bool, roles []any) *person2269 {
	o.t.Helper()
	email := fmt.Sprintf("acc-3561-%s-%s@example.org", label, o.stamp)
	kcUser2883(o.t, email, verified, roles)
	o.t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
	return &person2269{o: o, email: email}
}

// No access refuses MCP with a persona assigned and without one, and is not
// undone by assigning another.
func TestIssue3561_NoAccessHoldsWithAndWithoutAnAssignment(t *testing.T) {
	o := newOrg2882(t)
	inSales := kcRoles2883(t, o.salesRole)
	for _, assigned := range []bool{false, true} {
		p := o.kcHolding3561(fmt.Sprintf("blocked-%v", assigned), true, inSales)
		s := signIn2290(t, p.email)
		awaitPersona2269(t, s, o.sales)
		if assigned {
			o.assign2269(p, o.csr)
			awaitPersona2269(t, s, o.both())
		}
		if status, out := o.admin.rest(http.MethodPut, p.path("/no-access"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
			t.Fatalf("setting No access: %d %v", status, out)
		}
		awaitPersona2269(t, s, "")
		if code, _, body := initialize2888(t, s.idToken); code != http.StatusForbidden || !strings.Contains(body, "No access") {
			t.Errorf("assigned=%v: No access connects to MCP: %d %s", assigned, code, body)
		}
		if got := p.detail3561(); got["source"] != "no_access" || len(personaRefNames2882(got["personas"])) != 0 {
			t.Errorf("assigned=%v: their page reads %v holding %v", assigned, got["source"], got["personas"])
		}
	}
}

// The person's page and the dialog say the rule: which persona came from
// where, that assigned personas are added, and that they do not apply while
// the address is not verified (ui/e2e/people-personas, in a browser).
func TestIssue3561_ThePageSaysWhereEachPersonaCameFrom(t *testing.T) {
	o := newOrg2882(t)
	inSales := kcRoles2883(t, o.salesRole)
	verified := o.kcHolding3561("page", true, inSales)
	unverified := o.kcHolding3561("pagenot", false, inSales)
	for p, v := range map[*person2269]bool{verified: true, unverified: false} {
		s := signIn2290(t, p.email)
		if !v {
			p.actsUnverified3561(s)
		}
		p.awaitVerified3561(v)
	}
	o.assign2269(unverified, o.csr)

	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/people-personas/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "PEOPLE_BASE_URL="+baseURL(), "PEOPLE_API_KEY="+devAPIKey(),
		"PEOPLE_VERIFIED="+verified.email, "PEOPLE_UNVERIFIED="+unverified.email,
		"PEOPLE_ROLE="+o.salesRole, "PEOPLE_FROM_ROLE=Acceptance "+o.sales, "PEOPLE_ASSIGN=Acceptance "+o.csr)
	start := time.Now().Add(-time.Second)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case failed: %v", err)
	}
	// The page saves every change of access in one way since #3485.
	awaitAccess3561(t, start, verified.email, "add_personas", o.csr)
	awaitAccess3561(t, start, verified.email, "remove_personas", o.csr)
}

// awaitAccess3561 waits for the audit row of a change of access made on a
// person's page.
func awaitAccess3561(t *testing.T, start time.Time, email, change, persona string) {
	t.Helper()
	db := devDB(t)
	waitFor(t, "an audit row of "+change+" for "+email, func() (bool, string) {
		var user string
		err := db.QueryRowContext(t.Context(), `SELECT coalesce(user_id, '') FROM audit_logs
			WHERE tool_name = 'people.change_access' AND success AND parameters->'people' ? $1 AND parameters->$2 ? $3 AND timestamp >= $4 LIMIT 1`,
			email, change, persona, start).Scan(&user)
		if err != nil {
			return false, err.Error()
		}
		return user != "", user
	})
}
