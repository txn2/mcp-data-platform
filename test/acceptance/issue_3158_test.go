//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3158: the stored secrets a project's work uses, each with
// why it is there, named to an administrator, to an application's owner for
// that application's own, and counted to everyone else on the team. The
// portal's Secrets section and the Project filter on Secrets, kept in the
// address and read back from it, are ui/src/pages/projects/
// ProjectSecrets.test.tsx and ui/src/pages/secrets/secrets.test.tsx, over the
// routes these criteria call.
//
// The threat model's sinks are each searched for the planted value, as
// written, base64, hex, URL- and JSON-escaped (forms2363): every answer, the
// refusals, the audit rows and call records written since the test began,
// search results, the project's history and the replicas' log lines.
//
// Wire forms: manage_project takes command, project, kind and item as JSON
// strings; link and unlink are sent with kind and item, and with items, a
// list of {kind, item} objects, which are every form the schema admits. The
// portal's links route takes a JSON object of two strings, and its secrets,
// item-projects and project-counts routes their parameters in the query.

// project3158 is a project led by the owner, with the peer, who owns the
// linked application, and the viewer as Members, and the secrets of its work.
type project3158 struct {
	id, app, conn                              string
	own, mail, signIn, sent, registrar, unused string
	value                                      string
	start                                      time.Time
	logs                                       map[string]int64
	admin, lead, owner, member                 *client
}

// names is every related secret's name.
func (p *project3158) names() []string {
	return []string{p.own, p.mail, p.signIn, p.sent, p.registrar}
}

// secret stores the planted value under a name of label's, sent where conns say.
func (p *project3158) secret(t *testing.T, label string, conns ...string) string {
	t.Helper()
	name := "acc3158_" + label + "_" + unique1579()
	if status := p.admin.restJSON(http.MethodPut, "/api/v1/admin/secrets/"+name, map[string]any{
		"description": "Acceptance #3158: " + label, "value": p.value, "allow_connections": conns,
	}); status != http.StatusCreated {
		t.Fatalf("storing %s answered %d", name, status)
	}
	t.Cleanup(func() { p.admin.rest(http.MethodDelete, "/api/v1/admin/secrets/"+name, http.NoBody) })
	return name
}

func newProject3158(t *testing.T) *project3158 {
	t.Helper()
	p := &project3158{
		value: `pv "3158"/` + unique1579() + `-Zq!+=&`, start: time.Now().UTC(), logs: logOffsets3116(t),
		admin: connect(t), lead: connectAs(t, keyOwner2892), owner: connectAs(t, keyPeer2892), member: connectAs(t, viewerKey2947),
	}
	// The application stores one a person entered, names one in a prod
	// variable and one as the sign-in's client secret.
	a := newApp3116(t)
	p.app, p.own = a.name, "app/"+a.name+"/payments-key"
	for _, key := range []string{keyOwner2892, keyPeer2892} {
		a.answer(t, key, map[string]any{"op": "store", "name": "payments-key", "key": p.value, "for_person": true})
	}
	p.mail, p.signIn = p.secret(t, "mail", "acc3158-elsewhere"), p.secret(t, "signin", "application_identity")
	if status := p.admin.restJSON(http.MethodPut, "/api/v1/portal/applications/"+a.name+"/variables/MAIL_TOKEN", map[string]any{"environment": "prod", "value": "{{secret:" + p.mail + "}}"}); status != http.StatusOK {
		t.Fatalf("naming a secret in a prod variable answered %d", status)
	}
	p.admin.application(map[string]any{"command": "add_environment", "application": a.name, "environment": "dev"})
	p.admin.application(map[string]any{
		"command": "set_identity_provider", "application": a.name, "environment": "dev", "issuer": issuer2878(),
		"client_id": "partner-dev", "client_secret": p.signIn, "scopes": []string{"openid", "email"}, "reason": "acceptance 3158",
	})
	p.admin.application(map[string]any{"command": "update", "application": a.name, "owner_email": emailPeer2892})

	p.conn = "acc-3158-" + unique1579()
	p.sent = p.secret(t, "sent", p.conn)
	path := "/api/v1/admin/connection-instances/api/" + p.conn
	if status := p.admin.restJSON(http.MethodPut, path, map[string]any{"description": "Acceptance #3158", "config": map[string]any{
		"base_url": issue1647FixtureURL, "connection_name": p.conn, "trust_level": "untrusted", "auth_mode": "bearer", "credential": "{{secret:" + p.sent + "}}",
	}}); !succeeded(status) {
		t.Fatalf("a connection naming a secret answered %d", status)
	}
	t.Cleanup(func() { p.admin.rest(http.MethodDelete, path, http.NoBody) })
	p.registrar, p.unused = p.secret(t, "registrar", "acc3158-registrar"), p.secret(t, "unused", "acc3158-nowhere")

	p.id = project2892(t, p.lead, "Secrets", "")
	for _, email := range []string{emailPeer2892, viewerEmail2947} {
		p.lead.call("manage_project", map[string]any{"command": "set_member", "project": p.id, "email": email, "role": "member"})
	}
	p.admin.call("manage_project", map[string]any{"command": "link", "project": p.id, "items": []any{
		map[string]any{"kind": "application", "item": a.name}, map[string]any{"kind": "connection", "item": "api/" + p.conn},
	}})
	return p
}

// path is one of the project's portal routes.
func (p *project3158) path(rest string) string { return "/api/v1/portal/projects/" + p.id + rest }

// get is the project's secrets as c reads them, through the tool for a
// persona that has it, and through the portal.
func (p *project3158) get(t *testing.T, c *client, tool bool) (named map[string]map[string]any, hidden int) {
	t.Helper()
	status, view := c.rest(http.MethodGet, p.path("/secrets"), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the project's secrets answered %d %v", status, view)
	}
	if tool {
		got := c.call("manage_project", map[string]any{"command": "get", "project": p.id})
		if asked, portal := asJSON(got["secrets"]), asJSON(view); asked != portal {
			t.Errorf("manage_project get and the portal differ:\n%s\n%s", asked, portal)
		}
	}
	p.clean(t, "the project's secrets", stringOf(view))
	named = map[string]map[string]any{}
	for _, s := range asList(view["named"]) {
		named[asString(s["name"])] = s
	}
	return named, int(number(t, view, "hidden"))
}

// why is a secret's reasons as a person reads them.
func why3158(s map[string]any) string {
	out := []string{}
	for _, r := range asList(s["reasons"]) {
		out = append(out, asString(r["text"]))
	}
	return strings.Join(out, "; ")
}

// clean fails when text holds the planted value in any form.
func (p *project3158) clean(t *testing.T, where, text string) {
	t.Helper()
	noCanary(t, where, []byte(text), map[string]string{"planted secret value": p.value})
}

// unnamed fails when text holds any of names.
func unnamed3158(t *testing.T, where, text string, names ...string) {
	t.Helper()
	for _, n := range names {
		if strings.Contains(text, n) {
			t.Errorf("%s names %s: %s", where, n, text)
		}
	}
}

// TestIssue3158_AnAdministratorSeesEachSecretAndWhy: the application's own,
// the prod variable's, the sign-in's and the linked connection's, each with
// its reason and no other; the Secrets page's filter counts the same ones and
// says which project each is in.
func TestIssue3158_AnAdministratorSeesEachSecretAndWhy(t *testing.T) {
	p := newProject3158(t)
	named, hidden := p.get(t, p.admin, true)
	want := map[string]string{
		p.own:    "Stored by the application " + p.app,
		p.mail:   "Used as MAIL_TOKEN in " + p.app + "/prod",
		p.signIn: "Client secret of the sign-in for " + p.app + "/dev",
		p.sent:   "Sent by connection " + p.conn,
	}
	if len(named) != len(want) || hidden != 0 {
		t.Fatalf("an administrator sees %d secrets and %d hidden, want exactly the four: %v", len(named), hidden, named)
	}
	for name, reason := range want {
		if got := why3158(named[name]); got != reason {
			t.Errorf("%s is there because %q, want %q", name, got, reason)
		}
	}
	own := named[p.own]
	if own["application"] != p.app || fmt.Sprint(own["people"]) != "2" {
		t.Errorf("the application's secret is not one row marked with its application and the two people who stored theirs: %v", own)
	}
	unnamed3158(t, "the application's secret", stringOf(own), emailPeer2892, devOwnerEmail)

	status, counts := p.admin.rest(http.MethodGet, "/api/v1/portal/project-counts?kind=secret", http.NoBody)
	if n := asMap(counts["counts"])[p.id]; status != http.StatusOK || fmt.Sprint(n) != "4" {
		t.Errorf("the Project filter on Secrets counts %v of the project's: %d", n, status)
	}
	status, in := p.admin.rest(http.MethodGet, "/api/v1/portal/item-projects?kind=secret&items="+p.sent+","+p.unused, http.NoBody)
	if status != http.StatusOK || !strings.Contains(stringOf(asMap(in["items"])[p.sent]), p.id) || asJSON(asMap(in["items"])[p.unused]) != "[]" {
		t.Errorf("which projects a secret is in: %d %v", status, in)
	}
}

// TestIssue3158_TheOwnerSeesTheirOwnAndTheTeamACount: the application's owner
// is named its own secret alone; a Member and the Lead are told how many; and
// nobody opens a secret the project put beside them.
func TestIssue3158_TheOwnerSeesTheirOwnAndTheTeamACount(t *testing.T) {
	p := newProject3158(t)
	named, hidden := p.get(t, p.owner, true)
	if len(named) != 1 || named[p.own] == nil || hidden != 3 {
		t.Errorf("the owner sees %v and %d more, want their application's own and 3 more", named, hidden)
	}
	unnamed3158(t, "the owner's answer", stringOf(named), p.mail, p.signIn, p.sent)
	for who, c := range map[string]*client{"the Lead": p.lead, "a Member": p.member} {
		named, hidden := p.get(t, c, c == p.lead)
		if len(named) != 0 || hidden != 4 {
			t.Errorf("%s sees %v and %d more, want a count of 4 alone", who, named, hidden)
		}
		for _, path := range []string{"/secrets?include_sub_projects=true", "", "/uses", "/items?include_sub_projects=true", "/timeline"} {
			_, out := c.rest(http.MethodGet, p.path(path), http.NoBody)
			unnamed3158(t, who+"'s "+path, stringOf(out), p.names()...)
		}
	}
	for who, c := range map[string]*client{"the owner": p.owner, "the Lead": p.lead, "a Member": p.member} {
		for _, path := range []string{"/api/v1/admin/secrets", "/api/v1/admin/secrets/" + p.sent} {
			if status, out := c.rest(http.MethodGet, path, http.NoBody); status != http.StatusForbidden && status != http.StatusUnauthorized && status != http.StatusNotFound {
				t.Errorf("%s reads %s: %d %v", who, path, status, out)
			}
		}
		for _, path := range []string{"project-counts?kind=secret", "item-projects?kind=secret&item=" + p.sent, "item-projects?kind=secret&items=" + p.sent} {
			if status, out := c.rest(http.MethodGet, "/api/v1/portal/"+path, http.NoBody); status != http.StatusForbidden {
				t.Errorf("%s is answered %s: %d %v", who, path, status, out)
			}
		}
	}
	for who, c := range map[string]*client{"the Lead": p.lead, "a Member": p.member} {
		if status, out := c.rest(http.MethodGet, "/api/v1/portal/applications/"+p.app+"/secrets", http.NoBody); status == http.StatusOK {
			t.Errorf("%s opens the application's secrets: %v", who, out)
		}
	}
	if status, _ := p.lead.rest(http.MethodDelete, "/api/v1/admin/secrets/"+p.sent, http.NoBody); succeeded(status) {
		t.Errorf("the Lead deleted a secret of the project's work: %d", status)
	}
	if status, _ := connectAs(t, keyOutsider2892).rest(http.MethodGet, p.path("/secrets"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("someone on no team is answered the project's secrets: %d", status)
	}
}

// TestIssue3158_OnlyAnAdministratorLinksASecret: an administrator links and
// unlinks one no work uses, named in kind and item and in items, through the
// tool and the portal; a Lead is refused, in words that are the same for a
// name nothing stores.
func TestIssue3158_OnlyAnAdministratorLinksASecret(t *testing.T) {
	p := newProject3158(t)
	byItem := func(command, item string) map[string]any {
		return map[string]any{"command": command, "project": p.id, "kind": "secret", "item": item}
	}
	byItems := func(command, item string) map[string]any {
		return map[string]any{"command": command, "project": p.id, "items": []any{map[string]any{"kind": "secret", "item": item}}}
	}
	forms := map[string]func(string, string) map[string]any{"kind and item": byItem, "items": byItems}
	for form, args := range forms {
		p.admin.call("manage_project", args("link", p.registrar))
		named, _ := p.get(t, p.admin, true)
		if s := named[p.registrar]; why3158(s) != "Linked by an administrator" || s["linked"] != true {
			t.Errorf("linked by %s it reads %v", form, s)
		}
		if _, hidden := p.get(t, p.member, false); hidden != 5 {
			t.Errorf("a Member counts %d once it is linked, want 5", hidden)
		}
		items := p.admin.call("manage_project", map[string]any{"command": "items", "project": p.id, "kind": "secret"})
		if !strings.Contains(stringOf(items), p.registrar) {
			t.Errorf("items kind=secret does not list it to an administrator: %v", items)
		}
		p.clean(t, "manage_project items", stringOf(items))
		_, history := p.lead.rest(http.MethodGet, p.path("/timeline"), http.NoBody)
		unnamed3158(t, "the project's history, for its Lead,", stringOf(history), p.registrar)

		p.admin.call("manage_project", args("unlink", p.registrar))
		if named, _ := p.get(t, p.admin, true); named[p.registrar] != nil {
			t.Errorf("unlinked by %s it is still there", form)
		}

		// The Lead's refusal is one sentence, whether or not there is one.
		refusals := []string{}
		for _, name := range []string{p.registrar, p.unused, "acc3158_none"} {
			for _, command := range []string{"link", "unlink"} {
				res, text, err := p.lead.callRaw("manage_project", args(command, name))
				if err != nil {
					t.Fatalf("manage_project %s: %v", command, err)
				}
				if form == "kind and item" && !res.IsError {
					t.Errorf("the Lead's %s of %s went through: %s", command, name, text)
				}
				refusals = append(refusals, strings.ReplaceAll(feedbackAsk3196.ReplaceAllString(text, ""), name, "<name>"))
			}
		}
		slices.Sort(refusals)
		if same := slices.Compact(slices.Clone(refusals)); len(same) != 1 || !strings.Contains(same[0], "only an administrator") {
			t.Errorf("the Lead's refusals by %s tell the names apart: %v", form, same)
		}
		if named, _ := p.get(t, p.admin, false); named[p.registrar] != nil || named[p.unused] != nil {
			t.Errorf("the Lead's refused link by %s is there: %v", form, named)
		}
	}

	link := func(c *client, item string) (int, string) {
		status, out := c.rest(http.MethodPost, p.path("/links"), jsonBody(t, map[string]any{"kind": "secret", "item": item}))
		return status, asJSON(out)
	}
	there, said := link(p.lead, p.registrar)
	none, saidNone := link(p.lead, "acc3158_none")
	if there != http.StatusForbidden || none != there || said != saidNone {
		t.Errorf("the portal answers the Lead %d %s for a secret there is and %d %s for one there is not", there, said, none, saidNone)
	}
	if status, out := link(p.admin, p.registrar); !succeeded(status) {
		t.Fatalf("an administrator's link in the portal answered %d %s", status, out)
	}
	if named, _ := p.get(t, p.admin, true); why3158(named[p.registrar]) != "Linked by an administrator" {
		t.Errorf("linked in the portal it is not there: %v", named)
	}
	if status, out := p.admin.rest(http.MethodGet, "/api/v1/portal/item-projects?kind=secret&item="+p.registrar, http.NoBody); !strings.Contains(stringOf(out), p.id) {
		t.Errorf("the secret's own page does not list the project: %d %v", status, out)
	}
}

// TestIssue3158_SubProjectsSecretsSayTheirProject: with sub-projects, each
// reason names the sub-project it comes through, and a Member is told no name.
func TestIssue3158_SubProjectsSecretsSayTheirProject(t *testing.T) {
	p := newProject3158(t)
	child := project2892(t, p.lead, "Secrets child", p.id)
	p.admin.call("manage_project", map[string]any{"command": "link", "project": child, "kind": "secret", "item": p.registrar})
	if named, _ := p.get(t, p.admin, true); named[p.registrar] != nil {
		t.Errorf("a sub-project's secret is listed without asking for sub-projects: %v", named)
	}
	status, view := p.admin.rest(http.MethodGet, p.path("/secrets?include_sub_projects=true"), http.NoBody)
	found := false
	for _, s := range asList(view["named"]) {
		if s["name"] == p.registrar {
			found = asString(asList(s["reasons"])[0]["project"]) == child
		}
	}
	if status != http.StatusOK || !found {
		t.Errorf("the sub-project's secret does not say its project: %d %v", status, view)
	}
	_, theirs := p.member.rest(http.MethodGet, p.path("/secrets?include_sub_projects=true"), http.NoBody)
	unnamed3158(t, "a Member's answer with sub-projects", stringOf(theirs), p.names()...)
	if fmt.Sprint(theirs["hidden"]) != "5" {
		t.Errorf("a Member counts %v with the sub-project's, want 5", theirs["hidden"])
	}
}

// TestIssue3158_NoValueReachesAnySink: after every read and refusal, the
// planted value is in no answer, audit row, call record, search result, error
// or log line; and no row of a team member's own holds a name they were not told.
func TestIssue3158_NoValueReachesAnySink(t *testing.T) {
	p := newProject3158(t)
	p.admin.call("manage_project", map[string]any{"command": "link", "project": p.id, "kind": "secret", "item": p.registrar})
	for _, c := range []*client{p.admin, p.lead, p.owner} {
		p.clean(t, "manage_project get", stringOf(c.call("manage_project", map[string]any{"command": "get", "project": p.id})))
		for _, query := range []string{p.registrar, p.mail, "Acceptance #3158 registrar"} {
			found := stringOf(c.call("search", map[string]any{"intent": "the stored secret " + query, "purpose": "Checking what a search says of a stored secret."}))
			p.clean(t, "search results", found)
		}
	}
	_, list := p.admin.rest(http.MethodGet, "/api/v1/admin/secrets", http.NoBody)
	p.clean(t, "the Secrets list", stringOf(list))
	for _, path := range []string{"", "/secrets", "/secrets?include_sub_projects=true", "/uses", "/items", "/timeline"} {
		_, out := p.admin.rest(http.MethodGet, p.path(path), http.NoBody)
		p.clean(t, "the project's "+path, stringOf(out))
	}
	if _, text, _ := p.lead.callRaw("manage_project", map[string]any{"command": "link", "project": p.id, "kind": "secret", "item": p.unused}); text != "" {
		p.clean(t, "the refusal", text)
	}

	waitFor(t, "the audit rows of the reads and the refusal", func() (bool, string) {
		n := platformCount2539(t, `SELECT count(*) FROM audit_logs WHERE timestamp >= $1 AND tool_name = 'manage_project' AND user_email = $2 AND NOT success`, p.start, devOwnerEmail)
		return n >= 1, fmt.Sprintf("%d rows", n)
	})
	p.clean(t, "the audit rows", platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, E'\n'), '') FROM audit_logs a WHERE a.timestamp >= $1`, p.start))
	p.clean(t, "the call records", platformText2539(t, `SELECT coalesce(string_agg(row_to_json(c)::text, E'\n'), '') FROM call_records c WHERE c.created_at >= $1`, p.start))
	p.clean(t, "the project's history", platformText2539(t, `SELECT coalesce(string_agg(row_to_json(e)::text, E'\n'), '') FROM project_events e WHERE e.project_id = $1`, p.id))
	p.clean(t, "the replicas' log lines", logsSince3116(t, p.logs))
	// An audit row is read by administrators and by the person it is about.
	theirs := platformText2539(t, `SELECT coalesce(string_agg(row_to_json(a)::text, E'\n'), '') FROM audit_logs a
		WHERE a.timestamp >= $1 AND a.tool_name = 'manage_project' AND a.user_email = ANY(string_to_array($2, ','))`, p.start, strings.Join([]string{devOwnerEmail, viewerEmail2947}, ","))
	unnamed3158(t, "a team member's own audit rows", theirs, p.mail, p.signIn, p.sent, p.registrar)
}
