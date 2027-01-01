//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3753: the owner of an application, who is not an
// administrator, adds its first environment, releases into it with a migration
// and rolls it back, and asks an administrator for the next one. Everything
// else that puts versions into use stays an administrator's, and the owner of
// another application does none of it.
//
// Wire forms: manage_application takes its arguments as JSON strings, release
// and to_release as JSON numbers; manage_schema takes version as a JSON number;
// the portal routes take one JSON object, release and to_release as numbers and
// ask as a boolean; POST .../approvals/{id}/decide takes decision as a string.
// The release over the API is sent both plainly and with the header Prefer:
// respond-async, which the portal sends. No parameter admits another form.

const apps3753 = "/api/v1/portal/applications/"

// owned3753 is an application of a person who is no administrator: a schema
// with two migrations, an automation that answers a number, and, once added,
// the environment dev before prod.
type owned3753 struct {
	owner, admin         *client
	name, schema, script string
	scriptID             string
}

func newOwned3753(t *testing.T, label string) *owned3753 {
	t.Helper()
	a := &owned3753{owner: connectAtFor(t, baseURL(), devOwnerAPIKey, 6*time.Minute), admin: connectFor(t, 6*time.Minute), schema: schema2539(t, "own"+label), script: endpointName("acc-3753-" + label)}
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+a.schema+"_dev CASCADE") })
	forgetSchemaLater(t, conn2539, a.schema+"_dev")
	a.name = app2539(t, a.owner, a.admin, "own"+label)
	addSchema2539(a.owner, a.name, conn2539, a.schema)
	migration2539(a.owner, conn2539, a.schema, 1, "CREATE TABLE visits (id int PRIMARY KEY, note text)", "DROP TABLE visits")
	return a
}

// addScript makes the automation and puts it into the application.
func (a *owned3753) addScript(t *testing.T) {
	t.Helper()
	a.scriptID = saveEndpointScript(t, a.owner, a.script, app2411Handler(1), `{"params": {}, "caller": None}`)
	a.owner.application(map[string]any{"command": "add_part", "application": a.name, "kind": "script", "part_id": a.scriptID})
}

func (a *owned3753) does(command string, more map[string]any) map[string]any {
	args := map[string]any{"command": command, "application": a.name}
	for k, v := range more {
		args[k] = v
	}
	return args
}

// release makes a release of the owner and returns its number.
func (a *owned3753) release(t *testing.T, note string) float64 {
	t.Helper()
	return number(t, a.owner.application(a.does("release", map[string]any{"note": note})), "number")
}

// runs is the release an environment runs.
func (a *owned3753) runs(t *testing.T, env string) float64 {
	t.Helper()
	for _, e := range asList(asMap(get2539(a.admin, a.name)["application"])["environments"]) {
		if e["name"] == env {
			return number(t, e, "release")
		}
	}
	t.Fatalf("%s has no environment %s", a.name, env)
	return 0
}

// place is everything about an environment that a release of another one must
// leave alone: its record, its tables with their rows, what is applied there
// and the endpoints it answers.
func (a *owned3753) place(t *testing.T, env, schema string) string {
	t.Helper()
	got := a.admin.got(apps3753 + a.name)
	parts := []string{}
	for _, e := range asList(asMap(got["application"])["environments"]) {
		if e["name"] == env {
			parts = append(parts, asJSON(e))
		}
	}
	for _, e := range asList(asMap(got["schema"])["environments"]) {
		if e["environment"] == env {
			delete(e, "pending") // what waits grows with each migration that is saved
			parts = append(parts, asJSON(e))
		}
	}
	return strings.Join(append(parts, asJSON(asMap(got["endpoints"])[env]), tables3753(t, schema)), "\n")
}

// tables3753 is every column of a schema, and the number of its functions.
func tables3753(t *testing.T, schema string) string {
	t.Helper()
	return targetPSQL(t, "SELECT string_agg(table_name || '.' || column_name || ' ' || data_type, ', ' ORDER BY table_name, column_name) FROM information_schema.columns WHERE table_schema = '"+schema+"'") +
		targetPSQL(t, "SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = '"+schema+"'")
}

// TestIssue3753_TheOwnerBuildsInTheFirstEnvironment is criteria 1, 5 and 7 with
// manage_application: the owner adds dev, releases a migration into it twice
// and goes back once; prod stays as it was, and the history names them.
func TestIssue3753_TheOwnerBuildsInTheFirstEnvironment(t *testing.T) {
	a := newOwned3753(t, "tool")
	a.owner.application(a.does("add_environment", map[string]any{"environment": "dev"}))
	a.addScript(t)
	dev, prod := a.schema+"_dev", a.schema
	before := a.place(t, "prod", prod)

	first := a.release(t, "The table")
	if got := tables3753(t, dev); !strings.Contains(got, "visits.note text") {
		t.Fatalf("the release did not apply the migration in dev: %q", got)
	}
	migration2539(a.owner, conn2539, a.schema, 2, "ALTER TABLE visits ADD COLUMN region text", "ALTER TABLE visits DROP COLUMN region")
	second := a.release(t, "The region")
	if a.runs(t, "dev") != second || !strings.Contains(tables3753(t, dev), "visits.region") {
		t.Fatalf("dev runs release %v and holds %q after release %v", a.runs(t, "dev"), tables3753(t, dev), second)
	}
	back := a.owner.application(a.does("rollback", map[string]any{"environment": "dev", "to_release": first}))
	if strings.Contains(tables3753(t, dev), "visits.region") || !strings.Contains(tables3753(t, dev), "visits.note") {
		t.Errorf("the rollback left dev with %q: %v", tables3753(t, dev), back)
	}
	if after := a.place(t, "prod", prod); after != before {
		t.Errorf("prod changed with the owner's work in dev:\n%s\nbefore:\n%s", after, before)
	}

	named := 0
	for _, r := range asList(a.owner.application(a.does("releases", nil))["releases"]) {
		if n := number(t, r, "number"); n == first || n == second {
			named++
			if r["created_by"] != devOwnerEmail {
				t.Errorf("release %v names %v and not the owner", n, r["created_by"])
			}
		}
	}
	if named != 2 {
		t.Errorf("the history holds %d of the owner's two releases", named)
	}
	moved := asMap(facts3753(t, a.owner, a.name, "dev")["moved"])
	if moved["by"] != devOwnerEmail || moved["action"] != "rollback" {
		t.Errorf("the last move of dev is %v", moved)
	}
}

func facts3753(t *testing.T, c *client, app, env string) map[string]any {
	t.Helper()
	for _, e := range asList(c.got(apps3753 + app + "/environment-facts")["environments"]) {
		if e["name"] == env {
			return e
		}
	}
	t.Fatalf("%s has no environment %s", app, env)
	return nil
}

// TestIssue3753_TheOwnerBuildsInThePortal is criterion 1 with the calls the
// portal's pages make, a release as a job and as a plain request.
func TestIssue3753_TheOwnerBuildsInThePortal(t *testing.T) {
	owner, admin := connectAtFor(t, baseURL(), devOwnerAPIKey, 6*time.Minute), connect(t)
	schema := schema2539(t, "ownportal")
	t.Cleanup(func() { targetPSQL(t, "DROP SCHEMA IF EXISTS "+schema+"_dev CASCADE") })
	forgetSchemaLater(t, conn2539, schema+"_dev")
	name := "acc3753-portal-" + unique1579()
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_application", map[string]any{"command": "delete", "application": name})
	})
	ok := func(what string, status int, out map[string]any) map[string]any {
		t.Helper()
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", what, status, out)
		}
		return out
	}
	post := func(path string, body map[string]any) (int, map[string]any) {
		return owner.rest(http.MethodPost, path, jsonBody(t, body))
	}
	status, out := post(strings.TrimSuffix(apps3753, "/"), map[string]any{"name": name, "description": "Acceptance #3753", "connection": conn2539, "schema": schema})
	ok("create", status, out)
	status, out = post(apps3753+name+"/environments", map[string]any{"name": "dev", "after": "", "who_may_release": "anyone", "released_only": false})
	ok("add dev", status, out)
	migration2539(owner, conn2539, schema, 1, "CREATE TABLE visits (id int)", "DROP TABLE visits")
	status, out = post(apps3753+name+"/release", map[string]any{"note": "The table"})
	first := number(t, ok("release", status, out), "number")
	migration2539(owner, conn2539, schema, 2, "ALTER TABLE visits ADD COLUMN note text", "ALTER TABLE visits DROP COLUMN note")
	job := job3753(t, owner, apps3753+name+"/release", map[string]any{"note": "The note"})
	if job["status"] != "done" || !strings.Contains(tables3753(t, schema+"_dev"), "visits.note") {
		t.Fatalf("the release as a job ended with %v, and dev holds %q", job, tables3753(t, schema+"_dev"))
	}
	show := owner.got(fmt.Sprintf("%s%s/environments/dev/preview?action=rollback&release=%v", apps3753, name, first))
	if reverts := asList(asMap(show["migrations"])["revert"]); len(reverts) != 1 {
		t.Errorf("the owner is shown %v before the rollback", show)
	}
	status, out = post(apps3753+name+"/environments/dev/rollback", map[string]any{"to_release": first})
	ok("roll back", status, out)
	if got := tables3753(t, schema+"_dev"); strings.Contains(got, "visits.note") || !strings.Contains(got, "visits.id") {
		t.Errorf("dev holds %q after the rollback", got)
	}
}

// job3753 sends a request the way the portal does and follows it to its end.
func job3753(t *testing.T, c *client, path string, body map[string]any) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.base+path, jsonBody(t, body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Prefer", "respond-async")
	job := answer3753(t, req, http.StatusAccepted)
	for until := time.Now().Add(3 * time.Minute); job["status"] == "running"; time.Sleep(time.Second) {
		if time.Now().After(until) {
			t.Fatalf("the job did not end: %v", job)
		}
		job = c.got("/api/v1/portal/application-jobs/" + asString(job["id"]))
	}
	return job
}

func answer3753(t *testing.T, req *http.Request, want int) map[string]any {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != want {
		t.Fatalf("%s %s: %d", req.Method, req.URL.Path, res.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestIssue3753_WhatStaysAnAdministrators is criterion 2: the owner is refused
// a move of the last environment, a change of the rules and a public endpoint,
// on both surfaces, and nothing changes.
func TestIssue3753_WhatStaysAnAdministrators(t *testing.T) {
	a := newOwned3753(t, "kept")
	a.owner.application(a.does("add_environment", map[string]any{"environment": "dev"}))
	a.addScript(t)
	first := a.release(t, "The table")
	a.admin.application(a.does("promote", map[string]any{"environment": "dev"}))
	dev, prod := a.place(t, "dev", a.schema+"_dev"), a.place(t, "prod", a.schema)

	for what, args := range map[string]map[string]any{
		"a rollback of prod":        a.does("rollback", map[string]any{"environment": "prod", "to_release": first}),
		"a rollback naming none":    a.does("rollback", map[string]any{"to_release": first}),
		"another environment":       a.does("add_environment", map[string]any{"environment": "stage", "after": "dev"}),
		"who may release into prod": a.does("set_environment", map[string]any{"environment": "prod", "who_may_release": "anyone"}),
		"who may release into dev":  a.does("set_environment", map[string]any{"environment": "dev", "who_may_release": "people"}),
		"what dev runs":             a.does("set_environment", map[string]any{"environment": "dev", "released_only": true}),
		"taking dev away":           a.does("remove_environment", map[string]any{"environment": "dev"}),
		"a release that is forced":  a.does("release", map[string]any{"note": "forced", "force": true}),
		"a bundle of the release":   a.does("export", map[string]any{"release": first}),
		"taking out what is in use": a.does("remove_part", map[string]any{"kind": "script", "part_id": a.scriptID}),
	} {
		if text := a.owner.applicationRefused(args); !strings.Contains(text, "administrator") {
			t.Errorf("%s: the refusal does not name administrators: %s", what, text)
		}
	}
	for path, body := range map[string]map[string]any{
		"/environments/prod/rollback": {"to_release": first},
		"/rollback":                   {"to_release": first},
		"/environments":               {"name": "stage", "after": "dev"},
	} {
		if status, out := a.owner.rest(http.MethodPost, apps3753+a.name+path, jsonBody(t, body)); status != http.StatusForbidden {
			t.Errorf("POST %s answered the owner %d %v", path, status, out)
		}
	}
	if status, _ := a.owner.rest(http.MethodPatch, apps3753+a.name+"/environments/prod", jsonBody(t, map[string]any{"who_may_release": "anyone"})); status != http.StatusForbidden {
		t.Errorf("changing who may release into prod answered %d", status)
	}
	for _, mode := range []string{"public", "bot_check", "application"} {
		if out, text := endpointSet(t, a.owner, a.script, "", map[string]any{"endpoint": a.script, "auth_mode": mode}); out != nil {
			t.Errorf("the owner bound a %s endpoint: %v %s", mode, out, text)
		}
	}
	if now := a.place(t, "dev", a.schema+"_dev"); now != dev {
		t.Errorf("dev changed:\n%s\nbefore:\n%s", now, dev)
	}
	if now := a.place(t, "prod", a.schema); now != prod {
		t.Errorf("prod changed:\n%s\nbefore:\n%s", now, prod)
	}
	text := a.owner.applicationRefused(a.does("rollback", map[string]any{"environment": "prod", "to_release": first}))
	if !strings.Contains(text, "releases into dev and rolls it back") {
		t.Errorf("the refusal does not say what the owner may do instead: %s", text)
	}
}

// TestIssue3753_APromotionIsARequest is criterion 3 with two environments: the
// owner's promotion waits in Approvals, moves nothing before an administrator
// approves it, is for the release that was approved and for no newer one, and
// is used once.
func TestIssue3753_APromotionIsARequest(t *testing.T) {
	a := newOwned3753(t, "ask")
	a.owner.application(a.does("add_environment", map[string]any{"environment": "dev"}))
	first := a.release(t, "The table")
	prod := a.place(t, "prod", a.schema)
	ran := a.runs(t, "prod")
	promote := func(release float64) map[string]any {
		return a.does("promote", map[string]any{"environment": "dev", "release": release})
	}

	text := a.owner.applicationRefused(promote(first))
	if !strings.Contains(text, "APPROVAL_REQUIRED") || !strings.Contains(text, fmt.Sprintf("promote release %v", first)) {
		t.Fatalf("the owner's promotion is not a request: %s", text)
	}
	request := requestIn2643(t, text)
	if status, out := a.owner.rest(http.MethodPost, "/api/v1/portal/approvals/"+request+"/decide", jsonBody(t, map[string]any{"decision": "approve"})); status/100 == 2 {
		t.Fatalf("the owner decided their own request: %d %v", status, out)
	}
	if again := a.owner.applicationRefused(promote(first)); requestIn2643(t, again) != request {
		t.Errorf("asking again filed another request: %s", again)
	}
	if now := a.place(t, "prod", a.schema); now != prod {
		t.Fatalf("prod changed before a decision:\n%s\nbefore:\n%s", now, prod)
	}
	if waiting := asMap(facts3753(t, a.owner, a.name, "prod")["waiting"]); waiting["id"] != request {
		t.Errorf("the owner's page says %v waits, want %s", waiting, request)
	}

	decideInPortal2643(t, request)
	migration2539(a.owner, conn2539, a.schema, 2, "ALTER TABLE visits ADD COLUMN region text", "ALTER TABLE visits DROP COLUMN region")
	second := a.release(t, "The region")
	if approved := asMap(facts3753(t, a.owner, a.name, "prod")["approved"]); approved == nil || number(t, approved, "release") != first {
		t.Errorf("the owner's page names %v as approved, want release %v", approved, first)
	}
	if text := a.owner.applicationRefused(promote(second)); !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Errorf("the approval of release %v let release %v through: %s", first, second, text)
	}
	if got := a.runs(t, "prod"); got != ran {
		t.Fatalf("prod runs release %v and nobody promoted one", got)
	}
	done := a.owner.application(promote(first))
	if done["to"] != "prod" || number(t, done, "release") != first || done["decided_by"] != "approval" {
		t.Fatalf("the approved promotion answered %v", done)
	}
	if got := tables3753(t, a.schema); a.runs(t, "prod") != first || !strings.Contains(got, "visits.note") || strings.Contains(got, "visits.region") {
		t.Errorf("prod runs release %v with %q", a.runs(t, "prod"), got)
	}
	// prod goes on to the second release and dev back to the first, so that
	// the same promotion could be made again.
	a.admin.application(promote(second))
	a.owner.application(a.does("rollback", map[string]any{"environment": "dev", "to_release": first}))
	if text := a.owner.applicationRefused(promote(first)); !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Errorf("the approval was used twice: %s", text)
	}
	if got := a.runs(t, "prod"); got != second {
		t.Errorf("prod runs release %v after a refused promotion, want %v", got, second)
	}
}

// TestIssue3753_ARejectedPromotionLetsNothingThrough asks in the portal, with
// the reason the administrator reads, and is declined.
func TestIssue3753_ARejectedPromotionLetsNothingThrough(t *testing.T) {
	a := newOwned3753(t, "no")
	a.owner.application(a.does("add_environment", map[string]any{"environment": "dev"}))
	first := a.release(t, "The table")
	path := apps3753 + a.name + "/environments/dev/promote"
	if status, out := a.owner.rest(http.MethodPost, path, jsonBody(t, map[string]any{"release": first})); status != http.StatusConflict || !strings.Contains(asJSON(out), "APPROVAL_REQUIRED") {
		t.Errorf("without ask the promotion answered %d %v", status, out)
	}
	status, out := a.owner.rest(http.MethodPost, path, jsonBody(t, map[string]any{"release": first, "ask": true, "reason": "The stores need it on Monday"}))
	request := asString(asMap(out["waiting"])["id"])
	if status != http.StatusAccepted || request == "" {
		t.Fatalf("the request answered %d %v", status, out)
	}
	if read := a.admin.got("/api/v1/portal/approvals/" + request); !strings.Contains(asJSON(read), "The stores need it on Monday") {
		t.Errorf("the administrator does not read the reason: %v", read)
	}
	if status, out := a.admin.rest(http.MethodPost, "/api/v1/portal/approvals/"+request+"/decide", jsonBody(t, map[string]any{"decision": "deny", "comment": "Not this week"})); status != http.StatusOK {
		t.Fatalf("declining: %d %v", status, out)
	}
	ran := a.runs(t, "prod")
	if status, out := a.owner.rest(http.MethodPost, path, jsonBody(t, map[string]any{"release": first})); status != http.StatusConflict {
		t.Errorf("after the request was declined the promotion answered %d %v", status, out)
	}
	if got := a.runs(t, "prod"); got != ran {
		t.Errorf("prod runs release %v although the request was declined", got)
	}
}

// TestIssue3753_AnotherOwnerIsRefusedAllOfIt is criterion 4.
func TestIssue3753_AnotherOwnerIsRefusedAllOfIt(t *testing.T) {
	a := newOwned3753(t, "other")
	peer := connectAs(t, devPeerAPIKey)
	one := map[string]any{"environment": "dev"}
	if text := peer.applicationRefused(a.does("add_environment", one)); text == "" {
		t.Error("another owner added the first environment")
	}
	a.owner.application(a.does("add_environment", one))
	a.addScript(t)
	a.release(t, "The table")
	second := a.release(t, "Again")
	dev, prod := a.place(t, "dev", a.schema+"_dev"), a.place(t, "prod", a.schema)
	for _, args := range []map[string]any{
		a.does("release", nil), a.does("rollback", one), a.does("promote", map[string]any{"environment": "dev", "release": second}),
	} {
		if text := peer.applicationRefused(args); strings.Contains(text, "APPROVAL_REQUIRED") || strings.Contains(text, "apr_") {
			t.Errorf("%v of another owner became a request: %s", args["command"], text)
		}
	}
	for path, body := range map[string]map[string]any{
		"/release":                   {"note": "theirs"},
		"/environments/dev/rollback": {},
		"/environments/dev/promote":  {"release": second, "ask": true},
	} {
		if status, out := peer.rest(http.MethodPost, apps3753+a.name+path, jsonBody(t, body)); status != http.StatusForbidden {
			t.Errorf("POST %s answered another owner %d %v", path, status, out)
		}
	}
	if status, _ := peer.rest(http.MethodGet, apps3753+a.name+"/environments/dev/preview?action=promote", http.NoBody); status != http.StatusForbidden {
		t.Errorf("another owner is shown the promotion: %d", status)
	}
	if out, text := endpointSet(t, peer, a.script, devOwnerEmail, map[string]any{"endpoint": a.script, "auth_mode": "authenticated"}); out != nil {
		t.Errorf("another owner bound an endpoint: %v %s", out, text)
	}
	if now := a.place(t, "dev", a.schema+"_dev") + a.place(t, "prod", a.schema); now != dev+prod {
		t.Errorf("the application changed:\n%s\nbefore:\n%s", now, dev+prod)
	}
}

// TestIssue3753_OneEnvironmentStaysAsItWas is criterion 6: the refusal says what
// the owner can do, and an administrator releases as before.
func TestIssue3753_OneEnvironmentStaysAsItWas(t *testing.T) {
	a := newOwned3753(t, "one")
	text := a.owner.applicationRefused(a.does("release", nil))
	for _, want := range []string{"administrators", "add_environment"} {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal does not say %q: %s", want, text)
		}
	}
	if got := tables3753(t, a.schema); strings.Contains(got, "visits") {
		t.Fatalf("a refused release applied the migration: %q", got)
	}
	a.admin.application(a.does("release", nil))
	if got := tables3753(t, a.schema); a.runs(t, "prod") != 1 || !strings.Contains(got, "visits.note") {
		t.Errorf("the administrator's release: prod runs %v with %q", a.runs(t, "prod"), got)
	}
	if text := a.owner.applicationRefused(a.does("rollback", nil)); !strings.Contains(text, "administrators") {
		t.Errorf("the owner's rollback of the only environment: %s", text)
	}
}

// TestIssue3753_TheOwnersMigrationStaysInItsSchema: a migration that reaches a
// table of another schema is refused when the owner releases it, naming both,
// and leaves nothing behind; so is one that would make a function which runs
// with the connection's rights.
func TestIssue3753_TheOwnersMigrationStaysInItsSchema(t *testing.T) {
	a := newOwned3753(t, "fence")
	other := schema2539(t, "ownbeside")
	targetPSQL(t, "CREATE SCHEMA "+other)
	targetPSQL(t, "CREATE TABLE "+other+".prices (id int)")
	targetPSQL(t, "INSERT INTO "+other+".prices VALUES (1), (2)")
	a.owner.application(a.does("add_environment", map[string]any{"environment": "dev"}))
	first := a.release(t, "The table")
	dev := a.schema + "_dev"
	before := tables3753(t, dev)

	// The other schema is not in the copy a migration is tried on when it is
	// saved, so that the migration asks for it first.
	migration2539(a.owner, conn2539, a.schema, 2, "CREATE TABLE notes (id int);\nDO $$ BEGIN IF to_regclass('"+other+".prices') IS NOT NULL THEN DELETE FROM "+other+".prices; END IF; END $$", "DROP TABLE notes")
	text := a.owner.applicationRefused(a.does("release", nil))
	for _, want := range []string{"migration 2", other} {
		if !strings.Contains(text, want) {
			t.Errorf("the refusal does not name %q: %s", want, text)
		}
	}
	if n := strings.TrimSpace(targetPSQL(t, "SELECT count(*) FROM "+other+".prices")); n != "2" {
		t.Errorf("%s of 2 rows are left in the other schema", n)
	}
	if now := tables3753(t, dev); now != before || a.runs(t, "dev") != first {
		t.Errorf("dev runs release %v with %q after a refused release, want %v with %q", a.runs(t, "dev"), now, first, before)
	}
}

// TestIssue3753_TheOwnersEndpoint: the owner binds an endpoint of their
// automation for signed-in people while only dev runs it, and no longer once
// prod does.
func TestIssue3753_TheOwnersEndpoint(t *testing.T) {
	a := newOwned3753(t, "endpoint")
	a.owner.application(a.does("add_environment", map[string]any{"environment": "dev"}))
	a.addScript(t)
	a.release(t, "The endpoint")
	args := map[string]any{"endpoint": a.script, "methods": []string{"GET"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}}
	bound := bindEndpoint(t, a.owner, a.script, "", args)
	if got := endpointRequest(t, a.owner.base, http.MethodGet, "/environments/dev/endpoints/"+a.script+"/", bearer(devPeerAPIKey), ""); got.status != http.StatusOK || !strings.Contains(got.body, `"v": 1`) && !strings.Contains(got.body, `"v":1`) {
		t.Errorf("the endpoint in dev answered %d %s", got.status, got.body)
	}
	if got := endpointRequest(t, a.owner.base, http.MethodGet, "/endpoints/"+a.script+"/", bearer(devPeerAPIKey), ""); got.status == http.StatusOK {
		t.Errorf("prod answers the endpoint: %s", got.body)
	}
	a.admin.application(a.does("promote", map[string]any{"environment": "dev"}))
	args["callers"] = []string{"persona:admin"}
	if out, text := endpointSet(t, a.owner, a.script, "", args); out != nil || !strings.Contains(text, "prod") {
		t.Errorf("the owner changed an endpoint prod answers: %v %s", out, text)
	}
	if text := refused2539(t, a.owner, "manage_script", map[string]any{"command": "handler_delete", "handler": idOf(bound)}); !strings.Contains(text, "prod") {
		t.Errorf("the owner's delete of an endpoint prod answers: %s", text)
	}
	if got := endpointRequest(t, a.owner.base, http.MethodGet, "/endpoints/"+a.script+"/", bearer(devPeerAPIKey), ""); got.status != http.StatusOK {
		t.Errorf("after the promotion prod answers %d %s", got.status, got.body)
	}
}
