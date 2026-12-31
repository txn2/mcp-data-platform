//go:build integration

package projecteventwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// office is the list of what a project starts, for the people of logtest.
type office struct {
	*logtest.World
	api *api
	mux *http.ServeMux
}

type caller struct{}

func opened(t *testing.T) *office {
	t.Helper()
	w := logtest.New(t)
	o := &office{World: w, mux: http.NewServeMux()}
	d := Deps{
		Wrap: func(h http.Handler) http.Handler { return h }, Projects: w.Projects, Logs: w.Logs,
		Person: func(email string, roles []string) project.Actor {
			return project.Actor{Email: email, External: slices.Contains(roles, "guest")}
		},
		IsAdmin: func(roles []string) bool { return slices.Contains(roles, "admin") },
		Actor: func(ctx context.Context) (project.Actor, bool) {
			a, ok := ctx.Value(caller{}).(project.Actor)
			return a, ok
		},
	}
	o.api = &api{Deps: d, store: &projectrun.Store{DB: w.Defs.DB}, rules: &projectrun.Rules{
		Projects: w.Projects, Person: func(email string, roles []string) project.Actor { return person(d, email, roles) },
		Known: known(d, func(context.Context, string) ([][]string, error) { return [][]string{{"web"}}, nil }),
		Names: func(context.Context, []string) (map[string]string, error) {
			return map[string]string{logtest.Dana.Email: "Dana Lee", logtest.Mia.Email: "Mia Chen"}, nil
		},
	}}
	o.api.register(o.mux)
	return o
}

func (o *office) automation(name, display string, h projectrun.Handler) *projectrun.Handler {
	o.T.Helper()
	sc := &script.Script{Name: name, DisplayName: display, Source: "def main():\n    print(1)\n", OwnerEmail: "Dana@example.com", Enabled: true}
	require.NoError(o.T, scriptstore.New(o.DB).Create(o.T.Context(), sc, script.Author{Email: logtest.Dana.Email}))
	h.ScriptID, h.Enabled = sc.ID, true
	out, err := o.api.store.Add(o.T.Context(), &h)
	require.NoError(o.T, err)
	return out
}

func (o *office) exec(query string, args ...any) {
	o.T.Helper()
	_, err := o.DB.ExecContext(o.T.Context(), query, args...)
	require.NoError(o.T, err)
}

// ran keeps a run a handler started for the project Website.
func (o *office) ran(h *projectrun.Handler, id, status, cause, says string) {
	o.T.Helper()
	o.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind, status, failure_cause, error, params, requested_by, finished_at)
		SELECT $1, v.script_id, v.id, v.version, 'project', $3, $4, $5, '{}', 'dana@example.com', NOW() FROM script_versions v WHERE v.script_id = $2 LIMIT 1`, id, h.ScriptID, status, cause, says)
	o.exec(`INSERT INTO script_project_runs (run_id, project_id, handler_id) VALUES ($1, $2, $3)`, id, logtest.Website, h.ID)
}

// asks reads the list of a project as who, who opens the pages of automations or
// does not.
func (o *office) asks(who project.Actor, id string, automations bool, status int) []Handler {
	o.T.Helper()
	areas := persona.FullPortalAccess()
	if !automations {
		areas.Automations = new(bool)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/projects/"+id+"/handlers", http.NoBody)
	ctx := portalperm.WithAccess(r.Context(), areas)
	if who.Email != "" {
		ctx = context.WithValue(ctx, caller{}, who)
	}
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, r.WithContext(ctx))
	require.Equal(o.T, status, w.Code, w.Body.String())
	var out Handlers
	require.NoError(o.T, json.Unmarshal(w.Body.Bytes(), &out))
	return out.Handlers
}

// TestTheListOfWhatAProjectStartsRealDB (#3740): for who opens the project, with the
// words of a failure for who opens automations and its kind for the rest.
func TestTheListOfWhatAProjectStartsRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation("tell", "Tell the team", projectrun.Handler{Project: logtest.Website, Events: []string{projectevent.OnState}, SetBy: logtest.Dana.Email})
	o.asks(project.Actor{}, logtest.Website, true, http.StatusNotFound)
	o.asks(logtest.Olu, logtest.Website, true, http.StatusNotFound)
	got := o.asks(logtest.Vic, logtest.Website, false, http.StatusOK)
	require.Len(t, got, 1)
	assert.Equal(t, Handler{
		Handler: h.ID, Enabled: true, Events: []string{"state"}, OnlyWhen: []happened.Condition{},
		Automation: Automation{ID: h.ScriptID, Name: "Tell the team"}, Owner: Person{Email: "Dana@example.com", Name: "Dana Lee"},
	}, got[0])
	assert.True(t, o.asks(logtest.Vic, logtest.Website, true, http.StatusOK)[0].Automation.CanOpen)

	const says = "line 12: the ledger has no March"
	n := 0
	for _, c := range []struct{ status, cause, error, want string }{
		{script.RunStatusSucceeded, "", "", script.RunStatusSucceeded},
		{script.RunStatusPending, "", "", script.RunStatusRunning},
		{script.RunStatusFailed, runstate.CauseScript, says, script.RunStatusFailed},
		{script.RunStatusCanceled, "", "", script.RunStatusFailed},
	} {
		n++
		o.ran(h, "sr_"+c.status, c.status, c.cause, c.error)
		o.exec(`UPDATE script_project_runs SET started_at = NOW() + $2 * INTERVAL '1 minute' WHERE run_id = $1`, "sr_"+c.status, n)
		full, kind := o.asks(logtest.Dana, logtest.Website, true, http.StatusOK)[0], o.asks(logtest.Vic, logtest.Website, false, http.StatusOK)[0]
		require.NotNil(t, full.Last)
		assert.Equal(t, []any{"sr_" + c.status, c.want, n}, []any{full.Last.ID, full.Last.Status, full.Runs})
		if c.error != "" {
			assert.Contains(t, full.Last.Error, says)
			assert.NotEmpty(t, kind.Last.Error)
			assert.NotContains(t, kind.Last.Error, "ledger")
		}
	}
	assert.Equal(t, "Somebody stopped it.", o.asks(logtest.Vic, logtest.Website, false, http.StatusOK)[0].Last.Error)

	o.exec(`UPDATE script_project_handlers SET not_run_count = 2, not_run_at = NOW(), not_run_why = 'script', not_run_reason = 'the script needs a value for month'`)
	assert.Equal(t, "the script needs a value for month", o.asks(logtest.Dana, logtest.Website, true, http.StatusOK)[0].NotRun.Reason)
	missed := o.asks(logtest.Vic, logtest.Website, false, http.StatusOK)[0].NotRun
	assert.Equal(t, []any{2, "the automation could not start. Its owner can see why"}, []any{missed.Count, missed.Reason})

	o.exec(`UPDATE script_project_handlers SET set_by = $1`, logtest.Mia.Email)
	assert.Equal(t, "Mia Chen no longer leads this project. A Lead can add it again.", o.asks(logtest.Vic, logtest.Website, false, http.StatusOK)[0].Stopped, "before anything happened")
	o.Stops.EachRead(t, "the list", func() error {
		_, err := o.api.handlers(context.WithValue(t.Context(), caller{}, logtest.Dana), logtest.Website)
		return err
	})
}

// TestAnotherProjectsHandlerIsToldInPartRealDB (#3740): whom and which epic a
// handler of a project above is narrowed to is for who opens that project.
func TestAnotherProjectsHandlerIsToldInPartRealDB(t *testing.T) {
	o := opened(t)
	_, err := o.Projects.SetMember(t.Context(), logtest.Dana, logtest.Shop, project.MemberInput{Email: logtest.Olu.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	narrowed := []happened.Condition{{What: happened.AboutState, Is: "Blocked"}, {What: happened.AboutAssignee, Is: logtest.Mia.Email}, {What: happened.AboutEpic, Is: "Launch"}}
	o.automation("above", "", projectrun.Handler{Project: logtest.Website, SubProjects: true, Events: []string{projectevent.OnState}, OnlyWhen: narrowed, SetBy: logtest.Dana.Email})
	o.automation("every", "", projectrun.Handler{Events: []string{projectevent.OnState}, OnlyWhen: narrowed[:2], SetBy: logtest.Admin.Email})
	for _, c := range []struct {
		who  project.Actor
		want []int
	}{{logtest.Olu, []int{1, 1}}, {logtest.Mia, []int{3, 1}}, {logtest.Admin, []int{3, 2}}} {
		got := o.asks(c.who, logtest.Shop, true, http.StatusOK)
		require.Len(t, got, 2, c.who.Email)
		assert.Equal(t, c.want, []int{len(got[0].OnlyWhen), len(got[1].OnlyWhen)}, c.who.Email)
	}
}
