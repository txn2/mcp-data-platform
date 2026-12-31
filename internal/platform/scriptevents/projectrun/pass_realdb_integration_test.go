//go:build integration

package projectrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// office is the projects of logtest with the runs that start in them, on a
// database that can stop.
type office struct {
	*logtest.World
	rules *Rules
	store *Store
}

func opened(t *testing.T) *office {
	t.Helper()
	w := logtest.New(t)
	person := func(email string, roles []string) project.Actor {
		return project.Actor{Email: email, Admin: slices.Contains(roles, "admin")}
	}
	names := func(context.Context, []string) (map[string]string, error) {
		return map[string]string{logtest.Mia.Email: "Mia Chen"}, nil
	}
	return &office{World: w, store: &Store{DB: w.Defs.DB}, rules: &Rules{
		Projects: w.Projects, Person: person, Names: names,
		Known: func(_ context.Context, email string) ([]project.Actor, bool, error) {
			return []project.Actor{person(email, nil)}, email != "key@example.com", nil
		},
		Happened: &happened.Reader{DB: w.Defs.DB, Projects: w, Logs: w.Defs.All, Names: names},
	}}
}

// events is what one replica starts runs with, for calls that ended this moment.
func (o *office) events() *Events {
	db := o.Defs.DB
	e := New(db, scriptstore.New(db), appstore.New(db), o.rules, func() time.Time { return time.Date(2027, time.January, 20, 12, 0, 0, 0, time.UTC) })
	e.Quiet = 0
	return e
}

func (o *office) pass() {
	o.T.Helper()
	require.NoError(o.T, o.events().Pass(o.T.Context()))
}

// automation saves a script of who's with a handler, which is Dana's unless h
// says whose.
func (o *office) automation(who, name string, h Handler) *Handler {
	o.T.Helper()
	sc := &script.Script{Name: name, Source: "def main():\n    print(1)\n", OwnerEmail: who, Enabled: true}
	require.NoError(o.T, scriptstore.New(o.DB).Create(o.T.Context(), sc, script.Author{Email: who}))
	h.ScriptID, h.Enabled = sc.ID, true
	if h.SetBy == "" {
		h.SetBy = logtest.Dana.Email
	}
	out, err := o.store.Add(o.T.Context(), &h)
	require.NoError(o.T, err)
	return out
}

func (o *office) exec(query string, args ...any) {
	o.T.Helper()
	_, err := o.DB.ExecContext(o.T.Context(), query, args...)
	require.NoError(o.T, err)
}

func (o *office) count(query string, args ...any) (n int) {
	o.T.Helper()
	require.NoError(o.T, o.DB.QueryRowContext(o.T.Context(), query, args...).Scan(&n))
	return n
}

// waits is how many events no run was started for yet.
func (o *office) waits() int { return o.count(`SELECT COUNT(*) FROM project_handler_events`) }

func (o *office) now(h *Handler) *Handler {
	o.T.Helper()
	out, err := o.store.Handler(o.T.Context(), h.ID)
	require.NoError(o.T, err)
	return out
}

// started is the titles each run of a handler was told of, the first run first.
func (o *office) started(h *Handler) (runs []string, told [][]string) {
	o.T.Helper()
	rows, err := o.DB.QueryContext(o.T.Context(), `SELECT id, project_event FROM script_runs WHERE script_id = $1 AND trigger_kind = 'project' ORDER BY created_at, id`, h.ScriptID)
	require.NoError(o.T, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var raw []byte
		require.NoError(o.T, rows.Scan(&id, &raw))
		var event struct {
			Handler string `json:"handler"`
			Changes []struct {
				Item struct {
					Title string `json:"title"`
				} `json:"item"`
			} `json:"changes"`
		}
		require.NoError(o.T, json.Unmarshal(raw, &event))
		assert.Equal(o.T, h.ID, event.Handler)
		titles := []string{}
		for _, c := range event.Changes {
			titles = append(titles, c.Item.Title)
		}
		runs, told = append(runs, id), append(told, titles)
	}
	require.NoError(o.T, rows.Err())
	return runs, told
}

func (o *office) told(h *Handler) [][]string {
	_, told := o.started(h)
	return told
}

var created = []string{projectevent.OnCreated}

// TestOneCallStartsOneRunRealDB (#3740): with two replicas that look at once, and
// not before the call is over.
func TestOneCallStartsOneRunRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(logtest.Dana.Email, "tell", Handler{Project: logtest.Website, SubProjects: true, Events: created})
	alone := o.automation(logtest.Dana.Email, "alone", Handler{Project: logtest.Website, Events: created})
	narrow := o.automation(logtest.Dana.Email, "narrow", Handler{Project: logtest.Website, SubProjects: true, Events: created, OnlyWhen: []happened.Condition{{What: happened.AboutState, Is: "blocked"}}})
	o.Item(logtest.Shop, "", "Stock the shelves")

	early := o.events()
	early.Quiet = time.Hour
	require.NoError(t, early.Pass(t.Context()))
	assert.Empty(t, o.told(h), "more of the call may come")

	one, other := o.events(), o.events()
	for _, err := range testdb.AtOnce(t, o.DB, `SELECT 1 FROM project_handler_events FOR UPDATE`,
		func() error { return one.Pass(t.Context()) }, func() error { return other.Pass(t.Context()) }) {
		require.NoError(t, err)
	}
	o.pass()
	assert.Equal(t, [][]string{{"Stock the shelves"}}, o.told(h))
	assert.Empty(t, o.told(alone), "it leaves sub-projects out")
	assert.Empty(t, o.told(narrow))
	assert.Nil(t, o.now(narrow).NotRun, "what is none of the handler's is not said")
	assert.Zero(t, o.waits())
	runs, _ := o.started(h)
	assert.Equal(t, runs[0], o.now(h).Last.RunID)
	assert.Equal(t, 1, o.count(`SELECT COUNT(*) FROM script_runs WHERE id = $1 AND status = 'pending' AND requested_by = $2 AND data_handlers = ARRAY[$3]::uuid[]`, runs[0], logtest.Dana.Email, h.ID))
	assert.Equal(t, 1, o.count(`SELECT COUNT(*) FROM script_project_runs WHERE run_id = $1 AND project_id = $2`, runs[0], logtest.Shop))

	on, err := o.store.OnProject(t.Context(), logtest.Shop)
	require.NoError(t, err)
	require.Len(t, on, 2, "those that run for the projects below")
	assert.Equal(t, []any{"narrow", 0, (*LastRun)(nil)}, []any{on[0].Script, on[0].Runs, on[0].LastRun})
	assert.Equal(t, []any{"tell", logtest.Dana.Email, 1, runs[0], "pending", "project"}, []any{on[1].Script, on[1].Owner, on[1].Runs, on[1].LastRun.ID, on[1].LastRun.Status, on[1].LastRun.Trigger})
	on, err = o.store.OnProject(t.Context(), logtest.Harbor)
	require.NoError(t, err)
	assert.Empty(t, on)
}

// TestAnAutomationDoesNotAnswerItselfRealDB (#3740): what a script's own run
// changed starts it no more, and a chain of automations ends after MaxSteps.
func TestAnAutomationDoesNotAnswerItselfRealDB(t *testing.T) {
	o := opened(t)
	first := o.automation(logtest.Dana.Email, "first", Handler{Project: logtest.Website, Events: created})
	second := o.automation(logtest.Dana.Email, "second", Handler{Project: logtest.Website, Events: created})
	o.Item(logtest.Website, "", "By a person")
	o.pass()
	runs, _ := o.started(first)
	require.Len(t, runs, 1)

	by := func(title string) {
		o.Item(logtest.Website, "", title)
		o.exec(`UPDATE project_handler_events SET run_id = $1`, runs[0])
		o.pass()
	}
	by("By the first")
	assert.Equal(t, [][]string{{"By a person"}}, o.told(first))
	assert.Equal(t, [][]string{{"By a person"}, {"By the first"}}, o.told(second))
	next, _ := o.started(second)
	assert.Equal(t, 1, o.count(`SELECT COUNT(*) FROM script_runs WHERE id = $1 AND data_handlers = ARRAY[$2, $3]::uuid[]`, next[1], first.ID, second.ID), "what led to it")

	o.exec(`UPDATE script_runs SET data_handlers = array_fill($2::uuid, ARRAY[$3::int]) WHERE id = $1`, runs[0], first.ID, MaxSteps)
	by("By the fifth in a row")
	assert.Len(t, o.told(second), 2)
	missed := o.now(second).NotRun
	require.NotNil(t, missed)
	assert.Equal(t, []any{1, "a chain of automations stopped after 5 steps: each of them ran for what the one before it changed", false}, []any{missed.Count, missed.Reason, missed.OfScript()})
	o.Item(logtest.Website, "", "By a person again")
	o.pass()
	assert.Len(t, o.told(second), 3)
	assert.NotNil(t, o.now(second).NotRun, "said for a day though it runs again")
}

// TestWhyNoRunStartedRealDB (#3740): each reason is kept with the handler and how
// often, a change is dealt with all the same, and a database that stops on the
// way leaves it for the next look.
func TestWhyNoRunStartedRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(logtest.Dana.Email, "tell", Handler{Project: logtest.Website, Events: created})
	outside := o.automation(logtest.Olu.Email, "outside", Handler{Project: logtest.Website, Events: created})
	every := o.automation(logtest.Olu.Email, "every", Handler{Events: created, SetBy: "key@example.com", SetRoles: []string{"admin"}})
	few := o.events()
	few.MaxInAnHour = 1
	for _, title := range []string{"One", "Two", "Three"} {
		o.Item(logtest.Website, "", title)
	}
	require.NoError(t, few.Pass(t.Context()))
	assert.Len(t, o.told(h), 1)
	assert.Equal(t, []any{2, "the project started 1 runs in the last hour, the most it may"}, []any{o.now(h).NotRun.Count, o.now(h).NotRun.Reason})
	assert.Empty(t, o.told(outside))
	assert.Equal(t, []any{3, "whoever saved the automation last does not open the project", true}, []any{o.now(outside).NotRun.Count, o.now(outside).NotRun.Reason, o.now(outside).NotRun.OfScript()})
	assert.Nil(t, o.now(every).NotRun, "a handler of every project is of those its author opens")
	o.exec(`UPDATE script_project_handlers SET not_run_at = not_run_at - INTERVAL '25 hours' WHERE id = $1`, h.ID)
	o.Item(logtest.Website, "", "The day after")
	o.pass()
	assert.Nil(t, o.now(h).NotRun)

	o.exec(`UPDATE scripts SET enabled = FALSE WHERE id = $1`, h.ScriptID)
	o.exec(`DELETE FROM script_project_handlers WHERE id IN ($1, $2)`, outside.ID, every.ID)
	o.Item(logtest.Website, "", "With the script off")
	e := o.events()
	state := func() string {
		return fmt.Sprint(o.waits(), o.count(`SELECT COUNT(*) FROM script_runs`), o.count(`SELECT not_run_count FROM script_project_handlers WHERE id = $1`, h.ID))
	}
	o.Stops.EachStatement(t, state, func() error { return e.Pass(t.Context()) })
	require.NotNil(t, o.now(h).NotRun)
	assert.True(t, o.now(h).NotRun.OfScript())
	assert.Zero(t, o.waits())
	o.exec(`UPDATE scripts SET enabled = TRUE WHERE id = $1`, h.ScriptID)
	o.Item(logtest.Website, "", "On again")
	o.pass()
	assert.Nil(t, o.now(h).NotRun)

	o.Item(logtest.Website, "", "For a handler that is gone")
	require.NoError(t, o.store.Delete(t.Context(), h.ID))
	o.pass()
	assert.Zero(t, o.waits())
}

// TestAHandlerEndsWithTheRightToItRealDB (#3740): the handler of somebody who
// leads the project no more is stopped with what waits for it, in one step.
func TestAHandlerEndsWithTheRightToItRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(logtest.Mia.Email, "told", Handler{Project: logtest.Website, Events: created, SetBy: logtest.Mia.Email})
	o.Item(logtest.Website, "", "One")
	e := o.events()
	o.Stops.EachStatement(t, func() string { return fmt.Sprint(o.waits(), o.now(h).Enabled) }, func() error { return e.Pass(t.Context()) })
	now := o.now(h)
	assert.Equal(t, []any{false, "Mia Chen no longer leads this project. A Lead can add it again."}, []any{now.Enabled, now.Stopped})
	assert.Zero(t, o.waits())
	assert.Empty(t, o.told(h))
	o.Item(logtest.Website, "", "Two")
	assert.Zero(t, o.waits(), "a handler that is off is told nothing")
}

// TestStoreRealDB (#3740): what a change of a handler keeps, whose it is after it,
// and that every read and change says when the database stops.
func TestStoreRealDB(t *testing.T) {
	o := opened(t)
	ctx := t.Context()
	h := o.automation(logtest.Dana.Email, "tell", Handler{Project: logtest.Website, Events: created, Environment: "prod"})
	assert.Equal(t, []any{"Website", "prod", logtest.Dana.Email, logtest.Dana.Email, []happened.Condition{}}, []any{h.ProjectName, h.Environment, h.SetBy, h.CreatedBy, h.OnlyWhen})
	n, err := o.store.Count(ctx, h.ScriptID)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	h.SetBy, h.SetRoles, h.Project, h.SubProjects = logtest.Admin.Email, []string{"admin"}, "", true
	h.Events, h.OnlyWhen, h.Enabled = []string{projectevent.OnState}, []happened.Condition{{What: happened.AboutState, Is: "Blocked"}}, false
	require.NoError(t, o.store.Change(ctx, h))
	now := o.now(h)
	assert.Equal(t, []any{"", []string{"state"}, h.OnlyWhen, false, logtest.Admin.Email, logtest.Dana.Email}, []any{now.Project, now.Events, now.OnlyWhen, now.Enabled, now.SetBy, now.CreatedBy})
	require.NoError(t, o.store.Enable(ctx, h.ID, logtest.Dana.Email, nil))
	require.NoError(t, o.store.Disable(ctx, h.ID, logtest.Mia.Email))
	require.NoError(t, o.store.Move(ctx, h.ID, "dev", logtest.Mia.Email))
	now = o.now(h)
	assert.Equal(t, []any{logtest.Dana.Email, logtest.Mia.Email, false, "dev"}, []any{now.SetBy, now.UpdatedBy, now.Enabled, now.Environment}, "whoever turns it off does not have it")

	h.Project = "prj_none"
	require.ErrorIs(t, o.store.Change(ctx, h), ErrNoProject)
	_, err = o.store.Add(ctx, h)
	require.ErrorIs(t, err, ErrNoProject)
	gone := "00000000-0000-0000-0000-000000000000"
	_, err = o.store.Handler(ctx, gone)
	require.ErrorIs(t, err, scriptevents.ErrHandlerNotFound)
	for _, err := range []error{o.store.Delete(ctx, gone), o.store.Enable(ctx, gone, "", nil), o.store.Disable(ctx, gone, ""), o.store.Move(ctx, gone, "", "")} {
		require.ErrorIs(t, err, scriptevents.ErrHandlerNotFound)
	}
	o.Stops.EachRead(t, "the handlers", func() error {
		_, one := o.store.Handler(ctx, h.ID)
		_, all := o.store.OnProject(ctx, logtest.Website)
		_, count := o.store.Count(ctx, h.ScriptID)
		return errors.Join(one, all, count, o.store.Move(ctx, h.ID, "dev", logtest.Mia.Email))
	})
}

// TestTheLoopsStartRunsRealDB (#3740): what the server starts looks by itself, for
// what happened and for work that became late, until it is stopped.
func TestTheLoopsStartRunsRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(logtest.Dana.Email, "tell", Handler{Project: logtest.Website, Events: []string{projectevent.OnLate}})
	item := o.Item(logtest.Website, "", "Order the tills")
	due := "2027-01-19"
	_, err := o.Work.UpdateItem(t.Context(), logtest.Dana, item.ID, "", workitem.ItemChange{Due: &due})
	require.NoError(t, err)
	e := o.events()
	e.Start(t.Context())
	e.Start(t.Context())
	require.Eventually(t, func() bool { return len(o.told(h)) == 1 }, 20*time.Second, 50*time.Millisecond)
	e.Stop()
	e.Stop()
	assert.Equal(t, [][]string{{"Order the tills"}}, o.told(h))
	var none *Events
	none.Start(t.Context())
	none.Stop()
}

// TestReadingWhatHappenedStopsRealDB: a call that cannot be read is an error, and
// the next look has it.
func TestReadingWhatHappenedStopsRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(logtest.Dana.Email, "tell", Handler{Project: logtest.Website, Events: created})
	o.Item(logtest.Website, "", "One")
	closed, err := sql.Open("postgres", "")
	require.NoError(t, err)
	require.NoError(t, closed.Close())
	e := o.events()
	o.rules.Happened.DB = closed
	require.ErrorContains(t, e.Pass(t.Context()), "starting the runs of what happened in projects")
	assert.Equal(t, 1, o.waits())
	o.rules.Happened.DB = o.DB
	require.NoError(t, e.Pass(t.Context()))
	assert.Len(t, o.told(h), 1)
}
