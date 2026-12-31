//go:build integration

package httpserver

// The wiring proof for #3740: the assembled platform on a real Postgres, driven
// by the MCP client and the portal's own routes. What happens in a project starts
// an automation, whose own changes, made through a session inside the process and
// through the portal's routes, are known as its own.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// told is a script that answers what it was told.
const told = `def main():
    """Answers what happened."""
    platform.result(run.project_event)
`

// project makes a project with an item in it.
func (p *person) project(name string) (id, ref string) {
	p.d.t.Helper()
	id, _ = p.call("manage_project", map[string]any{"command": "create", "name": name})["id"].(string)
	require.NotEmpty(p.d.t, id)
	return id, p.item(id, "Order the tills")
}

func (p *person) item(project, title string) string {
	p.d.t.Helper()
	made := p.call("manage_project", map[string]any{"command": "work_create", "project": project, "title": title, "state": "todo"})
	ref, _ := at(made, "work_item", "reference").(string)
	require.NotEmpty(p.d.t, ref, "%v", made)
	return ref
}

// at is a value inside an answer.
func at(v any, path ...any) any {
	for _, step := range path {
		switch s := step.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[s]
		case int:
			l, _ := v.([]any)
			if s >= len(l) {
				return nil
			}
			v = l[s]
		}
	}
	return v
}

func (p *person) state(ref, state string) {
	p.d.t.Helper()
	args := map[string]any{"command": "work_update", "ref": ref, "state": state}
	switch state {
	case "blocked":
		args["blocked_reason"] = "Waits for the paint"
	case "closed":
		args["outcome"] = "done"
	}
	p.call("manage_project", args)
}

// on runs a script for what happens in a project.
func (p *person) on(script, project string, settings map[string]any) string {
	p.d.t.Helper()
	args := map[string]any{"command": "handler_set", "name": script, "kind": "project", "project": project}
	for k, v := range settings {
		args[k] = v
	}
	id, _ := p.call("manage_script", args)["handler"].(string)
	require.NotEmpty(p.d.t, id)
	return id
}

// result is what a run answered.
func (p *person) result(run map[string]any) any {
	p.d.t.Helper()
	return p.call("manage_script", map[string]any{"command": "get_run", "run_id": run["run_id"]})["result"]
}

// settled waits until nothing that happened waits for its run and no run is open.
func (d *deployment) settled() {
	d.t.Helper()
	require.Eventually(d.t, func() bool {
		return d.count(`SELECT (SELECT COUNT(*) FROM project_handler_events) + (SELECT COUNT(*) FROM script_runs WHERE status IN ('pending', 'running'))`) == 0
	}, 60*time.Second, 100*time.Millisecond, "what happened is dealt with")
}

func ended(n int) func([]map[string]any) bool {
	return func(rs []map[string]any) bool { return len(withStatus(rs, "succeeded")) == n && len(rs) == n }
}

// TestRealDB_WhatHappensInAProjectStartsARun: an item that becomes Blocked starts
// one run that has the change with who made it and the values before and after,
// and a refused change, another state and a comment start none.
func TestRealDB_WhatHappensInAProjectStartsARun(t *testing.T) {
	d := deploy(t)
	id, ref := d.sam.project("Harbor Street")
	d.script(d.sam, "blocked", `[]`, told)
	handler := d.sam.on("blocked", id, map[string]any{"events": []any{"state"}, "only_when": []any{map[string]any{"what": "State", "is": "Blocked"}}})

	_, refused := d.sam.try("manage_project", map[string]any{"command": "work_update", "ref": ref, "state": "blocked", "blocked_reason": "x", "title": strings.Repeat("x", 5000)})
	require.NotEmpty(t, refused, "a title that long is refused, and the state with it")
	d.sam.state(ref, "closed")
	d.sam.state(ref, "blocked")
	runs := d.sam.runs("blocked", ended(1))
	assert.Equal(t, "project", runs[0]["trigger"])
	got := d.sam.result(runs[0])
	assert.Equal(t, handler, at(got, "handler"))
	require.Len(t, at(got, "changes"), 1)
	one := at(got, "changes", 0)
	assert.Equal(t, []any{"state", "closed", "blocked", ref, "Order the tills", "sam@example.com", true, "Harbor Street"}, []any{
		at(one, "event"), at(one, "before"), at(one, "after"), at(one, "item", "reference"), at(one, "item", "title"), at(one, "by", "email"), at(one, "by", "assistant"), at(one, "project", "name"),
	})
	d.settled()
	d.sam.runs("blocked", ended(1))

	status, page := d.sam.get("/api/v1/portal/projects/" + id + "/handlers")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []any{"blocked", true, 1.0, "succeeded", "sam@example.com"}, []any{
		at(page, "handlers", 0, "automation", "name"), at(page, "handlers", 0, "automation", "can_open"), at(page, "handlers", 0, "runs"),
		at(page, "handlers", 0, "last", "status"), at(page, "handlers", 0, "owner", "email"),
	})
	status, _ = d.kim.get("/api/v1/portal/projects/" + id + "/handlers")
	assert.Equal(t, http.StatusNotFound, status, "nobody outside the project")

	_, refused = d.kim.try("manage_script", map[string]any{"command": "handler_set", "name": "blocked", "owner_email": "sam@example.com", "kind": "project", "project": id, "events": []any{"state"}})
	require.NotEmpty(t, refused, "another person's script")
	d.script(d.kim, "nosy", `[]`, told)
	_, missing := d.kim.try("manage_script", map[string]any{"command": "handler_set", "name": "nosy", "kind": "project", "project": "prj_none", "events": []any{"state"}})
	_, refused = d.kim.try("manage_script", map[string]any{"command": "handler_set", "name": "nosy", "kind": "project", "project": id, "events": []any{"state"}})
	assert.Equal(t, missing, refused, "a project that is not there and one that is not theirs")
	assert.Contains(t, refused, "only a Lead of the project or an administrator")
	_, refused = d.kim.try("manage_script", map[string]any{"command": "handler_set", "name": "nosy", "kind": "project", "project": "all", "events": []any{"state"}})
	assert.Contains(t, refused, "only an administrator")
}

// TestRealDB_WhatAnAutomationChangesIsItsOwn: a run that closes the item it was
// told of starts no other of the same automation, through a tool and through the
// portal's own route; two automations that change each other's items stop after
// five steps, and the project's page says why.
func TestRealDB_WhatAnAutomationChangesIsItsOwn(t *testing.T) {
	d := deploy(t)
	id, ref := d.sam.project("Harbor Street")
	d.script(d.sam, "closer", `[]`, `def main():
    """Closes the item, and says so on it."""
    ref = run.project_event["changes"][0]["item"]["reference"]
    platform.call("manage_project", {"command": "work_update", "ref": ref, "state": "closed", "outcome": "done"})
    platform.call("manage_project", {"command": "comment_add", "ref": ref, "body": "Closed by the automation"})
`)
	d.sam.on("closer", id, map[string]any{"events": []any{"state", "comment"}})
	d.sam.state(ref, "blocked")
	d.sam.runs("closer", ended(1))
	d.settled()
	d.sam.runs("closer", ended(1))
	assert.Equal(t, 1, d.count(`SELECT COUNT(*) FROM project_events WHERE action = 'work_state' AND to_value = 'closed'`), "it did close it")

	other, first := d.sam.project("Workshop")
	for name, state := range map[string]string{"ping": "blocked", "pong": "todo"} {
		from := map[string]string{"ping": "To Do", "pong": "Blocked"}[name]
		reason := map[string]string{"ping": `, "blocked_reason": "again"`, "pong": ""}[name]
		d.script(d.sam, name, `[]`, fmt.Sprintf(`def main():
    """Changes what the other one changed."""
    platform.call("manage_project", {"command": "work_update", "ref": run.project_event["changes"][0]["item"]["reference"], "project": %q, "state": %q%s})
`, other, state, reason))
		d.sam.on(name, other, map[string]any{"events": []any{"state"}, "only_when": []any{map[string]any{"what": "State", "is": from}}})
	}
	d.sam.call("manage_project", map[string]any{"command": "work_update", "ref": first, "project": other, "state": "blocked", "blocked_reason": "start"})
	require.Eventually(t, func() bool {
		return d.count(`SELECT COUNT(*) FROM script_project_handlers WHERE not_run_why = 'chain'`) == 1
	}, 90*time.Second, 200*time.Millisecond, "the chain ends")
	d.settled()
	assert.Equal(t, 5, d.count(`SELECT COUNT(*) FROM script_project_runs WHERE project_id = $1`, other))
	_, page := d.sam.get("/api/v1/portal/projects/" + other + "/handlers")
	said := []any{at(page, "handlers", 0, "not_run", "reason"), at(page, "handlers", 1, "not_run", "reason")}
	assert.Contains(t, fmt.Sprint(said...), "a chain of automations stopped after 5 steps")
}

// TestRealDB_OneCallIsOneRun: entries added together are told together, each of
// them, and none of what somebody wrote is in the log or in the audit record of
// the run.
func TestRealDB_OneCallIsOneRun(t *testing.T) {
	d := deploy(t)
	id, ref := d.sam.project("Harbor Street")
	d.script(d.sam, "visits", `[]`, `def main():
    """Counts the entries."""
    platform.result({"notes": [c["after"]["note"] for c in run.project_event["changes"]], "log": run.project_event["changes"][0]["entry"]["logbook"]["label"]})
`)
	status, _ := d.root.http(http.MethodPost, "/api/v1/admin/logs", map[string]any{"log": map[string]any{
		"label": "Site visits", "on": []any{"project", "epic", "work_item"}, "every_project": true, "fields": []any{map[string]any{"label": "Hours", "type": "duration"}},
	}})
	require.Equal(t, http.StatusCreated, status)
	d.sam.on("visits", id, map[string]any{"events": []any{"entry", "comment"}, "only_when": []any{map[string]any{"what": "Logbook", "is": "site visits"}}})
	entries := make([]any, 50)
	for i := range entries {
		entries[i] = map[string]any{"log": "site-visits", "ref": ref, "values": map[string]any{"hours": "1h"}, "note": fmt.Sprintf("violet %d", i)}
	}
	d.sam.call("manage_project", map[string]any{"command": "log_add", "entries": entries, "again": true})
	runs := d.sam.runs("visits", ended(1))
	d.settled()
	d.sam.runs("visits", ended(1))
	got := d.sam.result(runs[0])
	require.Len(t, at(got, "notes"), 50)
	assert.Equal(t, []any{"violet 0", "violet 49", "Site visits"}, []any{at(got, "notes", 0), at(got, "notes", 49), at(got, "log")})

	d.script(d.sam, "answers", `[]`, `def main():
    """Reads a comment."""
    c = run.project_event["changes"][0]
    platform.result([c["comment"]["text"], c["item"]["reference"], c["by"]["email"]])
`)
	d.sam.on("answers", id, map[string]any{"events": []any{"comment"}})
	d.sam.call("manage_project", map[string]any{"command": "comment_add", "ref": ref, "body": "violet {{ comment }}"})
	said := d.sam.runs("answers", ended(1))
	assert.Equal(t, []any{"violet {{ comment }}", ref, "sam@example.com"}, d.sam.result(said[0]))

	run := runs[0]["run_id"]
	assert.Equal(t, 1, d.count(`SELECT COUNT(*) FROM script_runs WHERE id = $1 AND project_event::text LIKE '%violet%'`, run))
	assert.Equal(t, 0, d.count(`SELECT COUNT(*) FROM script_runs WHERE id = $1 AND (log_text LIKE '%violet%' OR error LIKE '%violet%')`, run), "the log")
	assert.Positive(t, d.count(`SELECT COUNT(*) FROM audit_logs a WHERE a::text LIKE '%' || $1::text || '%'`, run), "the run is audited")
	assert.Equal(t, 0, d.count(`SELECT COUNT(*) FROM audit_logs a WHERE a::text LIKE '%' || $1::text || '%' AND a::text LIKE '%violet%'`, run), "the audit record")
}
