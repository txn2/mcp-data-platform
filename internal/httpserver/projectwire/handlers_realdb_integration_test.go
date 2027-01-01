//go:build integration

package projectwire

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// events is what one replica starts runs with, for calls that ended this moment.
func (o office) events() *projectrun.Events {
	e := projectrun.New(o.p.DB(), scriptstore.New(o.p.DB()), appstore.New(o.p.DB()), projectrun.Installed(),
		func() time.Time { return time.Date(2027, time.January, 20, 12, 0, 0, 0, time.UTC) })
	e.Quiet = 0
	return e
}

// automation saves a script of who's and runs it for what happens, as h says it.
func (o office) automation(who, name string, h projectrun.Handler) *projectrun.Handler {
	o.t.Helper()
	sc := &script.Script{Name: name, Source: "def main():\n    print(1)\n", OwnerEmail: who, Enabled: true}
	require.NoError(o.t, scriptstore.New(o.p.DB()).Create(o.t.Context(), sc, script.Author{Email: who, Roles: map[string][]string{priya: {"web"}, sam: {"web"}}[who]}))
	h.ScriptID, h.Enabled = sc.ID, true
	if h.SetBy == "" {
		h.SetBy, h.SetRoles = priya, []string{"web"}
	}
	out, err := (&projectrun.Store{DB: o.p.DB()}).Add(o.t.Context(), &h)
	require.NoError(o.t, err)
	return out
}

// started is what the runs a handler started were told, the first first.
func (o office) started(h *projectrun.Handler) [][]map[string]any {
	o.t.Helper()
	rows, err := o.p.DB().QueryContext(o.t.Context(), `SELECT r.project_event FROM script_runs r WHERE r.script_id = $1 ORDER BY r.created_at`, h.ScriptID)
	require.NoError(o.t, err)
	defer func() { _ = rows.Close() }()
	out := [][]map[string]any{}
	for rows.Next() {
		var raw []byte
		var told struct {
			Handler string           `json:"handler"`
			Changes []map[string]any `json:"changes"`
		}
		require.NoError(o.t, rows.Scan(&raw))
		require.NoError(o.t, json.Unmarshal(raw, &told))
		assert.Equal(o.t, h.ID, told.Handler)
		out = append(out, told.Changes)
	}
	require.NoError(o.t, rows.Err())
	return out
}

// handler is the handler as it is kept.
func (o office) handler(h *projectrun.Handler) *projectrun.Handler {
	o.t.Helper()
	now, err := (&projectrun.Store{DB: o.p.DB()}).Handler(o.t.Context(), h.ID)
	require.NoError(o.t, err)
	return now
}

func (o office) count(q string, args ...any) (n int) {
	o.t.Helper()
	require.NoError(o.t, o.p.DB().QueryRowContext(o.t.Context(), q, args...).Scan(&n))
	return n
}

func (o office) pass() {
	o.t.Helper()
	require.NoError(o.t, o.events().Pass(o.t.Context()))
}

func (o office) change(who, project, ref, body string) {
	o.t.Helper()
	o.ask(who, http.StatusOK, http.MethodPatch, "/projects/"+project+"/work/"+ref, body)
}

const waiting = `SELECT COUNT(*) FROM project_handler_events`

// TestAChangeStartsOneRunRealDB (#3740): a change that was saved and that alone,
// once with two replicas, after a stop between the two, and with a condition that
// is about the change and not about what became of the item since.
func TestAChangeStartsOneRunRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(priya, "blocked", projectrun.Handler{
		Project: o.web, Events: []string{projectevent.OnState}, OnlyWhen: []happened.Condition{{What: happened.AboutState, Is: "blocked"}},
	})
	it := o.work(sam, o.web, `{"title":"Order the tills","assignee":"`+sam+`","due":"2027-02-01","state":"todo"}`)
	ref := str(it["reference"])
	assert.Zero(t, o.count(waiting), "an item that is added is another event")

	o.ask(sam, http.StatusBadRequest, http.MethodPatch, "/projects/"+o.web+"/work/"+ref, `{"state":"blocked","blocked_reason":"Paint","due":"no day"}`)
	tx, err := o.p.DB().BeginTx(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, projectevent.Write(t.Context(), tx, projectevent.Event{
		Project: o.web, Action: projectevent.WorkState, Actor: sam, SubjectKind: projectevent.SubjectWorkItem, SubjectID: str(it["id"]), From: "todo", To: "blocked",
	}))
	require.NoError(t, tx.Rollback())
	assert.Zero(t, o.count(waiting), "refused, and rolled back")

	o.change(sam, o.web, ref, `{"state":"blocked","blocked_reason":"Paint"}`)
	o.change(sam, o.web, ref, `{"state":"closed","outcome":"done"}`)
	assert.Equal(t, 2, o.count(waiting), "kept until a platform looks, whichever it is")
	one, other := o.events(), o.events()
	for _, err := range testdb.AtOnce(t, o.p.DB(), `SELECT 1 FROM project_handler_events FOR UPDATE`,
		func() error { return one.Pass(t.Context()) }, func() error { return other.Pass(t.Context()) }) {
		require.NoError(t, err)
	}
	require.NoError(t, one.Pass(t.Context()))
	assert.Zero(t, o.count(waiting))
	runs := o.started(h)
	require.Len(t, runs, 1)
	require.Len(t, runs[0], 1)
	got := runs[0][0]
	assert.NotEmpty(t, got["at"])
	delete(got, "at")
	item, _ := got["item"].(map[string]any)
	epic, _ := item["epic"].(map[string]any)
	assert.NotEmpty(t, epic["reference"])
	delete(item, "epic")
	assert.Equal(t, map[string]any{
		"event": "state", "action": "changed", "by": map[string]any{"email": sam, "name": "Sam Ortiz", "assistant": false},
		"project": map[string]any{"id": o.web, "name": "Website"}, "before": "todo", "after": "blocked", "left_out": []any{},
		"item": map[string]any{
			"kind": "work_item", "id": it["id"], "reference": ref, "title": "Order the tills", "state": "closed", "assignee": sam, "due": "2027-02-01",
			"url": "/portal/projects/" + o.web + "/work/" + ref,
		},
	}, got)
	assert.Equal(t, 1, o.count(`SELECT COUNT(*) FROM script_runs WHERE script_id = $1 AND trigger_kind = 'project' AND status = 'pending' AND requested_by = $2
		AND data_handlers = ARRAY[$3]::uuid[]`, h.ScriptID, priya, h.ID))
}

// TestOneCallIsOneRunRealDB (#3740): what one call did is told together, though it
// does it in a transaction for each item; a call that goes on is waited for.
func TestOneCallIsOneRunRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(priya, "added", projectrun.Handler{Project: o.web, SubProjects: true, Events: []string{projectevent.OnCreated, projectevent.OnAssigned}})
	alone := o.automation(priya, "alone", projectrun.Handler{Project: o.web, Events: []string{projectevent.OnCreated}})
	items := make([]any, 50)
	for i := range items {
		items[i] = map[string]any{"title": fmt.Sprintf("Shelf %d", i+1), "state": "todo"}
	}
	o.answered(sam, map[string]any{"command": "work_create", "project": o.sub, "work_items": items})
	waits := o.events()
	waits.Quiet = time.Hour
	require.NoError(t, waits.Pass(t.Context()))
	assert.Empty(t, o.started(h), "more of the call may come")
	o.pass()
	o.pass()
	runs := o.started(h)
	require.Len(t, runs, 1)
	require.Len(t, runs[0], 50)
	for i, c := range runs[0] {
		assert.Equal(t, fmt.Sprintf("Shelf %d", i+1), within(c, "item", "title"))
		assert.Equal(t, true, within(c, "by", "assistant"))
	}
	assert.Empty(t, o.started(alone), "a sub-project is no part of a handler that leaves them out")

	o.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+o.web+"/members", `{"members":[{"email":"`+olga+`","role":"viewer"}]}`)
	o.work(sam, o.other, `{"title":"Elsewhere"}`)
	assert.Zero(t, o.count(waiting), "events and projects that are not the handler's")
}

// secret is what no log, no reason and no other place than a run's own event may
// hold.
const secret = "violet umbrella"

// TestARunIsToldWhatItsAuthorReadsRealDB (#3740): a field and an attribute for
// Leads are left out and named as left out, an item of a project the author does
// not open starts nothing, and what people wrote is in no log line.
func TestARunIsToldWhatItsAuthorReadsRealDB(t *testing.T) {
	var logged bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(was) })
	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", planning)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Margin note","type":"text","visibility":"managers"}`)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Supplier","type":"text"}`)
	o.admin(201, http.MethodPost, "/logs", timeLog)
	all := []string{projectevent.OnAttribute, projectevent.OnEntry, projectevent.OnComment}
	lead := o.automation(priya, "lead", projectrun.Handler{Project: o.web, Events: all})
	member := o.automation(sam, "member", projectrun.Handler{Project: o.web, Events: all})
	outside := o.automation(olga, "outside", projectrun.Handler{Project: o.web, Events: all})

	it := o.work(sam, o.web, `{"title":"`+secret+` title"}`)
	ref, id := str(it["reference"]), str(it["id"])
	o.change(priya, o.web, ref, `{"attributes":{"planning":{"margin-note":"`+secret+` margin","supplier":"`+secret+` supplier"}}}`)
	o.pass()
	o.ask(priya, 201, http.MethodPost, "/log-entries", `{"entries":[{"log":"time","kind":"work_item","id":"`+id+`","day":"2026-12-01","note":"`+secret+` note","values":{"hours":"1h 30m","rate":"185.50 USD"}}]}`)
	o.pass()
	_, err := threads.NewPostgresThreadStore(o.p.DB()).CreateThread(t.Context(),
		threads.Thread{ID: "th_1", Kind: threads.ThreadKindComment, TargetType: portaldomain.TargetTypeKnowledgePage, KnowledgePageID: id, AuthorID: sam, AuthorEmail: sam, Status: threads.ThreadStatusOpen, Visibility: threads.VisibilityInternal},
		threads.ThreadEvent{ID: "evt_1", ThreadID: "th_1", EventType: threads.EventTypeComment, AuthorID: sam, AuthorEmail: sam, Body: secret + " comment"})
	require.NoError(t, err)
	o.pass()

	runs := o.started(lead)
	require.Len(t, runs, 3)
	attributes := map[any]any{}
	for _, c := range runs[0] {
		attributes[within(c, "attribute", "label")] = c["after"]
	}
	assert.Equal(t, map[any]any{"Margin note": secret + " margin", "Supplier": secret + " supplier"}, attributes)
	assert.Equal(t, map[string]any{"values": map[string]any{"hours": "1h 30m", "rate": "185.50 USD"}, "day": "2026-12-01", "person": priya, "note": secret + " note"}, runs[1][0]["after"])
	assert.Equal(t, secret+" comment", within(runs[2][0], "comment", "text"))

	runs = o.started(member)
	require.Len(t, runs, 3)
	require.Len(t, runs[0], 2, "that something changed, without its name")
	left := 0
	for _, c := range runs[0] {
		if c["attribute"] == nil {
			left++
			assert.Equal(t, []any{"attribute"}, c["left_out"])
			assert.Equal(t, []any{nil, nil}, []any{c["before"], c["after"]})
		}
	}
	assert.Equal(t, 1, left)
	assert.Equal(t, map[string]any{"hours": "1h 30m"}, within(runs[1][0], "after", "values"))
	assert.Equal(t, []any{"values"}, runs[1][0]["left_out"])
	told, err := json.Marshal(runs)
	require.NoError(t, err)
	// The rate with its point: its digits alone are in a time now and then.
	for _, hidden := range []string{"margin", "Margin", "185.5", "rate"} {
		assert.NotContains(t, string(told), hidden)
	}

	assert.Empty(t, o.started(outside), "the author does not open the project")
	missed := o.handler(outside).NotRun
	require.NotNil(t, missed)
	assert.Equal(t, "whoever saved the automation last does not open the project", missed.Reason)
	assert.NotContains(t, logged.String(), "violet")
	assert.Positive(t, strings.Count(logged.String(), "started no run"), "the log is read")
	assert.Zero(t, o.count(`SELECT COUNT(*) FROM script_project_handlers h WHERE h::text LIKE '%violet%'`))
	assert.Zero(t, o.count(`SELECT COUNT(*) FROM audit_logs a WHERE a::text LIKE '%violet%'`))
	assert.Zero(t, o.count(waiting), "what people wrote is not kept after it was told")
}

// TestAHandlerIsOfWhoLeadsTheProjectRealDB (#3740): somebody who leads the project
// no longer has no handler of it, which the project's page says at once and the
// handler keeps with the next event; a Lead turns it on again as their own.
func TestAHandlerIsOfWhoLeadsTheProjectRealDB(t *testing.T) {
	o := opened(t)
	at := "/projects/" + o.web
	lead := func(role string) {
		o.ask(priya, http.StatusOK, http.MethodPost, at+"/members", `{"members":[{"email":"`+sam+`","role":"`+role+`"}]}`)
	}
	lead("lead")
	h := o.automation(sam, "told", projectrun.Handler{Project: o.web, Events: []string{projectevent.OnCreated}, SetBy: sam, SetRoles: []string{"web"}})
	o.work(sam, o.web, `{"title":"One"}`)
	o.pass()
	require.Len(t, o.started(h), 1)
	row := func(who string) map[string]any {
		return within(o.get(who, at+"/handlers"), "handlers", 0).(map[string]any)
	}
	assert.Equal(t, []any{"told", "Sam Ortiz", 1.0, true, nil}, []any{
		within(row(priya), "automation", "name"), within(row(priya), "owner", "name"), row(priya)["runs"], row(priya)["enabled"], row(priya)["stopped"],
	})

	lead("member")
	const says = "Sam Ortiz no longer leads this project. A Lead can add it again."
	assert.Equal(t, says, row(sam)["stopped"], "before anything happened")
	assert.True(t, o.handler(h).Enabled)
	o.work(sam, o.web, `{"title":"Two"}`)
	o.work(sam, o.web, `{"title":"Three"}`)
	o.pass()
	assert.Len(t, o.started(h), 1)
	assert.Zero(t, o.count(waiting))
	now := o.handler(h)
	assert.Equal(t, []any{false, says}, []any{now.Enabled, now.Stopped})
	assert.Equal(t, says, row(priya)["stopped"])
	o.work(sam, o.web, `{"title":"Four"}`)
	assert.Zero(t, o.count(waiting), "a handler that is off is told nothing")

	require.NoError(t, (&projectrun.Store{DB: o.p.DB()}).Enable(t.Context(), h.ID, priya, []string{"web"}))
	assert.Nil(t, row(priya)["stopped"])
	o.work(sam, o.web, `{"title":"Five"}`)
	o.pass()
	runs := o.started(h)
	require.Len(t, runs, 2)
	assert.Equal(t, "Five", within(runs[1][0], "item", "title"))

	every := o.automation(sam, "every", projectrun.Handler{Events: []string{projectevent.OnCreated}, SetBy: sam, SetRoles: []string{"admin"}})
	o.work(sam, o.other, `{"title":"Anywhere"}`)
	o.pass()
	assert.Empty(t, o.started(every))
	assert.Equal(t, "Sam Ortiz is no longer an administrator. An administrator can add it again.", o.handler(every).Stopped)
}

// TestAProjectStartsSoManyRunsAnHourRealDB (#3740): what is over the limit starts
// none, and the page says so.
func TestAProjectStartsSoManyRunsAnHourRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(priya, "many", projectrun.Handler{Project: o.web, Events: []string{projectevent.OnCreated}})
	elsewhere := o.automation(priya, "elsewhere", projectrun.Handler{Project: o.other, Events: []string{projectevent.OnCreated}})
	for i := range 5 {
		o.work(sam, o.web, fmt.Sprintf(`{"title":"Shelf %d"}`, i))
	}
	o.work(sam, o.other, `{"title":"Shelf"}`)
	few := o.events()
	few.MaxInAnHour = 3
	require.NoError(t, few.Pass(t.Context()))
	assert.Len(t, o.started(h), 3)
	assert.Len(t, o.started(elsewhere), 1, "each project has its own")
	missed := within(o.get(sam, "/projects/"+o.web+"/handlers"), "handlers", 0, "not_run").(map[string]any)
	assert.Equal(t, []any{2.0, "the project started 3 runs in the last hour, the most it may"}, []any{missed["count"], missed["reason"]})

	o.exec(`UPDATE script_project_runs SET started_at = started_at - INTERVAL '61 minutes'`)
	o.work(sam, o.web, `{"title":"An hour later"}`)
	require.NoError(t, few.Pass(t.Context()))
	assert.Len(t, o.started(h), 4)
	assert.Equal(t, 2, o.handler(h).NotRun.Count, "said for a day though it runs again")
	o.exec(`UPDATE script_project_handlers SET not_run_at = not_run_at - INTERVAL '25 hours'`)
	o.work(sam, o.web, `{"title":"The day after"}`)
	o.pass()
	assert.Nil(t, o.handler(h).NotRun)
}

// TestAChangeWaitsForNoHandlerRealDB (#3740): a change is saved while the events of
// a handler, its row and its script's are held, and with a handler whose script
// cannot run.
func TestAChangeWaitsForNoHandlerRealDB(t *testing.T) {
	o := opened(t)
	h := o.automation(priya, "slow", projectrun.Handler{Project: o.web, Events: []string{projectevent.OnCreated}})
	o.work(sam, o.web, `{"title":"First"}`)
	tx, err := o.p.DB().BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	for _, held := range []string{"project_handler_events", "script_project_handlers", "scripts"} {
		_, err := tx.ExecContext(t.Context(), `SELECT 1 FROM `+held+` FOR UPDATE`)
		require.NoError(t, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	saved := make(chan struct{})
	go func() {
		defer close(saved)
		o.work(sam, o.web, `{"title":"Second"}`)
	}()
	select {
	case <-saved:
	case <-ctx.Done():
		t.Fatal("the change waits for a handler")
	}
	require.NoError(t, tx.Rollback())

	o.exec(`UPDATE scripts SET enabled = FALSE WHERE id = $1`, h.ScriptID)
	o.pass()
	assert.Empty(t, o.started(h))
	assert.Equal(t, 2, o.handler(h).NotRun.Count)
	assert.Equal(t, "the automation could not start. Its owner can see why", within(o.get(sam, "/projects/"+o.web+"/handlers"), "handlers", 0, "not_run", "reason"))
	o.exec(`UPDATE scripts SET enabled = TRUE WHERE id = $1`, h.ScriptID)
	o.work(sam, o.web, `{"title":"Third"}`)
	o.pass()
	assert.Len(t, o.started(h), 1)
	assert.Nil(t, o.handler(h).NotRun)
}

// TestWhatHappensIsEachOfTheEventsRealDB (#3740): every event there is, as a Lead's
// script is told it.
func TestWhatHappensIsEachOfTheEventsRealDB(t *testing.T) {
	o := opened(t)
	at := "/projects/" + o.web
	h := o.automation(priya, "all", projectrun.Handler{Project: o.web, Events: projectevent.On})
	last := func() (said []string) {
		t.Helper()
		before := len(o.started(h))
		o.pass()
		for _, run := range o.started(h)[before:] {
			for _, c := range run {
				said = append(said, fmt.Sprintf("%v %v %v>%v", c["event"], c["action"], c["before"], c["after"]))
			}
		}
		return said
	}
	epic := str(o.ask(priya, 201, http.MethodPost, at+"/epics", `{"title":"Launch"}`)["reference"])
	ref := str(o.work(sam, o.web, `{"title":"Order the tills","state":"todo"}`)["reference"])
	assert.Equal(t, []string{"created created <nil>><nil>", "assigned changed <nil>>" + priya, "created created <nil>><nil>"}, last(), "an epic is its maker's")
	o.change(sam, o.web, ref, `{"assignee":"`+priya+`","due":"2027-01-19"}`)
	assert.ElementsMatch(t, []string{"assigned changed <nil>>" + priya, "due changed <nil>>2027-01-19"}, last())
	e := o.events()
	require.NoError(t, e.Late.Pass(t.Context()))
	require.NoError(t, e.Late.Pass(t.Context()))
	assert.Equal(t, []string{"late reached <nil>>2027-01-19"}, last(), "late once")
	o.change(sam, o.web, ref, `{"due":"2027-03-01"}`)
	require.NoError(t, e.Late.Pass(t.Context()))
	o.change(sam, o.web, ref, `{"due":"2027-01-02"}`)
	require.NoError(t, e.Late.Pass(t.Context()))
	assert.Equal(t, []string{"due changed 2027-01-19>2027-03-01", "due changed 2027-03-01>2027-01-02", "late reached <nil>>2027-01-02"}, last(), "and again after a date to come")
	o.change(sam, o.web, ref, `{"epic":"`+epic+`"}`)
	assert.Equal(t, []string{"moved moved Ongoing work>Launch"}, last())
	o.change(sam, o.web, ref, `{"state":"closed","outcome":"done"}`)
	o.ask(priya, 200, http.MethodPost, at+"/work-archive", `{"refs":["`+ref+`"]}`)
	assert.Equal(t, []string{"state changed todo>closed", "archived archived <nil>><nil>"}, last())
	o.ask(priya, 200, http.MethodPost, at+"/members", `{"members":[{"email":"`+olga+`","role":"viewer"}]}`)
	assert.Equal(t, []string{"member added <nil>><nil>"}, last())
	assert.Equal(t, map[string]any{"kind": "person", "name": olga, "role": "viewer"}, o.started(h)[len(o.started(h))-1][0]["member"])
	o.change(priya, o.web, epic, `{"title":"Opening"}`)
	assert.Zero(t, o.count(waiting), "a new title is none of them")
}

// TestABudgetAndALinkAreToldRealDB (#3740): a percentage that was reached is told with
// the logbook and what the budget is called, and to an author who may not see the
// budget as one that is left out; linked work is told to who opens it. The page of
// a project leaves out whom a handler of a project above it is narrowed to, for a
// reader who does not open that one.
func TestABudgetAndALinkAreToldRealDB(t *testing.T) {
	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", planning)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Hours goal","type":"duration","visibility":"managers"}`)
	made := o.admin(201, http.MethodPost, "/logs", timeLog)
	o.admin(200, http.MethodPut, "/logs/time", `{"log":{"label":"Time","on":["project","epic","work_item"],"every_project":true,"others":"leads",
		"fields":[{"id":"`+str(within(made["fields"], 0, "id"))+`","key":"hours","label":"Hours","type":"duration"},{"key":"rate","label":"Rate","type":"money","visibility":"managers"}],
		"budget":{"field":"hours","attribute":"planning.hours-goal"}}}`)
	both := []string{projectevent.OnBudget, projectevent.OnLinked}
	lead := o.automation(priya, "lead", projectrun.Handler{Project: o.web, Events: both})
	member := o.automation(sam, "member", projectrun.Handler{Project: o.web, Events: both})
	it := o.work(sam, o.web, `{"title":"Order the tills"}`)
	var log string
	require.NoError(t, o.p.DB().QueryRowContext(t.Context(), `SELECT group_id FROM project_logs`).Scan(&log))
	tx, err := o.p.DB().BeginTx(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, happened.Reached(t.Context(), tx, happened.BudgetAt{Log: log, Kind: "work_item", ID: str(it["id"]), Project: o.web, Percent: 80, Call: "budget-1"}))
	require.NoError(t, tx.Commit())
	o.pass()
	require.Len(t, o.started(lead), 1)
	got := o.started(lead)[0][0]
	assert.Equal(t, []any{"budget", "reached", 80.0, "Time", true, it["reference"]}, []any{
		got["event"], got["action"], within(got, "budget", "percent"), within(got, "budget", "logbook", "label"), within(got, "budget", "goal"), within(got, "item", "reference"),
	})
	got = o.started(member)[0][0]
	assert.Equal(t, []any{nil, []any{"budget"}}, []any{got["budget"], got["left_out"]})

	o.ask(priya, 204, http.MethodPost, "/projects/"+o.web+"/links", `{"kind":"automation","item":"`+member.ScriptID+`"}`)
	o.pass()
	require.Len(t, o.started(lead), 2)
	got = o.started(lead)[1][0]
	assert.Equal(t, []any{"linked", "added", nil}, []any{got["event"], got["action"], got["item"]})
	linked, _ := got["linked"].(map[string]any)
	assert.Equal(t, []any{"automation", member.ScriptID, "member"}, []any{linked["kind"], linked["id"], linked["name"]})
	require.Len(t, o.started(member), 2, "an automation opens for everybody")
	o.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a1', $1, $1, 'Private plan', 'text/csv', '', '')`, priya)
	o.ask(priya, 204, http.MethodPost, "/projects/"+o.web+"/links", `{"kind":"asset","item":"a1"}`)
	o.pass()
	assert.Equal(t, "Private plan", within(o.started(lead)[2][0], "linked", "name"))
	assert.Len(t, o.started(member), 2, "a file its author does not open starts nothing")

	sub := str(o.ask(priya, 201, http.MethodPost, "/projects", `{"name":"Shop floor","parent":"`+o.web+`"}`)["id"])
	o.ask(priya, 200, http.MethodPost, "/projects/"+sub+"/members", `{"members":[{"email":"`+olga+`","role":"viewer"}]}`)
	o.automation(priya, "narrow", projectrun.Handler{Project: o.web, SubProjects: true, Events: []string{projectevent.OnState}, OnlyWhen: []happened.Condition{
		{What: happened.AboutState, Is: "Blocked"}, {What: happened.AboutAssignee, Is: sam}, {What: happened.AboutEpic, Is: "Launch"},
	}})
	for who, want := range map[string]int{olga: 1, priya: 3} {
		handlers := list(o.get(who, "/projects/"+sub+"/handlers")["handlers"])
		require.Len(t, handlers, 1, who)
		assert.Len(t, within(handlers, 0, "only_when"), want, who)
	}
}
