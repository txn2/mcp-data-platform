//go:build integration

package projectwire

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/pkg/auth"
)

// TestTheToolDoesWhatThePortalDoesRealDB (#3742): each command that is a route
// of the portal changes what the portal shows, and refuses a Member and a
// Viewer in the words the portal refuses them in.
func TestTheToolDoesWhatThePortalDoesRealDB(t *testing.T) {
	o := opened(t)
	// A key acts under an address of its own.
	o.ask(priya, 200, http.MethodPost, "/projects/"+o.web+"/members", `{"members":[{"email":"`+auth.SyntheticEmail("priya")+`","role":"lead"}]}`)
	o.ask(priya, 200, http.MethodPost, "/projects/"+o.other+"/members", `{"members":[{"persona":"web-team","role":"viewer"}]}`)
	o.admin(200, http.MethodPost, "/attribute-groups", `{"label":"Planning","kinds":["work_item","epic"]}`)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Estimate","type":"duration"}`)
	o.admin(201, http.MethodPost, "/logs", `{"log":{"label":"Time","on":["project","epic","work_item"],"others":"leads","fields":[{"label":"Hours","type":"duration"}]}}`)

	// A Lead's commands, which a Member and a Viewer are refused as the portal does.
	for _, c := range []struct {
		args         map[string]any
		method, path string
		body         string
	}{
		{map[string]any{"command": "log_on", "log": "time"}, http.MethodPut, "/logs/time", `{"on":true}`},
		{map[string]any{"command": "log_off", "log": "time"}, http.MethodPut, "/logs/time", `{"on":false}`},
		{map[string]any{"command": "group_on", "group": "planning", "kind": "epic"}, http.MethodPut, "/attribute-groups/planning", `{"kind":"epic","on":true}`},
		{map[string]any{"command": "group_off", "group": "planning", "kind": "epic"}, http.MethodPut, "/attribute-groups/planning", `{"kind":"epic","on":false}`},
	} {
		for _, project := range []string{o.web, o.other} {
			c.args["project"] = project
			said, failed := o.tool(sam, c.args)
			assert.True(t, failed, "%v: %s", c.args, said)
			refusal := str(o.ask(sam, http.StatusForbidden, c.method, "/projects/"+project+c.path, c.body)["detail"])
			assert.Contains(t, said, refusal, c.args)
		}
		c.args["project"] = o.web
		o.answered(priya, c.args)
		_, failed := o.tool(sam, map[string]any{"command": c.args["command"], "project": "prj_none", "log": "time", "group": "planning", "kind": "epic"})
		assert.True(t, failed)
	}

	// A logbook is on where the tool turned it on.
	item := o.work(sam, o.web, `{"title":"Order the tills"}`)
	ref := str(item["reference"])
	add := map[string]any{"command": "log_add", "ref": ref, "log": "time", "values": map[string]any{"hours": "1h"}}
	_, failed := o.tool(sam, add)
	assert.True(t, failed, "the logbook is off")
	o.answered(priya, map[string]any{"command": "log_on", "project": o.web, "log": "time"})
	entry := str(within(o.answered(sam, add), "entries", 0, "id"))
	o.answered(sam, map[string]any{"command": "log_update", "entry": entry, "values": map[string]any{"hours": "2h"}})
	history := o.answered(sam, map[string]any{"command": "log_history", "entry": entry})
	assert.Equal(t, o.get(sam, "/log-entries/"+entry+"/history"), history)
	o.answered(sam, map[string]any{"command": "log_remove", "entry": entry})
	said, failed := o.tool(priya, map[string]any{"command": "log_restore", "entry": entry})
	assert.True(t, failed)
	assert.Contains(t, said, "you have not deleted this entry")
	o.answered(sam, map[string]any{"command": "log_restore", "entry": entry})
	assert.Equal(t, "2h", within(o.get(sam, "/logged?kind=work_item&id="+str(item["id"])), "logs", 0, "totals", 0, "text"))
	_, failed = o.tool(sam, map[string]any{"command": "log_restore", "entry": entry})
	assert.True(t, failed, "put back once")

	// Pages: moved, read as they were, and deleted.
	page := func(title string) string {
		return str(within(o.answered(sam, map[string]any{"command": "add_page", "project": o.web, "title": title, "body": "One."}), "page_id"))
	}
	plan, notes := page("Plan"), page("Notes")
	require.NotEmpty(t, notes)
	o.answered(sam, map[string]any{"command": "page_move", "project": o.web, "page": notes, "parent": plan})
	assert.Equal(t, plan, o.get(sam, "/projects/"+o.web+"/pages/"+notes)["parent_page_id"])
	o.answered(sam, map[string]any{"command": "update_page", "project": o.web, "page": notes, "body": "Two."})
	versions := o.answered(sam, map[string]any{"command": "page_versions", "project": o.web, "page": notes})
	assert.Equal(t, 2.0, versions["total"])
	assert.Equal(t, "One.", o.answered(sam, map[string]any{"command": "page_versions", "project": o.web, "page": notes, "version": 1})["body"])
	o.answered(sam, map[string]any{"command": "page_remove", "project": o.web, "page": plan})
	assert.Empty(t, o.get(sam, "/projects/"+o.web+"/pages/"+notes)["parent_page_id"], "the page below stays, one level up")
	o.ask(sam, http.StatusNotFound, http.MethodGet, "/projects/"+o.web+"/pages/"+plan, "")
	kept := str(o.ask(priya, 200, http.MethodPost, "/projects/"+o.other+"/pages", `{"title":"Kept","body":"One."}`)["id"])
	for _, args := range []map[string]any{{"command": "page_remove"}, {"command": "page_move", "parent": ""}} {
		args["project"], args["page"] = o.other, kept
		said, failed := o.tool(sam, args)
		assert.True(t, failed, "a Viewer changes no page: %s", said)
	}

	// Everything closed before a day, in one call; a Member's is refused.
	o.ask(sam, 200, http.MethodPatch, "/projects/"+o.web+"/work/"+ref, `{"state":"closed","outcome":"done"}`)
	_, err := o.p.DB().ExecContext(t.Context(), `UPDATE item_attribute_values SET set_at = NOW() - interval '40 days' WHERE item_id = $1`, item["id"])
	require.NoError(t, err)
	before := map[string]any{"command": "work_archive", "project": o.web, "closed_before": time.Now().AddDate(0, 0, -30).Format(time.DateOnly)}
	_, failed = o.tool(sam, before)
	assert.True(t, failed)
	first := o.answered(priya, before)
	assert.Equal(t, []any{1.0, true}, []any{first["count"], first["archived"]})
	assert.Equal(t, 0.0, o.answered(priya, before)["count"])
	assert.NotEmpty(t, within(o.get(sam, "/projects/"+o.web+"/work/"+ref), "work_item", "archived_at"))
}

// TestACommandIsAuditedOnceRealDB (#3742): a command that is a route of the portal
// has the row of the tool's call and none beside it, and the same change made in
// the portal has its own.
func TestACommandIsAuditedOnceRealDB(t *testing.T) {
	o := opened(t)
	o.ask(priya, 200, http.MethodPost, "/projects/"+o.web+"/members", `{"members":[{"email":"`+auth.SyntheticEmail("priya")+`","role":"lead"}]}`)
	o.admin(200, http.MethodPost, "/attribute-groups", `{"label":"Planning","kinds":["work_item","epic"]}`)
	o.admin(201, http.MethodPost, "/logs", `{"log":{"label":"Time","on":["project"],"fields":[{"label":"Hours","type":"duration"}]}}`)
	page := str(o.ask(sam, 200, http.MethodPost, "/projects/"+o.web+"/pages", `{"title":"Plan","body":"One."}`)["id"])
	// rows is the changes in the audit log after the first n, once last is there.
	rows := func(n int, last string) []string {
		var out []string
		require.Eventually(t, func() bool {
			out = nil
			require.NoError(t, worklog.Reading{DB: o.p.DB(), What: "the audit log"}.Each(t.Context(), `
				SELECT tool_name || ' ' || source || ' ' || COALESCE(parameters->>'command', parameters->>'action') FROM audit_logs
				 WHERE parameters->>'command' IS NOT NULL OR parameters->>'action' IS NOT NULL ORDER BY timestamp, id OFFSET $1`, func(scan func(...any) error) error {
				var row string
				err := scan(&row)
				out = append(out, row)
				return err
			}, n))
			return slices.Contains(out, last)
		}, 10*time.Second, 20*time.Millisecond, "%v", out)
		return out
	}
	o.ask(priya, 200, http.MethodPut, "/projects/"+o.web+"/logs/time", `{"on":true}`)
	o.ask(priya, 200, http.MethodPut, "/projects/"+o.web+"/attribute-groups/planning", `{"kind":"epic","on":true}`)
	o.ask(sam, 200, http.MethodPost, "/projects/"+o.web+"/pages/"+page+"/move", `{"under":"","before":""}`)
	byHand := rows(0, "logs portal turn_log")
	assert.Contains(t, byHand, "attributes portal turn_attribute_group")

	o.answered(priya, map[string]any{"command": "log_off", "project": o.web, "log": "time"})
	o.answered(priya, map[string]any{"command": "group_off", "project": o.web, "group": "planning", "kind": "epic"})
	o.answered(sam, map[string]any{"command": "page_move", "project": o.web, "page": page, "parent": ""})
	o.answered(sam, map[string]any{"command": "list"})
	byTool := rows(len(byHand), "manage_project mcp list")
	assert.ElementsMatch(t, []string{"manage_project mcp log_off", "manage_project mcp group_off", "manage_project mcp page_move", "manage_project mcp list"}, byTool)
}
