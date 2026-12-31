//go:build integration

package notifybudget_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

// automation runs a script for the budgets of a project and those below it.
func (w *world) automation(project string) {
	w.t.Helper()
	w.exec(`WITH s AS (INSERT INTO scripts (name, owner_email) VALUES (md5(random()::text), 'dana@example.com') RETURNING id)
		INSERT INTO script_project_handlers (script_id, project_id, sub_projects, events) SELECT id, $1, TRUE, '{budget,entry}' FROM s`, project)
}

// handed is what the automations are to be told of budgets since it was asked
// last, after a pass a minute later: what each is on, the percentage, and the run
// it is of; and how many runs that starts.
func (w *world) handed() (said []string, calls int) {
	w.t.Helper()
	w.later()
	require.NoError(w.t, w.teller.Pass(ctx))
	rows, err := w.DB.QueryContext(ctx, `DELETE FROM project_handler_events WHERE event = 'budget' RETURNING COALESCE(NULLIF(item_id, ''), project_id) || ' ' || to_value || ' ' || run_id, call_id`)
	require.NoError(w.t, err)
	defer func() { _ = rows.Close() }()
	said = []string{}
	of := map[string]bool{}
	for rows.Next() {
		var one, call string
		require.NoError(w.t, rows.Scan(&one, &call))
		said, of[call] = append(said, one), true
	}
	require.NoError(w.t, rows.Err())
	return said, len(of)
}

// TestAutomationsAreToldOfABudgetOnceRealDB (#3740): each percentage once, what
// one entry reached together, also where nobody is sent a notice, and as the
// run's whose entry it was.
func TestAutomationsAreToldOfABudgetOnceRealDB(t *testing.T) {
	w := newWorld(t)
	w.automation(logtest.Website)
	item := w.Item(logtest.Shop, "", "Stock the shop")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	w.Set("project", logtest.Shop, `{"planning":{"estimate":"5h"}}`)
	w.hours(item.ID, "3h")
	said, _ := w.handed()
	assert.Empty(t, said)

	w.hours(item.ID, "5h")
	said, calls := w.handed()
	assert.ElementsMatch(t, []string{item.ID + " 80 ", logtest.Shop + " 100 "}, said)
	assert.Equal(t, 1, calls, "one entry reached both")
	assert.NotEmpty(t, w.got(), "the people are told as well")
	w.hours(item.ID, "1m")
	said, _ = w.handed()
	assert.Empty(t, said, "they know")

	w.teller.Notify = nil
	run := producedby.InRun(ctx, &producedby.Run{ID: "sr_1"})
	_, err := w.Logs.Add(run, logtest.Dana, []worklog.NewEntry{{Log: "time", ID: item.ID, Values: logtest.Values(`{"hours":"2h"}`)}}, true)
	require.NoError(t, err)
	said, _ = w.handed()
	assert.Equal(t, []string{item.ID + " 100 sr_1"}, said, "the run of an automation used it up, on a platform that sends no notices")

	// A person changed it too, so it is news to that automation as well.
	w.Set("work_item", item.ID, `{"planning":{"estimate":"14h"}}`)
	w.setIn(run, item.ID, `{"planning":{"estimate":"9h"}}`)
	said, _ = w.handed()
	assert.Equal(t, []string{item.ID + " 100 "}, said)
	w.setIn(run, item.ID, `{"planning":{"estimate":"8h"}}`)
	said, _ = w.handed()
	assert.Equal(t, []string{item.ID + " 100 sr_1"}, said, "another budget, which the run set")
}

func (w *world) setIn(ctx context.Context, item, values string) {
	w.t.Helper()
	require.NoError(w.t, w.Attributes.Set(ctx, attribute.Who(logtest.Dana), "work_item", item, attribute.Edit{Attributes: json.RawMessage(values)}))
}

// TestABudgetReachedBeforeIsNoNewsRealDB (#3740): people were told of it under the
// release before, which told no automation.
func TestABudgetReachedBeforeIsNoNewsRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	w.hours(item.ID, "8h")
	require.NotEmpty(t, w.told())
	w.exec(`DELETE FROM project_budget_told WHERE person = ''`)
	w.automation(logtest.Website)
	w.hours(item.ID, "1m")
	said, _ := w.handed()
	assert.Empty(t, said)
	w.hours(item.ID, "2h")
	said, _ = w.handed()
	assert.Equal(t, []string{item.ID + " 100 "}, said)
}
