package apprhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// store is an approval.Store in memory.
type store struct{ rows map[string]*approval.Request }

func (s *store) Insert(_ context.Context, r *approval.Request) error {
	r.Status = approval.StatusPending
	c := *r
	s.rows[r.ID] = &c
	return nil
}

func (s *store) Get(_ context.Context, id string) (*approval.Request, error) {
	r, ok := s.rows[id]
	if !ok {
		return nil, approval.ErrNotFound
	}
	c := *r
	return &c, nil
}

func (s *store) List(context.Context, approval.Filter) ([]approval.Request, error) {
	out := make([]approval.Request, 0, len(s.rows))
	for _, r := range s.rows {
		out = append(out, *r)
	}
	return out, nil
}

func (s *store) Count(ctx context.Context, f approval.Filter) (int, error) {
	list, err := s.List(ctx, f)
	return len(list), err
}

func (s *store) Decide(_ context.Context, id string, d approval.Decision) (*approval.Request, error) {
	r, ok := s.rows[id]
	if !ok {
		return nil, approval.ErrNotFound
	}
	if r.Status != approval.StatusPending {
		return nil, approval.ErrDecided
	}
	at := d.At
	r.Status, r.DecidedBy, r.SelfApproved, r.DecidedAt = d.Status, d.By, d.SelfApproved, &at
	r.CallsApproved, r.Until, r.DecidedRoles = d.CallsApproved, d.Until, d.Roles
	c := *r
	return &c, nil
}

func (*store) ReleaseApproved(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (*store) LatestApproved(context.Context, string, string) (*approval.Request, error) {
	return nil, approval.ErrNotFound
}

func (*store) Unapproved(context.Context, string, int, string) ([]approval.Lines, error) {
	return nil, nil
}

type scripts struct{}

var errNoScript = errors.New("no such script")

const form = "def form_spec(req):\n    return {}\n\ndef form_submit(req, values):\n    return None\n"

func (scripts) GetByID(_ context.Context, id string) (*script.Script, error) {
	if id != "s1" {
		return nil, errNoScript
	}
	return &script.Script{ID: "s1", Name: "intake", OwnerEmail: "jane@example.com", Version: 1}, nil
}

func (scripts) GetByName(context.Context, string, string) (*script.Script, error) {
	return nil, errNoScript
}

func (scripts) GetVersion(_ context.Context, _ string, v int) (*script.Version, error) {
	if v != 1 {
		return nil, errNoScript
	}
	return &script.Version{Version: 1, Source: form}, nil
}

type auditor struct{ events []middleware.AuditEvent }

func (a *auditor) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.events = append(a.events, ev)
	return errors.New("audit store down")
}

// TestRoutes is #2494's queue on the portal: signed in only, the owner
// files, a non-administrator deciding is refused 403, an administrator
// approves, every write is audited as manage_approval from the portal.
func TestRoutes(t *testing.T) {
	mux := http.NewServeMux()
	var who *approval.Actor
	audit := &auditor{}
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &approval.Service{Store: &store{rows: map[string]*approval.Request{}}, Scripts: scripts{}},
		Actor:   func(*http.Request) *approval.Actor { return who }, Audit: audit,
	})
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body)))
		return w
	}
	assert.Equal(t, http.StatusUnauthorized, do("GET", Prefix, "").Code)

	who = &approval.Actor{Email: "jane@example.com"}
	w := do("POST", Prefix, `{"script":"s1","reason":"launch"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	id := between(w.Body.String(), `"id":"`, `"`)
	assert.Equal(t, http.StatusUnprocessableEntity, do("POST", Prefix, `{"script":"nope"}`).Code)
	assert.Equal(t, http.StatusBadRequest, do("POST", Prefix, `{`).Code)
	assert.Equal(t, http.StatusForbidden, do("POST", Prefix+"/"+id+"/decide", `{"decision":"approve"}`).Code)
	assert.Equal(t, http.StatusOK, do("GET", Prefix+"/"+id, "").Code)
	assert.Contains(t, do("GET", Prefix+"?status=pending", "").Body.String(), `"count":1`)

	who = &approval.Actor{Email: "admin@example.com", Admin: true}
	w = do("POST", Prefix+"/"+id+"/decide", `{"decision":"approve","comment":"ok"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, http.StatusConflict, do("POST", Prefix+"/"+id+"/decide", `{"decision":"deny"}`).Code)
	assert.Equal(t, http.StatusNotFound, do("GET", Prefix+"/none", "").Code)

	require.Len(t, audit.events, 5)
	for _, ev := range audit.events {
		assert.Equal(t, "manage_approval", ev.ToolName)
		assert.Equal(t, "portal", ev.Source)
	}
	assert.Equal(t, http.StatusInternalServerError, status(errors.New("boom")))
	assert.NotPanics(t, func() { Register(http.NewServeMux(), nil, Config{}) })
}

func TestListFailure(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &approval.Service{Store: &store{rows: map[string]*approval.Request{}}},
		Actor:   func(*http.Request) *approval.Actor { return &approval.Actor{} },
	})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", Prefix, http.NoBody))
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "a caller with no email reads nothing")
}

func between(s, open, closing string) string {
	_, rest, ok := strings.Cut(s, open)
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(rest, closing)
	return value
}

func (*store) EnvironmentApproved(context.Context, string, string, string) (bool, error) {
	return false, nil
}

// TestDecideACallRequest: a person a policy named approves a held call from
// the portal with the calls and deadline the allowance grants.
func TestDecideACallRequest(t *testing.T) {
	mux := http.NewServeMux()
	st := &store{rows: map[string]*approval.Request{}}
	svc := &approval.Service{Store: st, Scripts: scripts{}}
	who := &approval.Actor{Email: "jane@example.com"}
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: svc, Actor: func(*http.Request) *approval.Actor { return who }, Audit: &auditor{},
	})
	r, err := svc.SubmitCall(context.Background(), *who, approval.CallRequest{
		Tool: "api_invoke_endpoint", Connection: "billing-api", Operation: "addSubscribers", Calls: 5, Approvers: []string{"carol@example.com"},
	})
	require.NoError(t, err)
	decide := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "POST", Prefix+"/"+r.ID+"/decide", strings.NewReader(body)))
		return w
	}
	assert.Equal(t, http.StatusForbidden, decide(`{"decision":"approve"}`).Code, "the requester never decides their own")
	who = &approval.Actor{Email: "carol@example.com"}
	until := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	assert.Equal(t, http.StatusUnprocessableEntity, decide(`{"decision":"approve","calls":6}`).Code, "more calls than were asked")
	w := decide(`{"decision":"approve","calls":3,"until":"` + until.Format(time.RFC3339) + `"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"calls_approved":3`)
	assert.Contains(t, w.Body.String(), `"until":"`+until.Format(time.RFC3339))
}

// TestRecentCallsRoute answers a call request's recent calls to whoever may
// read the request, and 404 to anyone else.
func TestRecentCallsRoute(t *testing.T) {
	mux := http.NewServeMux()
	st := &store{rows: map[string]*approval.Request{}}
	svc := &approval.Service{Store: st, Scripts: scripts{}}
	who := &approval.Actor{Email: "jane@example.com"}
	var recent []RecentCall
	var recentErr error
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: svc, Actor: func(*http.Request) *approval.Actor { return who }, Audit: &auditor{},
		Recent: func(context.Context, *approval.Request) ([]RecentCall, error) { return recent, recentErr },
	})
	r, err := svc.SubmitCall(context.Background(), *who, approval.CallRequest{Tool: "api_invoke_endpoint", Connection: "billing-api", Operation: "addSubscribers"})
	require.NoError(t, err)
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", Prefix+"/"+r.ID+"/calls", nil))
		return w
	}
	recent = []RecentCall{{At: time.Date(2026, 11, 13, 15, 41, 0, 0, time.UTC), Items: 5, Outcome: "held"}}
	w := get()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"at":"2026-11-13T15:41:00Z","items":5,"outcome":"held"}]}`, w.Body.String())
	recent = nil
	assert.JSONEq(t, `{"data":[]}`, get().Body.String(), "none is an empty list")
	recentErr = errors.New("down")
	assert.Equal(t, http.StatusInternalServerError, get().Code)
	who = &approval.Actor{Email: "bob@example.com"}
	assert.Equal(t, http.StatusNotFound, get().Code, "someone who may not read the request")
}

// filteredStore records the filter a list was asked with.
type filteredStore struct {
	*store
	last approval.Filter
	err  error
}

func (s *filteredStore) List(ctx context.Context, f approval.Filter) ([]approval.Request, error) {
	s.last = f
	if s.err != nil {
		return nil, s.err
	}
	return s.store.List(ctx, f)
}

func waitingRows() map[string]*approval.Request {
	at := time.Date(2026, 12, 5, 7, 0, 0, 0, time.UTC)
	call := func(id, requester string, approvers ...string) *approval.Request {
		return &approval.Request{
			ID: id, SubjectKind: approval.SubjectCall, Purpose: approval.PurposeCallAllowance, RequesterEmail: requester,
			Status: approval.StatusPending, CreatedAt: at,
			CallOperation: "addSubscribers", CallConnection: "billing-api", CallsAsked: 3, Approvers: approvers,
		}
	}
	return map[string]*approval.Request{
		"apr_named": call("apr_named", "jane@example.com", "sam@example.com"),
		"apr_own":   call("apr_own", "sam@example.com", "sam@example.com"),
		"apr_other": call("apr_other", "jane@example.com", "kim@example.com"),
		"apr_form": {
			ID: "apr_form", SubjectKind: "script_version", Purpose: approval.PurposeFormPublic, ScriptName: "intake", Version: 2,
			RequesterEmail: "jane@example.com", Status: approval.StatusPending, CreatedAt: at,
		},
	}
}

// #2725: decided_since is an RFC 3339 time; anything else is refused.
func TestListDecidedSince(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &approval.Service{Store: &store{rows: map[string]*approval.Request{}}},
		Actor:   func(*http.Request) *approval.Actor { return &approval.Actor{Email: "a@b.io", Admin: true} },
	})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", Prefix+"?decided_since=2026-11-13T00:00:00Z", http.NoBody))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"requests":[],"count":0,"total":0,"page":1,"per_page":100}`, w.Body.String())
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", Prefix+"?decided_since=last-week", http.NoBody))
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// #3556: a page of the list, with how many match in all.
func TestListPages(t *testing.T) {
	st := &filteredStore{store: &store{rows: waitingRows()}}
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &approval.Service{Store: st},
		Actor:   func(*http.Request) *approval.Actor { return &approval.Actor{Email: "a@b.io", Admin: true} },
	})
	for _, tc := range []struct {
		query         string
		limit, offset int
		page          string
	}{
		{"?page=3&per_page=25&site=docs&kind=application", 25, 50, `"page":3,"per_page":25`},
		{"?per_page=9999", approval.MaxLimit, 0, `"page":1,"per_page":500`},
		{"?page=0&per_page=-1", approval.DefaultLimit, 0, `"page":1,"per_page":100`},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", Prefix+tc.query, http.NoBody))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, [2]int{tc.limit, tc.offset}, [2]int{st.last.Limit, st.last.Offset}, tc.query)
		assert.Contains(t, w.Body.String(), tc.page)
		assert.Contains(t, w.Body.String(), `"total":4`)
	}
	st.err = errors.New("down")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", Prefix, http.NoBody))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

// planReader reads the calls of the plan apr_1 while it is kept.
type planReader struct{ err error }

func (p planReader) Call(_ context.Context, _ string, n int) (*approval.PlanCall, error) {
	if p.err != nil {
		return nil, p.err
	}
	if n > 5 {
		return nil, approval.ErrNoPlanCall
	}
	return &approval.PlanCall{Number: n, Of: 5, Operation: "addMembers", Items: 500, Arguments: "{}"}, nil
}

// TestPlanCallRoute reads one recorded call for whoever may read the request
// (#2438).
func TestPlanCallRoute(t *testing.T) {
	for name, tt := range map[string]struct {
		email, path string
		err         error
		code        int
	}{
		"an approver":   {"lead@example.com", "/apr_1/plan/2", nil, http.StatusOK},
		"the requester": {"jane@example.com", "/apr_1/plan/2", nil, http.StatusOK},
		"a stranger":    {"sam@example.com", "/apr_1/plan/2", nil, http.StatusNotFound},
		"past the last": {"lead@example.com", "/apr_1/plan/6", nil, http.StatusNotFound},
		"not a number":  {"lead@example.com", "/apr_1/plan/two", nil, http.StatusNotFound},
		"another":       {"lead@example.com", "/apr_2/plan/1", nil, http.StatusNotFound},
		"ended":         {"lead@example.com", "/apr_1/plan/1", approval.ErrPlanNotKept, http.StatusGone},
		"not a plan":    {"jane@example.com", "/apr_form/plan/1", nil, http.StatusGone},
		"nobody at all": {"", "/apr_1/plan/1", nil, http.StatusUnauthorized},
		"store is away": {"lead@example.com", "/apr_1/plan/1", errors.New("sealed text here"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &approval.Service{Store: &store{rows: map[string]*approval.Request{
				"apr_form": {ID: "apr_form", SubjectKind: approval.SubjectScriptVersion, RequesterEmail: "jane@example.com"},
			}}, Scripts: scripts{}, Plans: planReader{err: tt.err}}
			_, err := svc.SubmitPlan(context.Background(), approval.SubmitPlan{ID: "apr_1", Approvers: []string{"lead@example.com"}, RequesterEmail: "jane@example.com"})
			require.NoError(t, err)
			mux := http.NewServeMux()
			Register(mux, func(h http.Handler) http.Handler { return h }, Config{Service: svc, Actor: func(*http.Request) *approval.Actor {
				if tt.email == "" {
					return nil
				}
				return &approval.Actor{Email: tt.email}
			}})
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, Prefix+tt.path, http.NoBody))
			assert.Equal(t, tt.code, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "sealed text")
		})
	}
}

// FileRequests implements the approvals of a file over the memory store.
func (s *store) FileRequests(_ context.Context, kind, id string, version int) ([]approval.Request, error) {
	out := []approval.Request{}
	for _, r := range s.rows {
		if r.File != nil && r.File.Kind == kind && r.File.ID == id && (version == 0 || r.Version == version) {
			out = append(out, *r)
		}
	}
	return out, nil
}

type callerKey struct{}

// TestFileApprovalsRoute is where a file's versions stand for somebody who may
// read the file, asked as the caller, and nothing for anybody else (#2439).
func TestFileApprovalsRoute(t *testing.T) {
	kept := &store{rows: map[string]*approval.Request{}}
	svc := &approval.Service{Store: kept, Scripts: scripts{}, Opens: func(ctx context.Context, ref string, _ int) (string, error) {
		if ctx.Value(callerKey{}) != "jane" || ref != "mcp:resource:r1" {
			return "", approval.ErrNotFound
		}
		return ref, nil
	}}
	_, err := svc.SubmitFile(context.Background(), approval.SubmitFile{
		Script: "sync", Owner: "jane@example.com", Approvers: []string{"dana@example.com"},
		File: approval.File{Kind: approval.FileResource, ID: "r1", Reference: "mcp:resource:r1", Name: "locations.csv", Version: 7},
	})
	require.NoError(t, err)
	var who *approval.Actor
	mux := http.NewServeMux()
	register := func(as func(*http.Request) context.Context) func(ref string) *httptest.ResponseRecorder {
		mux = http.NewServeMux()
		Register(mux, func(h http.Handler) http.Handler { return h }, Config{Service: svc, Actor: func(*http.Request) *approval.Actor { return who }, As: as})
		return func(ref string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, Prefix+"/files?reference="+ref, http.NoBody))
			return w
		}
	}
	get := register(func(r *http.Request) context.Context { return context.WithValue(r.Context(), callerKey{}, "jane") })
	assert.Equal(t, http.StatusUnauthorized, get("mcp:resource:r1").Code)
	who = &approval.Actor{Email: "jane@example.com"}
	w := get("mcp:resource:r1")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"versions":[{"version":7,"status":"pending","request_id":"`)
	assert.Equal(t, http.StatusNotFound, get("mcp:resource:r2").Code)
	assert.Equal(t, http.StatusNotFound, get("").Code)
	assert.Equal(t, http.StatusNotFound, register(nil)("mcp:resource:r1").Code, "a request that says nobody asked opens nothing")
}
