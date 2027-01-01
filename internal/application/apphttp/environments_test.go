package apphttp

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appprepare"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprmoves"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// envs is an in-memory application.EnvironmentStore over a store.
type envs struct {
	s    *store
	vars []application.Variable
}

func (e *envs) AddEnvironment(_ context.Context, id string, env application.Environment, after string) error {
	a := e.s.find(id)
	i := -1
	if after != "" {
		_, i, _ = a.EnvironmentNamed(after)
	}
	a.Environments = slices.Insert(a.Environments, i+1, env)
	return nil
}

func (e *envs) RemoveEnvironment(_ context.Context, id, name string) error {
	a := e.s.find(id)
	a.Environments = slices.DeleteFunc(a.Environments, func(x application.Environment) bool { return x.Name == name })
	return nil
}

func (e *envs) SetEnvironmentRelease(_ context.Context, id string, m application.Move) error {
	env, _, _ := e.s.find(id).EnvironmentNamed(m.Environment)
	if m.Spend != nil { // in the transaction of the move
		if err := m.Spend(context.Background(), nil); err != nil {
			return err
		}
	}
	env.Release = m.Number
	return nil
}

func (*envs) LastRollback(context.Context, string, string) (int, error) { return 0, nil }

func (e *envs) SetEnvironmentSchema(_ context.Context, id, name string, held application.HeldSchema, _ string) error {
	env, _, _ := e.s.find(id).EnvironmentNamed(name)
	env.Schema = held.Schema
	return nil
}

func (e *envs) SetEnvironmentRules(_ context.Context, id, name string, r application.EnvironmentRules, _ string) error {
	env, _, _ := e.s.find(id).EnvironmentNamed(name)
	if r.WhoMayRelease != nil {
		env.WhoMayRelease = *r.WhoMayRelease
	}
	if r.ReleasedOnly != nil {
		env.ReleasedOnly = *r.ReleasedOnly
	}
	return nil
}

func (e *envs) Variables(context.Context, string) ([]application.Variable, error) { return e.vars, nil }

func (e *envs) SaveVariable(_ context.Context, _ string, c application.VariableChange) error {
	e.vars = slices.DeleteFunc(e.vars, func(v application.Variable) bool {
		_, set := c.Set[v.Environment]
		return v.Name == c.Name && (set || slices.Contains(c.Remove, v.Environment))
	})
	for env, value := range c.Set {
		e.vars = append(e.vars, application.Variable{Environment: env, Name: c.Name, Value: value, UpdatedBy: c.By})
	}
	return nil
}

// The portal's environment and variable routes (#2696). A variable's value is
// never in the audit row.
func TestEnvironmentRoutes(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	ev := &envs{s: st}
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: ev},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	sv.who = &application.Actor{Email: "jane@example.com"}
	w := sv.do(t, "POST", Prefix, `{"name":"shop","environments":["dev","prod"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"dev"`)

	w = sv.do(t, "PUT", Prefix+"/shop/variables/API_KEY", `{"environment":"prod","value":"{{secret:live-key}}"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "{{secret:live-key}}")
	for _, ev := range sv.audit.events {
		assert.NotContains(t, ev.Parameters, "value")
		for _, v := range ev.Parameters {
			assert.NotContains(t, v, "live-key", "a variable's value is not recorded")
		}
	}
	w = sv.do(t, "GET", Prefix+"/shop/variables", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "API_KEY")
	w = sv.do(t, "DELETE", Prefix+"/shop/variables/API_KEY?environment=prod", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, ev.vars)
	assert.Equal(t, http.StatusForbidden, sv.do(t, "POST", Prefix+"/shop/environments", `{"name":"stage","after":"dev"}`).Code)

	sv.who = &application.Actor{Email: "admin@example.com", Admin: true}
	w = sv.do(t, "POST", Prefix+"/shop/environments", `{"name":"stage","after":"dev","who_may_release":"people"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = sv.do(t, "PATCH", Prefix+"/shop/environments/stage", `{"who_may_release":"anyone"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	st.find("app_shop").Environments[0].Release = 1
	st.releases = []application.Release{{Number: 1}}
	w = sv.do(t, "POST", Prefix+"/shop/environments/dev/promote", `{"release":3}`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "newer-version")
	assert.Contains(t, w.Body.String(), `"latest_version":1`)
	w = sv.do(t, "POST", Prefix+"/shop/environments/dev/promote", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"to":"stage"`)
	assert.Equal(t, http.StatusUnprocessableEntity, sv.do(t, "POST", Prefix+"/shop/environments/stage/rollback", `{}`).Code)
	w = sv.do(t, "DELETE", Prefix+"/shop/environments/stage", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.False(t, strings.Contains(w.Body.String(), `"stage"`))
	assert.Equal(t, http.StatusBadRequest, sv.do(t, "PUT", Prefix+"/shop/variables/A", `{`).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, sv.do(t, "PUT", Prefix+"/shop/variables/lower", `{"value":"v"}`).Code)
}

// A promote or rollback a tool call made through the portal API (the
// platform-admin connection, a managed script's self-call) into an
// environment that requires approval answers 409 APPROVAL_REQUIRED and moves
// nothing; the same request from a person carries it out (#2706, #2709).
func TestEnvironmentRoutes_AnAgentWaitsOnApproval(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	ev := &envs{s: st}
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: ev},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	sv.who = &application.Actor{Email: "admin@example.com", Admin: true}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop","environments":["dev","prod"]}`).Code)
	require.Equal(t, http.StatusOK, sv.do(t, "PATCH", Prefix+"/shop/environments/prod", `{"who_may_release":"people"}`).Code)
	app := st.find("app_shop")
	app.Environments[0].Release, app.Environments[1].Release, app.CurrentRelease = 3, 2, 2
	st.releases = []application.Release{{Number: 1}, {Number: 2}, {Number: 3}}

	byTool := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(selfcall.MarkTool(context.Background()), method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		sv.mux.ServeHTTP(w, r)
		return w
	}
	for _, path := range []string{"/shop/environments/dev/promote", "/shop/environments/prod/rollback"} {
		w := byTool("POST", Prefix+path, `{}`)
		assert.Equal(t, http.StatusConflict, w.Code, path)
		assert.Contains(t, w.Body.String(), "APPROVAL_REQUIRED: only people release into environment prod of application shop", path)
		assert.Equal(t, 2, app.Environments[1].Release, "prod is unmoved by %s", path)
	}
	w := sv.do(t, "POST", Prefix+"/shop/environments/dev/promote", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 3, app.Environments[1].Release, "a person carries the promote out")
}

// The prepare routes (#2709): read by the owner, saved by an administrator,
// and an add naming a schema passes it on.
func TestPrepareRoutes(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: &envs{s: st}, Preparer: &appprepare.Preparer{}},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	sv.who = &application.Actor{Email: "jane@example.com"}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop"}`).Code)
	w := sv.do(t, "GET", Prefix+"/shop/prepare", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"ready":true`)
	assert.Equal(t, http.StatusForbidden, sv.do(t, "POST", Prefix+"/shop/prepare", "").Code)
	sv.who = &application.Actor{Email: "admin@example.com", Admin: true}
	w = sv.do(t, "POST", Prefix+"/shop/prepare", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"saved":true`)
	w = sv.do(t, "POST", Prefix+"/shop/environments", `{"name":"dev","schema":"orders_dev"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "holds no schema", "the schema reaches the service")

	(&handler{}).answerRefused(httptest.NewRecorder(), &appprepare.Plan{}, &appsvc.RefusedError{Msg: "no"})
}

// refusingPreparer's save is refused by the gate, naming the file.
type refusingPreparer struct{ *appprepare.Preparer }

func (refusingPreparer) Save(_ context.Context, a *application.Application, _ scriptsave.Caller, _ script.Author) (*appprepare.Plan, error) {
	return &appprepare.Plan{Application: a.Name, Files: []appprepare.File{{Kind: "script", Name: "orders-api", Refusal: "a behavior change"}}}, appprepare.ErrNotReady
}

// latePreparer finds that somebody saved a file while it was tested.
type latePreparer struct{ *appprepare.Preparer }

func (latePreparer) Save(_ context.Context, a *application.Application, _ scriptsave.Caller, _ script.Author) (*appprepare.Plan, error) {
	return &appprepare.Plan{Application: a.Name}, &basedon.NewerError{Of: "orders-api", Asked: 4, Current: 5, By: "dana@example.com"}
}

// Who saved a file while prepare tested it is in the answer (#3584).
func TestPrepareSave_SaysWhoSavedMeanwhile(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: &envs{s: st}, Preparer: latePreparer{&appprepare.Preparer{}}},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	sv.who = &application.Actor{Email: "admin@example.com", Admin: true}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop"}`).Code)
	w := sv.do(t, "POST", Prefix+"/shop/prepare", "")
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"changed_by":"dana@example.com"`)
}

// A refused save answers 422 with the plan, so the page names each file
// (#2709).
func TestPrepareSave_ARefusalCarriesThePlan(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: &envs{s: st}, Preparer: refusingPreparer{&appprepare.Preparer{}}},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	sv.who = &application.Actor{Email: "admin@example.com", Admin: true}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop"}`).Code)
	w := sv.do(t, "POST", Prefix+"/shop/prepare", "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"refusal":"a behavior change"`)
	assert.Contains(t, w.Body.String(), `"detail":`)
}

// A rollback says what its person was looking at: another release that runs
// by now answers a conflict and moves nothing (#3584).
func TestRollback_OfWhatWasLookedAt(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: &envs{s: st}},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	sv.who = &application.Actor{Email: "admin@example.com", Admin: true}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop","environments":["dev","prod"]}`).Code)
	app := st.find("app_shop")
	app.Environments[0].Release, app.Environments[1].Release, app.CurrentRelease = 3, 3, 3
	st.releases = []application.Release{{Number: 1}, {Number: 2}, {Number: 3}}
	for _, path := range []string{"/shop/environments/dev/rollback", "/shop/environments/prod/rollback", "/shop/rollback"} {
		w := sv.do(t, "POST", Prefix+path, `{"to_release":1,"running":2,"reverts":[4]}`)
		require.Equal(t, http.StatusConflict, w.Code, "%s %s", path, w.Body.String())
		assert.Contains(t, w.Body.String(), `"latest_version":3`, path)
	}
	assert.Equal(t, 3, app.Environments[0].Release)
	w := sv.do(t, "POST", Prefix+"/shop/environments/dev/rollback", `{"to_release":1,"running":3}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 1, app.Environments[0].Release)
}

// requests is the queue of the owner's promotions.
type requests struct {
	filed    []appsvc.Move
	reasons  []string
	approved []apprmoves.Approved
	refuse   error
}

func (q *requests) ApprovedMoves(context.Context, string, string) []apprmoves.Approved {
	return q.approved
}

func (q *requests) UseMove(context.Context, *sql.Tx, string) error { q.approved = nil; return nil }

func (*requests) SettleMove(context.Context, string, string, string, int) {}

func (q *requests) FileMove(_ context.Context, _ application.Actor, m appsvc.Move, reason string) (*approval.Request, error) {
	if q.refuse != nil {
		return nil, q.refuse
	}
	q.filed, q.reasons = append(q.filed, m), append(q.reasons, reason)
	return &approval.Request{ID: "apr_9"}, nil
}

// The owner's routes (#3753): they add the first environment and roll it back,
// and their promotion is filed when they ask, answered 202, and made once it is
// approved. An automation of theirs does none of it.
func TestEnvironmentRoutes_TheOwner(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	q := &requests{}
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: &envs{s: st}, MoveApprovals: q},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	jane, joe := &application.Actor{Email: "jane@example.com"}, &application.Actor{Email: "joe@example.com"}
	sv.who = jane
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop","environments":["prod"]}`).Code)
	sv.who = joe
	assert.Equal(t, http.StatusForbidden, sv.do(t, "POST", Prefix+"/shop/environments", `{"name":"dev"}`).Code)
	sv.who = jane
	w := sv.do(t, "POST", Prefix+"/shop/environments", `{"name":"dev"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	app := st.find("app_shop")
	require.Equal(t, "dev", app.Environments[0].Name)
	app.Environments[0].Release, app.Environments[1].Release, app.CurrentRelease = 3, 2, 2
	st.releases = []application.Release{{Number: 1}, {Number: 2}, {Number: 3}}

	const promote = Prefix + "/shop/environments/dev/promote"
	w = sv.do(t, "POST", promote, `{"release":3}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "APPROVAL_REQUIRED: an administrator approves what goes into environment prod of application shop. Its owner releases into dev")
	assert.Empty(t, q.filed, "nothing is filed for a caller who did not ask")
	w = sv.do(t, "POST", promote, `{"release":3,"ask":true,"reason":"for Monday"}`)
	assert.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	assert.JSONEq(t, `{"waiting":{"id":"apr_9","question":"The owner of the application asks to promote release 3 of application shop from dev to prod, which runs release 2 now."}}`, w.Body.String())
	assert.Equal(t, []string{"for Monday"}, q.reasons)
	assert.Equal(t, 2, app.Environments[1].Release)
	last := sv.audit.events[len(sv.audit.events)-1]
	assert.Equal(t, true, last.Parameters["asked"])
	assert.True(t, last.Success)

	q.refuse = &approval.RefusedError{Msg: "a reason has at most 2000 characters"}
	w = sv.do(t, "POST", promote, `{"release":3,"ask":true}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "at most 2000 characters")
	sv.who = joe
	assert.Equal(t, http.StatusForbidden, sv.do(t, "POST", promote, `{"release":3,"ask":true}`).Code)

	sv.who = jane
	q.approved = []apprmoves.Approved{{ID: "apr_9", Stamp: q.filed[0].Stamp, Release: 3}}
	w = sv.do(t, "POST", promote, `{"release":3,"ask":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"decided_by":"approval"`)
	assert.Equal(t, 3, app.Environments[1].Release)

	run := selfcall.With(context.Background(), mcpcontext.Caller{UserID: "jane", AuthType: mcpcontext.AuthTypeScript})
	for _, path := range []string{"/shop/release", "/shop/environments/dev/rollback", "/shop/environments/dev/promote"} {
		rec := httptest.NewRecorder()
		sv.mux.ServeHTTP(rec, httptest.NewRequestWithContext(run, "POST", Prefix+path, strings.NewReader(`{"to_release":1}`)))
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "an automation never releases", path)
	}
	assert.Equal(t, 3, app.Environments[0].Release)
	w = sv.do(t, "POST", Prefix+"/shop/environments/dev/rollback", `{"to_release":1}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 1, app.Environments[0].Release)
	w = sv.do(t, "POST", Prefix+"/shop/rollback", `{}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
}
