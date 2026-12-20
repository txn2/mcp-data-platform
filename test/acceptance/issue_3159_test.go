//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

// Acceptance for #3159: what happened in a project and when. Each change to it
// and to its linked work is one entry, read by a person in the Timeline tab and
// by an agent through manage_project timeline. Zoom, pan, the range buttons,
// the keyboard and the address are ui/src/pages/projects/timeline/
// ProjectTimeline.test.tsx, over the routes these criteria call.
//
// Every signed-in person opens every automation and application, so the work a
// team member cannot open here is a site, an asset and a prompt of the Lead's,
// and an automation nobody opens is a deleted one.
//
// Wire forms: manage_project timeline takes project, from, to, actor and cursor
// as JSON strings, limit as a JSON integer and include_sub_projects as a JSON
// boolean; kinds and actions are sent as a JSON array of strings, as that array
// in a string of JSON, and as one word in a string, which are the forms their
// schema admits. The portal's routes take the same in the query, kinds and
// actions separated by commas.

// project3159 is a project led by the owner with the peer as its Viewer.
type project3159 struct {
	id                  string
	start               time.Time
	admin, lead, viewer *client
}

func newProject3159(t *testing.T, name string) *project3159 {
	t.Helper()
	p := &project3159{start: time.Now().Add(-time.Minute), admin: connect(t), lead: connectAs(t, keyOwner2892), viewer: connectAs(t, keyPeer2892)}
	p.id = project2892(t, p.lead, name, "")
	status, out := p.lead.rest(http.MethodPut, p.path("/members"), jsonBody(t, map[string]any{"email": emailPeer2892, "role": "viewer"}))
	if !succeeded(status) {
		t.Fatalf("adding a Viewer in the portal: %d %v", status, out)
	}
	return p
}

func (p *project3159) path(rest string) string { return "/api/v1/portal/projects/" + p.id + rest }

// do is a manage_project command on the project, as the Lead's agent.
func (p *project3159) do(command string, args map[string]any) map[string]any {
	send := map[string]any{"command": command, "project": p.id}
	maps.Copy(send, args)
	return p.lead.call("manage_project", send)
}

func (p *project3159) link(kind, item string) {
	p.do("link", map[string]any{"kind": kind, "item": item})
}

// timeline is every entry manage_project timeline gives c, newest first.
func (p *project3159) timeline(t *testing.T, c *client, args map[string]any) []map[string]any {
	t.Helper()
	send := map[string]any{"command": "timeline", "project": p.id, "limit": 200}
	maps.Copy(send, args)
	return rows3187(t, c.call("manage_project", send), "entries")
}

// portal is one of the timeline's portal routes as c reads it.
func (p *project3159) portal(t *testing.T, c *client, rest string) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, p.path("/timeline"+rest), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET timeline%s: %d %v", rest, status, out)
	}
	return out
}

// everything is every answer about the project's history c can ask for.
func (p *project3159) everything(t *testing.T, c *client) string {
	t.Helper()
	out := []string{}
	for _, rest := range []string{"?limit=200", "?limit=200&include_sub_projects=true", "/marks", "/marks?include_sub_projects=true", "/filters", "/filters?include_sub_projects=true"} {
		out = append(out, text2892(p.portal(t, c, rest)))
	}
	out = append(out, text2892(c.call("manage_project", map[string]any{"command": "timeline", "project": p.id, "limit": 200, "include_sub_projects": true})))
	return strings.Join(out, "\n")
}

func ids3159(entries []map[string]any) []string {
	out := []string{}
	for _, e := range entries {
		out = append(out, asString(e["id"]))
	}
	return out
}

// of is the entries of one kind and action.
func of3159(entries []map[string]any, kind, action string) []map[string]any {
	return slices.DeleteFunc(slices.Clone(entries), func(e map[string]any) bool { return e["kind"] != kind || e["action"] != action })
}

// marked is how many changes of each kind the drawing counts.
func marked3159(t *testing.T, marks map[string]any) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, l := range rows3187(t, marks, "lanes") {
		for _, m := range rows3187(t, l, "marks") {
			out[asString(l["kind"])] += int(number(t, m, "count"))
		}
	}
	return out
}

// script3159 saves an automation of c's and gives its name and id.
func script3159(t *testing.T, c *client, label, source string, args map[string]any, more map[string]any) (name, id string) {
	t.Helper()
	name = endpointName("acc-3159-" + label)
	create := map[string]any{"command": "create", "name": name, "source": source}
	maps.Copy(create, more)
	c.saveScript(create, args)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return name, asString(c.call("manage_script", map[string]any{"command": "get", "name": name})["id"])
}

func source3159(v int) string {
	return fmt.Sprintf("def main():\n    \"\"\"Says its version.\"\"\"\n    platform.result({\"v\": %d})\n", v)
}

// TestIssue3159_EachChangeIsOneEntry: criteria 1 and 2. Creating the project,
// adding a member, linking work, publishing and promoting a site, releasing,
// promoting and rolling back an application, saving an automation and editing
// a knowledge page are one entry each, with who did it, whether an agent did
// it for them, when and where, the same in the tool, the log and the drawing.
func TestIssue3159_EachChangeIsOneEntry(t *testing.T) {
	app := newEnvApp2709(t)
	p := newProject3159(t, "Timeline")

	site := newSite2604(t, keyOwner2892, "acc3159-")
	name, script := script3159(t, p.lead, "import", source3159(1), nil, nil)
	status, page := p.admin.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{"title": "Acceptance 3159 " + unique1579(), "body": "First.", "force_new": true}))
	pageID := asString(page["id"])
	if !succeeded(status) || pageID == "" {
		t.Fatalf("writing a knowledge page: %d %v", status, page)
	}
	t.Cleanup(func() { p.admin.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+pageID, http.NoBody) })
	for kind, item := range map[string]string{"site": site.name, "application": app.name, "automation": script, "knowledge_page": pageID} {
		p.link(kind, item)
	}

	site.publish(t, keyOwner2892, "one")
	site.promote(t, "dev", "prod")
	move := func(command, env string, more map[string]any) {
		args := map[string]any{"command": command, "application": app.name}
		if env != "" {
			args["environment"] = env
		}
		maps.Copy(args, more)
		app.admin.application(args)
	}
	move("release", "", map[string]any{"note": "one"})
	move("promote", "dev", nil)
	app.admin.saveEdit(map[string]any{"command": "update", "name": app.ep, "source": ident2709(2) + draftMain(sample2696)}, nil)
	move("release", "", map[string]any{"note": "two"})
	move("promote", "dev", nil)
	move("rollback", "prod", nil)
	p.lead.saveEdit(map[string]any{"command": "update", "name": name, "source": source3159(2)}, nil)
	if status, out := p.admin.rest(http.MethodPut, "/api/v1/portal/knowledge-pages/"+pageID, jsonBody(t, map[string]any{
		"title": page["title"], "body": "Second.", "tags": []string{}, "change_summary": "Says it better.",
	})); status != http.StatusOK {
		t.Fatalf("editing the knowledge page: %d %v", status, out)
	}

	entries := p.timeline(t, p.lead, nil)
	type want struct {
		kind, action string
		count        int
		actor        string
		agent        bool
		path         string
	}
	for _, w := range []want{
		{"project", "created", 1, devOwnerEmail, true, "/portal/projects/" + p.id},
		{"project", "member_added", 1, devOwnerEmail, false, "/portal/projects/" + p.id + "/team"},
		{"project", "linked", 4, devOwnerEmail, true, "/portal/"},
		{"site", "published", 1, devOwnerEmail, true, "/portal/sites/" + site.name + "/releases/1"},
		{"site", "promoted", 1, devOwnerEmail, false, "/portal/sites/" + site.name + "/releases/1"},
		{"application", "released", 2, issue1694Operator, true, "/portal/applications/"},
		{"application", "promoted", 2, issue1694Operator, true, "/portal/applications/"},
		{"application", "rolled_back", 1, issue1694Operator, true, "/portal/applications/"},
		{"automation", "saved", 2, devOwnerEmail, true, "/portal/automations/" + script},
		{"knowledge_page", "saved", 2, issue1694Operator, false, "/portal/knowledge/pages/" + pageID},
	} {
		got := of3159(entries, w.kind, w.action)
		if len(got) != w.count {
			t.Errorf("%s %s is %d entries, want %d: %v", w.kind, w.action, len(got), w.count, got)
		}
		for _, e := range got {
			who := w.actor
			if w.agent {
				who = "agent for " + w.actor
			}
			at, err := time.Parse(time.RFC3339Nano, asString(e["at"]))
			if e["actor"] != w.actor || e["agent"] != w.agent || e["who"] != who {
				t.Errorf("%s %s is by %v (%v), want %s", w.kind, w.action, e["who"], e["agent"], who)
			}
			if err != nil || at.Before(p.start) || at.After(time.Now().Add(time.Minute)) {
				t.Errorf("%s %s is at %v", w.kind, w.action, e["at"])
			}
			if path := asString(e["path"]); !strings.HasPrefix(path, w.path) || !strings.HasSuffix(asString(e["portal_url"]), path) {
				t.Errorf("%s %s opens %v (%v), want %s", w.kind, w.action, path, e["portal_url"], w.path)
			}
		}
	}
	if saved := of3159(entries, "knowledge_page", "saved"); len(saved) == 2 && (saved[0]["before_link"] == true || saved[0]["note"] != "Says it better." || saved[1]["before_link"] != true) {
		t.Errorf("the page's versions do not say which came before it joined the project: %v", saved)
	}

	// The Log and the drawing say the same.
	log := rows3187(t, p.portal(t, p.lead, "?limit=200"), "entries")
	if !slices.Equal(ids3159(log), ids3159(entries)) {
		t.Errorf("the portal's log and the tool differ:\n%v\n%v", ids3159(log), ids3159(entries))
	}
	counts := map[string]int{}
	for _, e := range entries {
		if e["runs"] == nil {
			counts[asString(e["kind"])]++
		}
	}
	if drawn := marked3159(t, p.portal(t, p.lead, "/marks")); !maps.Equal(drawn, counts) {
		t.Errorf("the drawing counts %v, the log %v", drawn, counts)
	}
	for _, e := range p.timeline(t, p.lead, map[string]any{"actor": issue1694Operator}) {
		if e["actor"] != issue1694Operator {
			t.Errorf("narrowed to one person it lists %v", e)
		}
	}
}

// TestIssue3159_UnlinkingTakesTheHistoryAndLeavesTheUnlink: criterion 3. The
// unlink names the site to its owner alone.
func TestIssue3159_UnlinkingTakesTheHistoryAndLeavesTheUnlink(t *testing.T) {
	p := newProject3159(t, "Unlink")
	site := newSite2604(t, keyOwner2892, "acc3159-")
	site.publish(t, keyOwner2892, "one")
	p.link("site", site.name)
	if got := of3159(p.timeline(t, p.lead, nil), "site", "published"); len(got) != 1 {
		t.Fatalf("the linked site's release is %d entries", len(got))
	}
	p.do("unlink", map[string]any{"kind": "site", "item": site.name})
	after := p.timeline(t, p.lead, nil)
	unlinked := of3159(after, "project", "unlinked")
	if len(unlinked) != 1 || unlinked[0]["summary"] != "Unlinked "+site.name {
		t.Errorf("the unlink reads %v", unlinked)
	}
	for _, e := range after {
		if e["kind"] == "site" {
			t.Errorf("the unlinked site's own entry is still there: %v", e)
		}
	}
	if n := marked3159(t, p.portal(t, p.lead, "/marks"))["site"]; n != 0 {
		t.Errorf("the drawing still counts %d of the unlinked site", n)
	}
	seen := of3159(p.timeline(t, p.viewer, nil), "project", "unlinked")
	if len(seen) != 1 || seen[0]["summary"] != "Unlinked a site" || asString(seen[0]["path"]) != "" {
		t.Errorf("a Viewer who cannot open the site reads %v", seen)
	}
	noCanary(t, "the Viewer's timeline", []byte(p.everything(t, p.viewer)), map[string]string{"unlinked site's name": site.name})
}

// TestIssue3159_TwoHundredRunsAreDaysAndThreeFailures: criterion 4. The runs are
// written into the platform's own table over five past days, as #1935 does; the
// timeline reads them as it reads any.
func TestIssue3159_TwoHundredRunsAreDaysAndThreeFailures(t *testing.T) {
	p := newProject3159(t, "Runs")
	name, script := script3159(t, p.lead, "nightly", source3159(1), nil, nil)
	p.link("automation", script)
	issue1904Exec(t, devDB(t), `
		INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind, status, created_at, finished_at)
		SELECT 'acc3159_' || $2 || '_' || n, s.id, v.id, v.version, 'schedule', CASE WHEN n IN (5, 6, 100) THEN 'failed' ELSE 'succeeded' END, at, at
		  FROM scripts s JOIN script_versions v ON v.script_id = s.id AND v.version = s.version,
		       generate_series(0, 199) n,
		       LATERAL (SELECT (date_trunc('day', NOW() AT TIME ZONE 'UTC') - make_interval(days => 1 + n / 40) + make_interval(mins => 30 * (n % 40))) AT TIME ZONE 'UTC') x(at)
		 WHERE s.id = $1::uuid`, script, unique1579())

	day := func(back int) string { return time.Now().UTC().AddDate(0, 0, -back).Format(time.DateOnly) }
	within := "from=" + day(5) + "&to=" + day(1)
	rows := p.timeline(t, p.lead, map[string]any{"from": day(5), "to": day(1), "kinds": []string{"automation"}})
	if len(rows) != 5 {
		t.Fatalf("five days of runs are %d rows: %v", len(rows), rows)
	}
	ran, failed := 0, 0
	for i, e := range rows {
		runs := asMap(e["runs"])
		ran, failed = ran+int(number(t, runs, "runs")), failed+int(number(t, runs, "failed"))
		if e["action"] != "ran" || runs["day"] != day(i+1) || e["who"] != "Schedule" || e["name"] != name || asString(e["actor"]) != "" {
			t.Errorf("row %d reads %v", i, e)
		}
	}
	if ran != 200 || failed != 3 || rows[0]["summary"] != name+": 40 runs, 2 failed" || rows[4]["summary"] != name+": 40 runs, all succeeded" {
		t.Errorf("the rows add up to %d runs and %d failed: %v", ran, failed, rows)
	}

	first := asMap(rows[0]["runs"])
	open := p.portal(t, p.lead, "/runs?automation="+script+"&from="+url.QueryEscape(asString(first["from"]))+"&to="+url.QueryEscape(asString(first["to"])))
	runs := rows3187(t, open, "runs")
	bad := slices.DeleteFunc(slices.Clone(runs), func(r map[string]any) bool { return r["status"] != "failed" })
	if len(runs) != 40 || number(t, open, "total") != 40 || len(bad) != 2 || !strings.HasPrefix(asString(runs[0]["path"]), "/portal/automations/"+script+"/runs/acc3159_") {
		t.Errorf("a day opens to %d runs, %d failed: %v", len(runs), len(bad), open)
	}

	marks := p.portal(t, p.lead, "/marks?"+within)
	band := 0
	for _, d := range rows3187(t, marks, "days") {
		band += int(number(t, d, "runs"))
	}
	failures, _ := marks["failures"].([]any)
	if band != 200 || len(failures) != 3 || len(rows3187(t, marks, "days")) != 5 {
		t.Errorf("the band holds %d runs and %d failures: %v", band, len(failures), marks)
	}
	if kept := number(t, marks, "runs_kept_days"); kept < 1 {
		t.Errorf("it does not say how long runs are kept: %v", kept)
	}
}

// TestIssue3159_WorkTheReaderCannotOpenIsNowhere: criterion 5. A Viewer who can
// open none of the Lead's site, asset and prompt is shown no entry, count, name
// or filter choice of them, linked, unlinked or through a sub-project; an
// automation deleted since is shown to nobody; and the runs of one the project
// does not link are refused as ones that do not exist.
func TestIssue3159_WorkTheReaderCannotOpenIsNowhere(t *testing.T) {
	p := newProject3159(t, "Private")
	site := newSite2604(t, keyOwner2892, "acc3159-")
	site.publish(t, keyOwner2892, "one")
	asset, assetName := saveReport(t, p.lead, "3159")
	promptName := "acceptance-3159-" + unique1579()
	prompt := asString(p.lead.call("manage_prompt", map[string]any{
		"command": "create", "name": promptName, "display_name": promptName, "description": "Acceptance 3159.", "content": "Draft the note.", "scope": "personal",
	})["id"])
	t.Cleanup(func() {
		_, _, _ = p.lead.callRaw("manage_prompt", map[string]any{"command": "delete", "name": promptName})
	})
	gone, goneID := script3159(t, p.lead, "gone", source3159(1), nil, nil)
	if run := p.lead.call("run_script", map[string]any{"name": gone}); run["status"] != "succeeded" {
		t.Fatalf("running the automation: %v", run)
	}
	child := project2892(t, p.lead, "Private child", p.id)
	for _, project := range []string{p.id, child} {
		p.lead.call("manage_project", map[string]any{"command": "link", "project": project, "items": []any{
			map[string]any{"kind": "site", "item": site.name},
			map[string]any{"kind": "asset", "item": asset},
			map[string]any{"kind": "prompt", "item": prompt},
			map[string]any{"kind": "automation", "item": goneID},
		}})
	}
	seen := p.timeline(t, p.viewer, nil)
	if len(of3159(seen, "automation", "ran")) != 1 || len(of3159(seen, "automation", "saved")) != 1 {
		t.Fatalf("a Viewer does not see the automation everyone opens: %v", seen)
	}
	p.lead.call("manage_script", map[string]any{"command": "delete", "name": gone})

	hidden := map[string]string{"site": site.name, "asset's name": assetName, "asset's id": asset, "prompt's name": promptName, "prompt's id": prompt}
	nobodys := map[string]string{"deleted automation's name": gone, "deleted automation's id": goneID}
	lead, viewer := p.everything(t, p.lead), p.everything(t, p.viewer)
	noCanary(t, "the Viewer's timeline", []byte(viewer), hidden)
	noCanary(t, "the Viewer's timeline", []byte(viewer), nobodys)
	noCanary(t, "the Lead's timeline", []byte(lead), nobodys)
	for _, name := range []string{site.name, assetName, promptName} {
		if !strings.Contains(lead, name) {
			t.Errorf("the Lead, who opens %s, is not shown it", name)
		}
	}
	for _, rest := range []string{"", "?include_sub_projects=true"} {
		marks := p.portal(t, p.viewer, "/marks"+rest)
		if drawn := marked3159(t, marks); len(drawn) != 1 || drawn["project"] == 0 || len(rows3187(t, marks, "days")) != 0 {
			t.Errorf("the Viewer's drawing counts %v and %v", drawn, marks["days"])
		}
		if kinds := text2892(p.portal(t, p.viewer, "/filters"+rest)["kinds"]); kinds != `["project"]` {
			t.Errorf("the Viewer's filter offers %s", kinds)
		}
	}
	if linked := of3159(p.timeline(t, p.viewer, nil), "project", "linked"); len(linked) != 0 {
		t.Errorf("a link to work the Viewer cannot open is an entry for them: %v", linked)
	}

	// What is asked about by name is answered as if it were not there.
	_, other := script3159(t, p.lead, "elsewhere", source3159(1), nil, nil)
	refusals := map[string]bool{}
	for _, id := range []string{goneID, other, "00000000-0000-0000-0000-000000000000"} {
		status, out := p.viewer.rest(http.MethodGet, p.path("/timeline/runs?from=2026-01-01&to=2030-01-01&automation="+id), http.NoBody)
		refusals[fmt.Sprint(status, strings.ReplaceAll(text2892(out), id, "<id>"))] = true
		if status != http.StatusNotFound {
			t.Errorf("the runs of %s answered %d %v", id, status, out)
		}
	}
	if len(refusals) != 1 {
		t.Errorf("the refusals tell an automation that exists from one that does not: %v", refusals)
	}
	outsider := connectAs(t, keyOutsider2892)
	for _, rest := range []string{"", "/marks", "/filters", "/runs?from=2026-01-01&to=2030-01-01&automation=" + other} {
		_, here := outsider.rest(http.MethodGet, p.path("/timeline"+rest), http.NoBody)
		status, none := outsider.rest(http.MethodGet, "/api/v1/portal/projects/prj_none/timeline"+rest, http.NoBody)
		if status != http.StatusNotFound || strings.ReplaceAll(text2892(here), p.id, "prj_none") != text2892(none) {
			t.Errorf("someone on no team tells the project from none at %s: %v, %v", rest, here, none)
		}
	}
	here := feedbackAsk3196.ReplaceAllString(refused2892(t, outsider, map[string]any{"command": "timeline", "project": p.id}), "")
	if none := feedbackAsk3196.ReplaceAllString(refused2892(t, outsider, map[string]any{"command": "timeline", "project": "prj_none"}), ""); strings.ReplaceAll(here, p.id, "prj_none") != none {
		t.Errorf("the tool tells the project from none: %s, %s", here, none)
	}
}

// TestIssue3159_NoEntryHoldsAValue: an attribute's value, a run's input and
// output and a file's contents are in no answer and in no row of the project's
// history, and a managers-only attribute's change is the Lead's alone to see.
func TestIssue3159_NoEntryHoldsAValue(t *testing.T) {
	p := newProject3159(t, "Values")
	stamp := unique1579()
	code, rate := "CODE-"+stamp+`-"x"`, rate3156()
	readers, managers := "Reference "+stamp, "Margin "+stamp
	group := defineGroup3156(t, p.admin, "Engagement "+stamp, []string{"project"},
		map[string]any{"label": readers, "type": "text"}, map[string]any{"label": managers, "type": "money", "visibility": "managers"})
	p.do("update", map[string]any{"add_group": group, "attributes": map[string]any{group: map[string]any{
		"reference-" + stamp: code, "margin-" + stamp: rate + " USD",
	}}})
	if !strings.Contains(p.everything(t, p.lead), managers) {
		t.Error("the Lead does not see that the managers-only attribute changed")
	}

	input, output, body := "input-"+stamp+`-"é"`, "output-"+stamp+`-"é"`, "body-"+stamp+`-"é"`
	name, script := script3159(t, p.lead, "values", "def main():\n    \"\"\"Answers.\"\"\"\n    word = run.params[\"word\"]\n    print(word)\n    platform.result({\"said\": \"output-\" + word})\n",
		map[string]any{"word": "draft"}, map[string]any{"params": []any{map[string]any{"name": "word", "type": "string", "default": "none"}}})
	if run := p.lead.call("run_script", map[string]any{"name": name, "args": map[string]any{"word": input}}); run["status"] != "succeeded" {
		t.Fatalf("running the automation: %v", run)
	}
	asset := saveAsset1787(t, p.lead, "text/markdown", "# "+body)
	p.link("automation", script)
	p.link("asset", asset)

	lead, viewer := p.everything(t, p.lead), p.everything(t, p.viewer)
	canaries := map[string]string{"attribute's value": code, "managers-only value": rate, "run's input": input, "run's output": output, "file's contents": body}
	noCanary(t, "the Lead's timeline", []byte(lead), canaries)
	noCanary(t, "the Viewer's timeline", []byte(viewer), canaries)
	noCanary(t, "the Viewer's timeline", []byte(viewer), map[string]string{"managers-only attribute": managers})
	if !strings.Contains(viewer, readers) || len(of3159(p.timeline(t, p.viewer, nil), "project", "attribute_changed")) != 1 {
		t.Errorf("the Viewer sees other than the one change of the attribute every reader sees: %s", viewer)
	}
	if len(of3159(p.timeline(t, p.lead, nil), "automation", "ran")) != 1 {
		t.Errorf("the run is not an entry: %s", lead)
	}
	stored := platformText2539(t, `SELECT coalesce(string_agg(row_to_json(e)::text, E'\n'), '') FROM project_events e WHERE e.project_id = $1`, p.id)
	if !strings.Contains(stored, "attribute_changed") {
		t.Fatalf("the project's history holds no attribute change: %s", stored)
	}
	noCanary(t, "the project's stored history", []byte(stored), canaries)
}

// TestIssue3159_SubProjectsEntriesSayTheirProject: criterion 7.
func TestIssue3159_SubProjectsEntriesSayTheirProject(t *testing.T) {
	p := newProject3159(t, "Parent")
	child := project2892(t, p.lead, "Child", p.id)
	grandchild := project2892(t, p.lead, "Grandchild", child)
	_, script := script3159(t, p.lead, "below", source3159(1), nil, nil)
	p.lead.call("manage_project", map[string]any{"command": "link", "project": grandchild, "kind": "automation", "item": script})

	for _, e := range p.timeline(t, p.lead, nil) {
		if e["project"] != p.id {
			t.Errorf("without its sub-projects it lists an entry of %v", e["project"])
		}
	}
	all := p.timeline(t, p.lead, map[string]any{"include_sub_projects": true})
	created := map[string]string{}
	for _, e := range of3159(all, "project", "created") {
		created[asString(e["project"])] = asString(e["project_name"])
	}
	if len(created) != 3 || !strings.HasPrefix(created[child], "Child ") || !strings.HasPrefix(created[grandchild], "Grandchild ") {
		t.Errorf("the projects' creations are %v", created)
	}
	if saved := of3159(all, "automation", "saved"); len(saved) != 1 || saved[0]["project"] != grandchild {
		t.Errorf("the linked automation's entry is not its sub-project's: %v", saved)
	}
	if n := marked3159(t, p.portal(t, p.lead, "/marks?include_sub_projects=true"))["automation"]; n != 1 {
		t.Errorf("the drawing counts %d of the sub-project's automation", n)
	}
}

// TestIssue3159_TheHistoryOutlivesTheAuditLog: criterion 8. The project's audit
// rows are moved past the deployment's retention and the sweep is run; nothing
// waits for a clock.
func TestIssue3159_TheHistoryOutlivesTheAuditLog(t *testing.T) {
	p := newProject3159(t, "Kept")
	p.do("update", map[string]any{"description": "Changed for #3159"})
	before := ids3159(p.timeline(t, p.lead, nil))
	db := devDB(t)
	const mine = ` FROM audit_logs WHERE tool_name = 'manage_project' AND position($1 IN row_to_json(audit_logs)::text) > 0`
	count := func() string { return platformText2539(t, `SELECT count(*)::text`+mine, p.id) }
	pollUntil(t, "the project's audit rows", 30*time.Second, func() (bool, string) { n := count(); return n != "0", n + " rows" })

	const retention = 90 // what dev/platform.yaml keeps, so the sweep here takes nothing the deployment's own would not
	pollUntil(t, "the sweep of the project's audit rows", 30*time.Second, func() (bool, string) {
		// Rows are written behind the calls they record, so one may land between.
		issue1904Exec(t, db, `UPDATE audit_logs SET timestamp = NOW() - make_interval(days => $2)
			WHERE tool_name = 'manage_project' AND position($1 IN row_to_json(audit_logs)::text) > 0`, p.id, retention+10)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		if err := auditpg.New(db, auditpg.Config{RetentionDays: retention}).Cleanup(ctx); err != nil {
			t.Fatalf("the retention sweep: %v", err)
		}
		n := count()
		return n == "0", n + " rows left"
	})
	status, out := p.lead.rest(http.MethodGet, p.path("/timeline?limit=200"), http.NoBody)
	if status != http.StatusOK || !slices.Equal(ids3159(rows3187(t, out, "entries")), before) || len(before) < 3 {
		t.Errorf("after the audit rows expired the history is %d %v, want %v", status, out, before)
	}
}

// TestIssue3159_PagesNeitherRepeatNorSkip: criterion 9. Five links of one call
// stand at one moment, and a change is made while the pages are read.
func TestIssue3159_PagesNeitherRepeatNorSkip(t *testing.T) {
	p := newProject3159(t, "Pages")
	items := []any{}
	for range 5 {
		items = append(items, map[string]any{"kind": "asset", "item": saveAsset1787(t, p.lead, "text/markdown", "# Page "+unique1579())})
	}
	p.do("link", map[string]any{"items": items})
	whole := ids3159(p.timeline(t, p.lead, nil))
	if len(whole) < 12 {
		t.Fatalf("the project has %d entries: %v", len(whole), whole)
	}
	read, cursor := []string{}, ""
	for page := 0; page == 0 || cursor != ""; page++ {
		args := map[string]any{"command": "timeline", "project": p.id, "limit": 3}
		if cursor != "" {
			args["cursor"] = cursor
		}
		out := p.lead.call("manage_project", args)
		entries := rows3187(t, out, "entries")
		if len(entries) == 0 || len(entries) > 3 || page > len(whole) {
			t.Fatalf("page %d holds %d entries", page, len(entries))
		}
		read, cursor = append(read, ids3159(entries)...), asString(out["next_cursor"])
		if page == 0 {
			p.do("update", map[string]any{"description": "Changed while reading"})
		}
	}
	if !slices.Equal(read, whole) {
		t.Errorf("the pages read\n%v\nand the whole is\n%v", read, whole)
	}

	// Each form of kinds and of actions asks for the same.
	want := ids3159(p.timeline(t, p.lead, map[string]any{"kinds": []string{"asset"}, "actions": []string{"saved"}}))
	if len(want) != 5 {
		t.Fatalf("five assets' versions are %d entries", len(want))
	}
	for form, send := range map[string]func(string) any{
		"an array":         func(w string) any { return []any{w} },
		"a string of JSON": func(w string) any { return `["` + w + `"]` },
		"one word":         func(w string) any { return w },
	} {
		got := ids3159(p.timeline(t, p.lead, map[string]any{"kinds": send("asset"), "actions": send("saved")}))
		if !slices.Equal(got, want) {
			t.Errorf("sent as %s it answers %v, want %v", form, got, want)
		}
	}
	both := p.timeline(t, p.lead, map[string]any{"kinds": `["asset","project"]`})
	if len(both) != len(whole)+1 {
		t.Errorf("two kinds in a string of JSON are %d entries, want %d", len(both), len(whole)+1)
	}
	for _, bad := range []map[string]any{{"cursor": "not-a-cursor"}, {"kinds": []string{"nonsense"}}, {"from": "yesterday"}} {
		args := map[string]any{"command": "timeline", "project": p.id}
		maps.Copy(args, bad)
		refused2892(t, p.lead, args)
	}
}
