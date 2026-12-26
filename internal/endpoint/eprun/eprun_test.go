package eprun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/livewrite"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// memBindings is an epbinding.Store over one map, with a stamp a test moves
// as a save would.
type memBindings struct {
	mu       sync.Mutex
	byName   map[string]*epbinding.Binding
	stamps   map[string]epbinding.Stamp
	failures []epbinding.Failure
	reads    int
}

func newBindings(bs ...*epbinding.Binding) *memBindings {
	m := &memBindings{byName: map[string]*epbinding.Binding{}, stamps: map[string]epbinding.Stamp{}}
	for _, b := range bs {
		m.byName[b.Name] = b
		m.stamps[b.Name] = epbinding.Stamp{Binding: time.Unix(1, 0), Script: time.Unix(1, 0)}
	}
	return m
}

func (m *memBindings) touch(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.stamps[name]
	st.Script = st.Script.Add(time.Second)
	m.stamps[name] = st
}

func (*memBindings) Set(context.Context, *epbinding.Binding) error { return nil }
func (*memBindings) GetByID(context.Context, string) (*epbinding.Binding, error) {
	return nil, epbinding.ErrNotFound
}

func (*memBindings) ByScript(context.Context, string) ([]epbinding.Binding, error) {
	return []epbinding.Binding{}, nil
}

func (m *memBindings) GetByName(_ context.Context, name string) (*epbinding.Binding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reads++
	if b, ok := m.byName[name]; ok {
		return b, nil
	}
	return nil, epbinding.ErrNotFound
}

func (*memBindings) List(context.Context, epbinding.Filter) ([]epbinding.Binding, int, error) {
	return nil, 0, nil
}

func (*memBindings) Enable(context.Context, string, bool, string) error { return nil }
func (*memBindings) Delete(context.Context, string) error               { return nil }

func (m *memBindings) RecordFailure(ctx context.Context, f epbinding.Failure) error {
	if ctx.Err() != nil {
		return fmt.Errorf("the call ended: %w", ctx.Err())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failures = append(m.failures, f)
	return nil
}

func (m *memBindings) Failures(context.Context, string, int) ([]epbinding.Failure, error) {
	return m.failures, nil
}

func (*memBindings) SweepFailures(context.Context, time.Time) (int64, error) { return 0, nil }

func (m *memBindings) Stamp(_ context.Context, name string) (epbinding.Stamp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.stamps[name]
	if !ok {
		return st, epbinding.ErrNotFound
	}
	return st, nil
}

// memScripts holds one script and its versions.
type memScripts struct {
	mu       sync.Mutex
	sc       *script.Script
	versions map[int]*script.Version
}

func (m *memScripts) save(source string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := len(m.versions) + 1
	m.versions[next] = &script.Version{
		ID: "v" + strconv.Itoa(next), ScriptID: m.sc.ID, Version: next, Source: source,
		Author: "jane@example.com", AuthorRoles: []string{"analyst"},
	}
	cp := *m.sc
	cp.Version = next
	m.sc = &cp
}

func (m *memScripts) GetByID(context.Context, string) (*script.Script, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sc, nil
}

func (m *memScripts) GetVersion(_ context.Context, _ string, version int) (*script.Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.versions[version], nil
}

type memAudit struct {
	mu     sync.Mutex
	events []middleware.AuditEvent
}

func (a *memAudit) Log(ctx context.Context, e middleware.AuditEvent) error {
	if ctx.Err() != nil {
		return fmt.Errorf("the call ended: %w", ctx.Err())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, e)
	return nil
}

// lookupServer is an MCP server with one tool a handler calls, which reports
// the identity the call arrived with.
func lookupServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	server.AddTool(&mcp.Tool{Name: "lookup", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]any
		_ = json.Unmarshal(req.Params.Arguments, &args)
		who, sub := "", ""
		if u := middleware.GetPreAuthenticatedUser(ctx); u != nil {
			who, sub = u.UserID, u.OnBehalfOfSub
		}
		out, _ := json.Marshal(map[string]any{"id": args["id"], "who": who, "sub": sub, "source": middleware.GetSource(ctx)})
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(out)}}}, nil
	})
	// stall answers only when the call's context ends.
	server.AddTool(&mcp.Tool{Name: "stall", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	return server
}

const lookupSource = `
def handle(req):
    """Looks an order up."""
    res = platform.call("lookup", {"id": req["params"]["id"]})
    caller = req["caller"]
    return {"status": 200, "headers": {"X-Order": req["params"]["id"]}, "json": {"order": res, "q": req["query"].get("q"), "caller": caller["email"] if caller else None}}
`

type fixture struct {
	runner   *Runner
	bindings *memBindings
	scripts  *memScripts
	audit    *memAudit
}

func newFixture(t *testing.T, source string) *fixture {
	t.Helper()
	b := &epbinding.Binding{
		ID: "e1", ScriptID: "s1", Name: "orders", Methods: []string{"GET"}, Path: "/{id}", AuthMode: epbinding.AuthAuthenticated,
		TimeoutSeconds: 5, MaxMemoryBytes: 64 << 20, MaxBodyBytes: 1 << 20, RateLimit: 600, CallerRateLimit: 60, Enabled: true,
	}
	scripts := &memScripts{sc: &script.Script{ID: "s1", Name: "order-lookup", OwnerEmail: "jane@example.com", Enabled: true, Status: script.StatusActive}, versions: map[int]*script.Version{}}
	scripts.save(source)
	f := &fixture{bindings: newBindings(b), scripts: scripts, audit: &memAudit{}}
	f.runner = &Runner{Bindings: f.bindings, Scripts: scripts, Server: lookupServer(), Audit: f.audit, Classifier: livewrite.Classifier(nil, nil)}
	return f
}

func (f *fixture) serve(t *testing.T, req Request) Response {
	t.Helper()
	target, err := f.runner.Resolve(context.Background(), "orders")
	require.NoError(t, err)
	return f.runner.Serve(context.Background(), target, req)
}

func decode(t *testing.T, body []byte) map[string]any {
	t.Helper()
	out := map[string]any{}
	require.NoError(t, json.Unmarshal(body, &out), string(body))
	return out
}

func TestServe_RunsTheHandlerAsTheScriptAndAnswersWithItsReturn(t *testing.T) {
	f := newFixture(t, lookupSource)
	resp := f.serve(t, Request{
		Method: "GET", Path: "/endpoints/orders/42", Params: map[string]string{"id": "42"},
		Query: map[string][]string{"q": {"first", "second"}}, Header: http.Header{"Authorization": {"Bearer secret"}},
		Caller: &Caller{UserID: "u1", Email: "ann@example.com", AuthType: "apikey"},
	})
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	assert.Equal(t, "42", resp.Header.Get("X-Order"))
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	out := decode(t, resp.Body)
	assert.Equal(t, "first", out["q"], "a query parameter's first value")
	assert.Equal(t, "ann@example.com", out["caller"])
	order, _ := out["order"].(map[string]any)
	assert.Equal(t, "42", order["id"])
	assert.Equal(t, "script:order-lookup", order["who"], "the handler's call is the script principal's")
	assert.Equal(t, middleware.SourceScript, order["source"], "and arrives with the script source")

	require.Len(t, f.audit.events, 1)
	e := f.audit.events[0]
	assert.Equal(t, SourceEndpoint, e.Source)
	assert.Equal(t, string(audit.EventTypeEndpointRequest), e.EventKind)
	assert.Equal(t, "script:order-lookup", e.UserID)
	assert.Equal(t, "orders", e.Parameters["endpoint"])
	assert.Equal(t, "ann@example.com", e.Parameters["caller"])
	assert.Equal(t, 200, e.Parameters["status"])
	assert.True(t, e.Success)
	assert.True(t, strings.HasPrefix(e.SessionID, "dpx_"))
	assert.Empty(t, f.bindings.failures)
}

// addressSubjects answers the saved subject when there is one and otherwise
// resolves every address to one subject, as subjects.Book does.
type addressSubjects struct{ subject string }

func (a addressSubjects) ForRun(_ context.Context, _, saved string) string {
	if saved != "" {
		return saved
	}
	return a.subject
}

// A request files where the version's saving session files (#2450), and a
// version saved before that was recorded resolves its author's address.
func TestServe_ActsForTheSubjectTheVersionWasSavedAs(t *testing.T) {
	f := newFixture(t, lookupSource)
	f.runner.Subjects = addressSubjects{subject: "oidc-sub"}
	req := Request{Method: "GET", Path: "/endpoints/orders/7", Params: map[string]string{"id": "7"}}

	resp := f.serve(t, req)
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	order, _ := decode(t, resp.Body)["order"].(map[string]any)
	assert.Equal(t, "oidc-sub", order["sub"], "no recorded subject: the address resolves")

	f.scripts.versions[1].AuthorSubject = "apikey:admin"
	resp = f.serve(t, req)
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	order, _ = decode(t, resp.Body)["order"].(map[string]any)
	assert.Equal(t, "apikey:admin", order["sub"], "the recorded subject wins")
}

func TestServe_TheHandlerIsNotShownTheCallersCredentials(t *testing.T) {
	f := newFixture(t, `
def handle(req):
    """Echoes the headers."""
    return {"json": req["headers"]}
`)
	resp := f.serve(t, Request{Method: "GET", Header: http.Header{
		"Authorization": {"Bearer k"}, "Cookie": {"s=1"}, "X-Api-Key": {"k"}, "Accept": {"a/b", "c/d"},
		"Proxy-Authorization": {"Basic p"}, epform.ViewerHeader: {"viewer-token"},
	}})
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	assert.Equal(t, map[string]any{"accept": "a/b, c/d"}, decode(t, resp.Body))
}

func TestServe_ReadsAJSONBodyAndAForm(t *testing.T) {
	f := newFixture(t, `
def handle(req):
    """Echoes what it was sent."""
    return {"json": {"json": req["json"], "form": req["form"], "body": str(req["body"]), "method": req["method"]}}
`)
	resp := f.serve(t, Request{Method: "POST", Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}}, Body: []byte(`{"a":[1,2]}`)})
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	out := decode(t, resp.Body)
	assert.Equal(t, map[string]any{"a": []any{float64(1), float64(2)}}, out["json"])
	assert.Nil(t, out["form"])

	resp = f.serve(t, Request{Method: "POST", Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Body: []byte("name=Ann&name=Bo&x=1")})
	out = decode(t, resp.Body)
	assert.Equal(t, map[string]any{"name": "Ann", "x": "1"}, out["form"])
	assert.Nil(t, out["json"])

	resp = f.serve(t, Request{Method: "POST", Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(`{nope`)})
	assert.Equal(t, http.StatusBadRequest, resp.Status, "a body that says it is JSON and is not is refused")
}

// #2172: a handler past its timeout gets 504, and the failure, with its
// error, is kept for the owner.
func TestServe_PastItsTimeoutIs504AndKept(t *testing.T) {
	f := newFixture(t, `
def handle(req):
    """Waits on a call that never answers."""
    return {"json": platform.call("stall", {})}
`)
	f.runner.unit = 20 * time.Millisecond
	resp := f.serve(t, Request{Method: "GET"})
	assert.Equal(t, http.StatusGatewayTimeout, resp.Status)
	assert.Equal(t, "the endpoint did not answer in time", decode(t, resp.Body)["error"], "the caller is told nothing about the script")
	require.Len(t, f.bindings.failures, 1)
	assert.Equal(t, http.StatusGatewayTimeout, f.bindings.failures[0].Status)
	assert.Contains(t, f.bindings.failures[0].Error, "time limit")
	assert.Equal(t, 1, f.bindings.failures[0].Version)
	assert.False(t, f.audit.events[0].Success)
}

// A run's memory is measured at a host call, so the handler calls one every
// 1,000 rows: the budget is crossed within the first few thousand, and the
// time limit, raised here, is never what stops it. With a call every 50,000
// rows and the fixture's 5 seconds, a loaded CI runner at -race -cpu=1 reached
// the time limit first on every run.
func TestServe_PastItsMemoryIs503(t *testing.T) {
	f := newFixture(t, `
def handle(req):
    """Holds too much."""
    rows = []
    for i in range(200000):
        rows.append({"i": i, "s": "x" * 100})
        platform.call("lookup", {"id": "1"}) if i % 1000 == 0 else None
    return {"json": len(rows)}
`)
	f.bindings.byName["orders"].MaxMemoryBytes = 1 << 20
	f.bindings.byName["orders"].TimeoutSeconds = 120
	resp := f.serve(t, Request{Method: "GET"})
	assert.Equal(t, http.StatusServiceUnavailable, resp.Status, string(resp.Body))
	require.Len(t, f.bindings.failures, 1)
	assert.Contains(t, f.bindings.failures[0].Error, "memory")
}

func TestServe_AMalformedReturnIs500AndKept(t *testing.T) {
	for name, src := range map[string]string{
		"not a dict":      "def handle(req):\n    return 3\n",
		"unknown key":     "def handle(req):\n    return {\"code\": 200}\n",
		"json and body":   "def handle(req):\n    return {\"json\": 1, \"body\": \"x\"}\n",
		"bad status":      "def handle(req):\n    return {\"status\": 99}\n",
		"status a string": "def handle(req):\n    return {\"status\": \"200\"}\n",
		"reserved header": "def handle(req):\n    return {\"headers\": {\"Set-Cookie\": \"s=1\"}}\n",
		"cors header":     "def handle(req):\n    return {\"headers\": {\"Access-Control-Allow-Origin\": \"*\"}}\n",
		"bad header":      "def handle(req):\n    return {\"headers\": {\"X-A\": \"a\\r\\nb\"}}\n",
		"header not str":  "def handle(req):\n    return {\"headers\": {\"X-A\": 1}}\n",
		"headers list":    "def handle(req):\n    return {\"headers\": [1]}\n",
		"body an int":     "def handle(req):\n    return {\"body\": 1}\n",
		"key not str":     "def handle(req):\n    return {1: 2}\n",
		"script fails":    "def handle(req):\n    fail(\"nope\")\n",
		"no handle":       "def main():\n    pass\n",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, src)
			resp := f.serve(t, Request{Method: "GET"})
			assert.Equal(t, http.StatusInternalServerError, resp.Status, string(resp.Body))
			require.Len(t, f.bindings.failures, 1)
			assert.NotEmpty(t, f.bindings.failures[0].Error)
		})
	}
}

func TestServe_BodyForms(t *testing.T) {
	for name, tc := range map[string]struct {
		src, contentType, body string
		status                 int
	}{
		"string":         {"def handle(req):\n    return {\"body\": \"hi\"}\n", "text/plain; charset=utf-8", "hi", 200},
		"bytes":          {"def handle(req):\n    return {\"body\": b\"hi\"}\n", "application/octet-stream", "hi", 200},
		"own type":       {"def handle(req):\n    return {\"status\": 201, \"headers\": {\"Content-Type\": \"text/csv\"}, \"body\": \"a,b\"}\n", "text/csv", "a,b", 201},
		"empty":          {"def handle(req):\n    return {\"status\": 204}\n", "", "", 204},
		"json of a list": {"def handle(req):\n    return {\"json\": [1, \"a\", None]}\n", "application/json", `[1,"a",null]`, 200},
	} {
		t.Run(name, func(t *testing.T) {
			resp := newFixture(t, tc.src).serve(t, Request{Method: "GET"})
			assert.Equal(t, tc.status, resp.Status)
			assert.Equal(t, tc.contentType, resp.Header.Get("Content-Type"))
			assert.Equal(t, tc.body, string(resp.Body))
		})
	}
}

func TestServe_ADisabledScriptIs503(t *testing.T) {
	f := newFixture(t, lookupSource)
	f.scripts.sc.Enabled = false
	resp := f.serve(t, Request{Method: "GET"})
	assert.Equal(t, http.StatusServiceUnavailable, resp.Status)
	assert.Equal(t, "this endpoint is not available", decode(t, resp.Body)["error"])
}

func TestServe_ExportsAreRefused(t *testing.T) {
	f := newFixture(t, "def handle(req):\n    platform.export(name = \"x\", rows = [{\"a\": 1}], format = \"csv\")\n    return {}\n")
	resp := f.serve(t, Request{Method: "GET"})
	assert.Equal(t, http.StatusInternalServerError, resp.Status)
	require.Len(t, f.bindings.failures, 1)
	assert.Contains(t, f.bindings.failures[0].Error, "not available to an endpoint")
}

// #2172: after a new version is saved, the next request runs it. The stamp
// is what tells a replica; a request on an unchanged stamp reads nothing
// else.
func TestResolve_ANewVersionIsRunByTheNextRequest(t *testing.T) {
	f := newFixture(t, "def handle(req):\n    return {\"json\": 1}\n")
	assert.Equal(t, "1", string(f.serve(t, Request{Method: "GET"}).Body))
	reads := f.bindings.reads
	assert.Equal(t, "1", string(f.serve(t, Request{Method: "GET"}).Body))
	assert.Equal(t, reads, f.bindings.reads, "an unchanged stamp reuses what the replica holds")

	f.scripts.save("def handle(req):\n    return {\"json\": 2}\n")
	f.bindings.touch("orders")
	assert.Equal(t, "2", string(f.serve(t, Request{Method: "GET"}).Body))
}

// A stamp that moved without a new version (the binding's limits changed)
// keeps the compiled module.
func TestResolve_KeepsTheProgramOfTheSameVersion(t *testing.T) {
	f := newFixture(t, lookupSource)
	first, err := f.runner.Resolve(context.Background(), "orders")
	require.NoError(t, err)
	f.bindings.touch("orders")
	second, err := f.runner.Resolve(context.Background(), "orders")
	require.NoError(t, err)
	assert.NotSame(t, first, second)
	assert.Same(t, first.program, second.program)
}

func TestResolve_AnUnknownNameIsNotFound(t *testing.T) {
	f := newFixture(t, lookupSource)
	_, err := f.runner.Resolve(context.Background(), "nope")
	require.ErrorIs(t, err, epbinding.ErrNotFound)
}

func TestResolve_ReadFailures(t *testing.T) {
	f := newFixture(t, lookupSource)
	f.scripts.sc = nil
	_, err := f.runner.Resolve(context.Background(), "orders")
	require.ErrorIs(t, err, epbinding.ErrNotFound, "a binding whose script is gone serves nothing")

	f = newFixture(t, lookupSource)
	f.scripts.versions = map[int]*script.Version{}
	_, err = f.runner.Resolve(context.Background(), "orders")
	require.ErrorContains(t, err, "has no version")
}

func TestRequestValue_RefusesAFormThatIsNotOne(t *testing.T) {
	_, err := requestValue(Request{Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Body: []byte("a=%zz")})
	require.Error(t, err)
}

func TestFailedRun(t *testing.T) {
	assert.Equal(t, http.StatusInternalServerError, failedRun(errors.New("boom")).Status)
}

// A replica past MaxConcurrent running handlers answers the next with 503
// and Retry-After once its wait for a slot ends, and runs nothing.
func TestServe_PastTheConcurrencyCapIs503(t *testing.T) {
	f := newFixture(t, lookupSource)
	f.runner.SlotWait = time.Millisecond
	target, err := f.runner.Resolve(context.Background(), "orders")
	require.NoError(t, err)
	f.runner.slotsOnce.Do(func() { f.runner.slots = make(chan struct{}, MaxConcurrent) })
	for range MaxConcurrent {
		f.runner.slots <- struct{}{}
	}
	resp := f.runner.Serve(context.Background(), target, Request{Method: "GET"})
	assert.Equal(t, http.StatusServiceUnavailable, resp.Status)
	assert.Equal(t, "1", resp.Header.Get("Retry-After"))
	assert.Empty(t, f.audit.events, "nothing ran")

	<-f.runner.slots
	resp = f.runner.Serve(context.Background(), target, Request{Method: "GET", Params: map[string]string{"id": "1"}})
	assert.Equal(t, http.StatusOK, resp.Status, "a freed slot is taken")
}

// A request past MaxConcurrent waits for a slot and runs once one comes free
// within its wait (#2682), and a request whose caller went away while waiting
// is not run.
func TestServe_ARequestPastTheCapWaitsForASlot(t *testing.T) {
	f := newFixture(t, lookupSource)
	f.runner.SlotWait = time.Hour
	target, err := f.runner.Resolve(context.Background(), "orders")
	require.NoError(t, err)
	f.runner.slotsOnce.Do(func() { f.runner.slots = make(chan struct{}, MaxConcurrent) })
	for range MaxConcurrent {
		f.runner.slots <- struct{}{}
	}
	done := make(chan Response, 1)
	go func() {
		done <- f.runner.Serve(context.Background(), target, Request{Method: "GET", Params: map[string]string{"id": "1"}})
	}()
	// The request is waiting while every slot is held; one slot freed lets
	// it run.
	select {
	case <-done:
		t.Fatal("a request past the cap was answered before a slot came free")
	default:
	}
	<-f.runner.slots
	resp := <-done
	assert.Equal(t, http.StatusOK, resp.Status)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for len(f.runner.slots) < MaxConcurrent {
		f.runner.slots <- struct{}{}
	}
	before := len(f.audit.events)
	resp = f.runner.Serve(ctx, target, Request{Method: "GET"})
	assert.Equal(t, http.StatusServiceUnavailable, resp.Status, "a caller gone while waiting is not run")
	assert.Len(t, f.audit.events, before)
}

// tokenSource mints a token on a request with no ?token and verifies the one
// it is given on a request with one (#2175).
const tokenSource = `
def handle(req):
    """Mints a token, or verifies the one the request carries."""
    tok = req["query"].get("token")
    if tok == None:
        return {"json": {"token": platform.mint_token({"applicant": "a-17"}, 600, secret = "credit-key", single_use = True)}}
    return {"json": platform.verify_token(tok, secret = "credit-key")}
`

// tokenUses is the single-use record in memory.
type tokenUses struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (u *tokenUses) Use(ctx context.Context, id string, _ time.Time) (bool, error) {
	if ctx.Err() != nil {
		return false, fmt.Errorf("the call ended: %w", ctx.Err())
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	first := !u.seen[id]
	u.seen[id] = true
	return first, nil
}

func (*tokenUses) Sweep(context.Context, time.Time) (int64, error) { return 0, nil }

// A token one request to an endpoint mints verifies on a later request to the
// same endpoint with its claims intact, once; it is refused at another
// endpoint; and the key is read for the persona the version's author roles
// resolve to.
func TestServe_ATokenMintedByOneRequestVerifiesOnALaterOne(t *testing.T) {
	f := newFixture(t, tokenSource)
	other := *f.bindings.byName["orders"]
	other.ID, other.Name = "e2", "elsewhere"
	f.bindings.byName["elsewhere"] = &other
	f.bindings.stamps["elsewhere"] = f.bindings.stamps["orders"]
	var personas []string
	f.runner.Tokens = &scripttoken.Issuer{
		Keys: func(_ context.Context, name, persona string, _ bool) (string, error) {
			personas = append(personas, persona)
			return "signing-" + name, nil
		},
		Uses:      &tokenUses{seen: map[string]bool{}},
		Authority: func(roles []string) (string, bool) { return strings.Join(roles, "+"), false },
	}
	f.scripts.versions[1].AuthorRoles = []string{"sales"}

	mintedResp := f.serve(t, Request{Method: "GET"})
	assert.True(t, mintedResp.Secret, "an answer after platform.mint_token is never compressed (#2655)")
	minted := decode(t, mintedResp.Body)
	tok, _ := minted["token"].(string)
	require.NotEmpty(t, tok, "%v", minted)

	verify := func(name string) map[string]any {
		target, err := f.runner.Resolve(context.Background(), name)
		require.NoError(t, err)
		resp := f.runner.Serve(context.Background(), target, Request{Method: "GET", Query: map[string][]string{"token": {tok}}})
		require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
		assert.False(t, resp.Secret, "verifying a token the caller sent hands the run no secret")
		return decode(t, resp.Body)
	}
	elsewhere := verify("elsewhere")
	assert.Equal(t, false, elsewhere["ok"])
	assert.Equal(t, scripttoken.ReasonOtherEndpoint, elsewhere["reason"])

	first := verify("orders")
	assert.Equal(t, true, first["ok"], "%v", first)
	assert.Equal(t, map[string]any{"applicant": "a-17"}, first["claims"])
	second := verify("orders")
	assert.Equal(t, false, second["ok"])
	assert.Equal(t, scripttoken.ReasonUsed, second["reason"])
	assert.Equal(t, []string{"sales", "sales", "sales", "sales"}, personas)
}

// Without an issuer the members refuse and the request fails as a failed run.
func TestServe_TokensWithoutAnIssuerFail(t *testing.T) {
	f := newFixture(t, tokenSource)
	resp := f.serve(t, Request{Method: "GET"})
	assert.Equal(t, http.StatusInternalServerError, resp.Status)
	require.Len(t, f.bindings.failures, 1)
	assert.Contains(t, f.bindings.failures[0].Error, "issues no tokens")
}

// An endpoint request's statements claim its caller (#2403): the user and
// address the platform authenticated, and nobody on a public endpoint.
func TestEndpointClaims(t *testing.T) {
	assert.Equal(t, scriptsession.EndpointCaller{}, endpointClaims(nil))
	assert.Equal(t, scriptsession.EndpointCaller{UserID: "sub-1", Email: "a@example.com"},
		endpointClaims(&Caller{UserID: "sub-1", Email: "a@example.com", Persona: "analyst", KeyName: "k"}))
}

// TestCallerValue_AnApplicationCaller is #2878: a person an application's
// identity provider signed in reaches the handler with who the provider says
// they are and the claims mapped, and the audit row names them as the
// application's person; no token reaches either.
func TestCallerValue_AnApplicationCaller(t *testing.T) {
	v, err := callerValue(&Caller{
		UserID: "application:partner/dev", Email: "dana@partner.example", AuthType: AuthTypeApplication,
		Issuer: "https://idp.example", Subject: "u-1", EmailVerified: true, Name: "Dana", Claims: map[string]any{"roles": []any{"a"}},
	})
	require.NoError(t, err)
	asDict := func(v starlark.Value) *starlark.Dict {
		d, ok := v.(*starlark.Dict)
		require.True(t, ok, "a dict")
		return d
	}
	d := asDict(v)
	for key, want := range map[string]string{"issuer": `"https://idp.example"`, "subject": `"u-1"`, "auth_type": `"application"`, "email_verified": "True", "claims": `{"roles": ["a"]}`} {
		got, found, _ := d.Get(starlark.String(key))
		require.True(t, found, key)
		assert.Equal(t, want, got.String(), key)
	}
	platform, err := callerValue(&Caller{UserID: "u", AuthType: "apikey"})
	require.NoError(t, err)
	_, found, _ := asDict(platform).Get(starlark.String("issuer"))
	assert.False(t, found, "a platform caller has no issuer")
	none, err := callerValue(nil)
	require.NoError(t, err)
	assert.Equal(t, starlark.None, none)
	empty, err := callerValue(&Caller{AuthType: AuthTypeApplication})
	require.NoError(t, err)
	got, _, _ := asDict(empty).Get(starlark.String("claims"))
	assert.Equal(t, "{}", got.String())

	f := newFixture(t, lookupSource)
	resp := f.serve(t, Request{
		Method: "GET", Path: "/endpoints/orders/42", Params: map[string]string{"id": "42"},
		Caller: &Caller{UserID: "application:partner/dev", Email: "dana@partner.example", AuthType: AuthTypeApplication, Issuer: "https://idp.example", Subject: "u-1"},
	})
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	e := f.audit.events[len(f.audit.events)-1]
	assert.Equal(t, "application:partner/dev", e.Parameters["caller_id"])
	assert.Equal(t, "https://idp.example", e.Parameters["caller_issuer"])
	assert.Equal(t, "u-1", e.Parameters["caller_subject"])
}

type refusals map[string]string

func (r refusals) RunRefusal(address string) string { return r[address] }

// An endpoint whose owner is set to No access answers nothing it computes
// (#2269), and runs nothing.
func TestServe_AnOwnerWithNoAccessIs503(t *testing.T) {
	f := newFixture(t, lookupSource)
	f.runner.Access = refusals{"jane@example.com": "jane@example.com is set to No access"}
	resp := f.serve(t, Request{Method: "GET", Params: map[string]string{"id": "42"}})
	assert.Equal(t, http.StatusServiceUnavailable, resp.Status)
	assert.Equal(t, "this endpoint is not available", decode(t, resp.Body)["error"])
	assert.NotContains(t, string(resp.Body), "jane@example.com", "the caller is not told who")

	f.runner.Access = refusals{}
	assert.Equal(t, http.StatusOK, f.serve(t, Request{Method: "GET", Params: map[string]string{"id": "42"}}).Status)
}

// While its page is captured an endpoint writes nothing: the call is refused,
// the failure is not kept as the endpoint's, and the audit row says why (#2949).
func TestServe_ACaptureWritesNothing(t *testing.T) {
	f := newFixture(t, `
def handle(req):
    """Writes."""
    platform.call("manage_resource", {"action": "create"})
    return {"json": {}}
`)
	target, err := f.runner.Resolve(context.Background(), "orders")
	require.NoError(t, err)
	ctx, refusal := scriptsession.WithRefusal(scriptsession.WithNoWrites(context.Background()))
	resp := f.runner.Serve(ctx, target, Request{Method: "GET", Caller: &Caller{Email: "pat@example.com"}})
	assert.Equal(t, http.StatusInternalServerError, resp.Status)
	assert.Contains(t, refusal.Reason(), "manage_resource", "whoever asked for the capture reads why (#3070)")
	assert.Contains(t, refusal.Reason(), "was refused: a page being captured writes nothing")
	assert.NotContains(t, string(resp.Body), "manage_resource", "the page reads what a visitor reads")
	assert.Empty(t, f.bindings.failures)
	require.Len(t, f.audit.events, 1)
	assert.Equal(t, true, f.audit.events[0].Parameters["page_capture"])
	assert.Contains(t, f.audit.events[0].ErrorMessage, "persists outside this run")

	f.serve(t, Request{Method: "GET"})
	assert.NotContains(t, f.audit.events[1].Parameters, "page_capture")
	assert.NotEmpty(t, f.bindings.failures)
}

// While its page is captured an endpoint reads by operation id, an operation
// marked as only reading included, and what writes or cannot be resolved is
// refused before it is sent (#3070). The response says only that it failed.
func TestServe_ACaptureReadsByOperationID(t *testing.T) {
	for _, tc := range []struct {
		operation string
		headers   string
		status    int
		sent      int
	}{
		{"listItems", "{}", http.StatusOK, 1},
		{"searchItems", "{}", http.StatusOK, 1},
		{"createItem", "{}", http.StatusInternalServerError, 0},
		{"unknown", "{}", http.StatusInternalServerError, 0},
		{"listItems", `{"X-HTTP-Method-Override": "DELETE"}`, http.StatusInternalServerError, 0},
	} {
		t.Run(tc.operation+tc.headers, func(t *testing.T) {
			f := newFixture(t, fmt.Sprintf(`
def handle(req):
    """Lists the items."""
    got = platform.call("api_invoke_endpoint", {"connection": "example-api", "operation_id": %q, "headers": %s})
    return {"json": got}
`, tc.operation, tc.headers))
			sent := 0
			mcp.AddTool(f.runner.Server, &mcp.Tool{Name: "api_invoke_endpoint"},
				func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
					sent++
					return &mcp.CallToolResult{}, map[string]any{"items": "two"}, nil
				})
			methods := map[string]string{"listItems": "GET", "createItem": "POST", "searchItems": "POST"}
			f.runner.Classifier = &toolwrite.Classifier{
				ResolveMethod: func(_, _, id string) (string, bool) { m, ok := methods[id]; return m, ok },
				OnlyReads:     func(args map[string]any) bool { return args["operation_id"] == "searchItems" },
			}
			target, err := f.runner.Resolve(context.Background(), "orders")
			require.NoError(t, err)
			resp := f.runner.Serve(scriptsession.WithNoWrites(context.Background()), target, Request{Method: "GET"})
			assert.Equal(t, tc.status, resp.Status, string(resp.Body))
			assert.Equal(t, tc.sent, sent)
			if tc.status != http.StatusOK {
				assert.Contains(t, string(resp.Body), "the endpoint failed")
				assert.NotContains(t, string(resp.Body), "api_invoke_endpoint")
			}
		})
	}
}

// A runner given no classifier answers visitors and refuses a capture (#3070).
func TestServe_ACaptureNeedsAClassifier(t *testing.T) {
	f := newFixture(t, lookupSource)
	f.runner.Classifier = nil
	req := Request{Method: "GET", Params: map[string]string{"id": "1"}}
	assert.Equal(t, http.StatusOK, f.serve(t, req).Status)
	target, err := f.runner.Resolve(context.Background(), "orders")
	require.NoError(t, err)
	resp := f.runner.Serve(scriptsession.WithNoWrites(context.Background()), target, req)
	assert.Equal(t, http.StatusInternalServerError, resp.Status)
	assert.Contains(t, string(resp.Body), "could not start")
}
