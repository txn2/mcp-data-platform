package epcall

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// echo answers what reached it: the request as the handler read it, and the
// environment it ran in.
const echo = `def handle(req):
    if req["path"].endswith("/plain"):
        return {"status": 201, "body": "done", "headers": {"X-From": "handler"}}
    if req["path"].endswith("/logo"):
        return {"status": 200, "body": b"\x89PNG\xff", "headers": {"Content-Type": "image/png"}}
    return {"json": {
        "env": platform.environment(), "method": req["method"], "path": req["path"], "query": req["query"],
        "body": str(req["body"]), "parsed": req["json"], "headers": req["headers"], "cookies": req["cookies"],
        "ip": req["client_ip"], "caller": req["caller"]["email"] if req["caller"] else "",
    }}
`

const appShop = "app_shop"

type bindings struct {
	epbinding.Store
	byName map[string]*epbinding.Binding
	apps   map[string]string
}

func (b *bindings) GetByName(_ context.Context, name string) (*epbinding.Binding, error) {
	if found, ok := b.byName[name]; ok {
		return found, nil
	}
	return nil, epbinding.ErrNotFound
}

func (b *bindings) Stamp(_ context.Context, name string) (epbinding.Stamp, error) {
	if _, ok := b.byName[name]; !ok {
		return epbinding.Stamp{}, epbinding.ErrNotFound
	}
	return epbinding.Stamp{Binding: time.Unix(1, 0), Application: b.apps[name]}, nil
}

func (*bindings) RecordFailure(context.Context, epbinding.Failure) error { return nil }

type scripts struct{}

func (scripts) GetByID(_ context.Context, id string) (*script.Script, error) {
	return &script.Script{ID: id, Name: id, Version: 1, Source: echo, OwnerEmail: "jane@example.com", Enabled: true, Status: script.StatusActive}, nil
}

func (scripts) GetVersion(_ context.Context, id string, version int) (*script.Version, error) {
	return &script.Version{ID: "v1", ScriptID: id, Version: version, Source: echo}, nil
}

type environmentsOf struct{ appenv.Resolver }

func (environmentsOf) ForScript(_ context.Context, _, env string) (*appenv.Script, error) {
	if env == "" {
		env = "prod"
	}
	if env != "dev" && env != "prod" {
		return nil, appenv.ErrNoEnvironment
	}
	return &appenv.Script{OK: true, Environment: env, Version: 1, Variables: map[string]string{"NAME": env}, Last: env == "prod"}, nil
}

type audited struct{ rows []middleware.AuditEvent }

func (a *audited) Log(ctx context.Context, e middleware.AuditEvent) error {
	if ctx.Err() != nil {
		return fmt.Errorf("the call ended: %w", ctx.Err())
	}
	a.rows = append(a.rows, e)
	return nil
}

type apps struct{ err error }

func (a apps) Get(context.Context, string) (*application.Application, error) {
	if a.err != nil {
		return nil, a.err
	}
	return &application.Application{
		ID: appShop, Name: "shop", OwnerEmail: "jane@example.com",
		Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}},
	}, nil
}

// noAnswer is the bot check of a request that carries no answer to it.
type noAnswer struct{}

func (noAnswer) Issue(context.Context, string, string) (botcheck.Challenge, error) {
	return botcheck.Challenge{}, nil
}

func (noAnswer) Verify(_ context.Context, _, _, answer string) error {
	if answer == "" {
		return botcheck.ErrMissing
	}
	return nil
}

type world struct {
	calls    *Service
	bindings *bindings
	audit    *audited
}

// newWorld is the call over the endpoint's own HTTP surface and runner, with
// endpoints of every access mode: callers lists analysts alone.
func newWorld() *world {
	w := &world{bindings: &bindings{byName: map[string]*epbinding.Binding{}, apps: map[string]string{"shop-api": appShop, "shop-portal": appShop}}, audit: &audited{}}
	add := func(name, mode string) *epbinding.Binding {
		b := &epbinding.Binding{
			ID: name, Name: name, ScriptID: "script_" + name, Methods: []string{"GET", "POST"}, Path: "/{route...}", AuthMode: mode,
			Enabled: true, MaxBodyBytes: 4096, MaxMemoryBytes: 64 << 20, TimeoutSeconds: 10, RateLimit: 600, CallerRateLimit: 600,
		}
		w.bindings.byName[name] = b
		return b
	}
	for _, name := range []string{"shop-api", "orders"} {
		add(name, epbinding.AuthAuthenticated).Callers = []string{"persona:analyst"}
	}
	add("open", epbinding.AuthPublic)
	add("contact", epbinding.AuthBotCheck).BotCheck = "default"
	add("shop-portal", epbinding.AuthApplication)
	h := &ephttp.Handler{
		Checker: noAnswer{},
		Runner: &eprun.Runner{
			Bindings: w.bindings, Scripts: scripts{}, Environments: environmentsOf{}, Audit: w.audit,
			Server: mcp.NewServer(&mcp.Implementation{Name: "test"}, nil),
		},
	}
	w.calls = &Service{Apps: apps{}}
	w.calls.Serve(h, func(p Person) (*eprun.Caller, error) {
		c := &eprun.Caller{UserID: p.UserID, Email: p.Email, AuthType: p.AuthType, KeyName: p.APIKey}
		if len(p.Roles) > 0 {
			c.Persona, c.Admin = p.Roles[0], p.Roles[0] == "admin"
		}
		if c.Persona == "external" {
			return nil, errors.New("an external persona reaches no endpoint")
		}
		return c, nil
	})
	return w
}

func as(role string) Person {
	return Person{UserID: "u_" + role, Email: role + "@example.com", AuthType: "oidc", Roles: []string{role}}
}

func (w *world) answer(t *testing.T, req Request) map[string]any {
	t.Helper()
	out, refusal := w.calls.Answer(t.Context(), req)
	require.Empty(t, refusal)
	for _, row := range w.audit.rows {
		require.Empty(t, row.ErrorMessage)
	}
	return out
}

func read(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	text, _ := out["body"].(string)
	got := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(text), &got), text)
	require.Equal(t, 200, out["status"], text)
	return got
}

// TestAnswer_RunsInTheEnvironmentAsTheCaller is #3171's first and last
// criteria: the handler runs in the environment named, and the request's
// audit row names the person who called.
func TestAnswer_RunsInTheEnvironmentAsTheCaller(t *testing.T) {
	w := newWorld()
	for _, env := range []string{"dev", "prod"} {
		out := w.answer(t, Request{
			Endpoint: "shop-api", Environment: env, Path: "/recount", Person: as("admin"),
			Method: "post", Query: map[string]any{"limit": float64(5), "tag": []any{"a", "b c"}}, Body: map[string]any{"full": true},
		})
		assert.Equal(t, 200, out["status"])
		assert.Equal(t, env, out["environment"])
		got := read(t, out)
		assert.Equal(t, env, got["env"])
		assert.Equal(t, "POST", got["method"])
		assert.Equal(t, "/environments/"+env+"/endpoints/shop-api/recount", got["path"])
		assert.Equal(t, map[string]any{"full": true}, got["parsed"])
		assert.Equal(t, "admin@example.com", got["caller"])
	}
	require.Len(t, w.audit.rows, 2)
	assert.Equal(t, "endpoint:shop-api", w.audit.rows[0].ToolName)
	assert.Equal(t, "admin@example.com", w.audit.rows[0].Parameters["caller"])
	assert.NotContains(t, w.audit.rows[0].Parameters, "body")
}

// TestAnswer_CarriesNothingTheCallerDidNotSend: the handler reads no header
// but the body's type, no cookie and no address.
func TestAnswer_CarriesNothingTheCallerDidNotSend(t *testing.T) {
	w := newWorld()
	got := read(t, w.answer(t, Request{Endpoint: "orders", Person: as("analyst"), Method: "POST", Body: "hello"}))
	assert.Equal(t, map[string]any{"content-type": "text/plain; charset=utf-8"}, got["headers"])
	assert.Empty(t, got["cookies"])
	assert.Empty(t, got["ip"])
	assert.Equal(t, "hello", got["body"])
}

// TestAnswer_TheEndpointsOwnRefusals: what the endpoint refuses comes back as
// the status and body it answers a request with, and nothing ran.
func TestAnswer_TheEndpointsOwnRefusals(t *testing.T) {
	w := newWorld()
	w.bindings.byName["open"].IPRateLimit = 1
	w.answer(t, Request{Endpoint: "open", Person: as("bo")})
	ran := len(w.audit.rows)
	for name, tc := range map[string]struct {
		req    Request
		status int
		says   string
	}{
		"not among callers":            {Request{Endpoint: "orders", Person: as("bo")}, 403, "does not admit this caller"},
		"not among callers, in an app": {Request{Endpoint: "shop-api", Environment: "dev", Person: as("bo")}, 403, "does not admit this caller"},
		"no bot check answer":          {Request{Endpoint: "contact", Person: as("admin")}, 403, "bot check"},
		"a method it does not answer":  {Request{Endpoint: "orders", Person: as("admin"), Method: "DELETE"}, 405, "DELETE"},
		"a path nothing answers":       {Request{Endpoint: "orders", Path: "/a/../b", Person: as("admin")}, 404, "no endpoint"},
		"no such environment":          {Request{Endpoint: "shop-api", Environment: "qa", Person: as("admin")}, 404, "no endpoint"},
		"no such endpoint":             {Request{Endpoint: "nope", Person: as("admin")}, 404, "no endpoint"},
		"one person past their limit":  {Request{Endpoint: "open", Person: as("bo")}, 429, "too many requests"},
		"a body past its limit": {
			Request{Endpoint: "orders", Person: as("admin"), Method: "POST", Body: strings.Repeat("x", 5000)}, 413, "larger than",
		},
	} {
		out := w.answer(t, tc.req)
		assert.Equal(t, tc.status, out["status"], name)
		assert.Contains(t, out["body"], tc.says, name)
	}
	assert.Len(t, w.audit.rows, ran, "no handler ran")
	assert.Equal(t, 200, w.answer(t, Request{Endpoint: "open", Person: as("ann")})["status"], "another person has their own limit")
}

// TestAnswer_RefusedBeforeTheHandler are the calls refused as tool calls.
func TestAnswer_RefusedBeforeTheHandler(t *testing.T) {
	w := newWorld()
	for name, tc := range map[string]struct {
		req  Request
		says string
	}{
		"an application's own users":    {Request{Endpoint: "shop-portal", Environment: "dev", Person: as("admin")}, "the application's own users"},
		"who does not release it":       {Request{Endpoint: "shop-api", Environment: "dev", Person: as("analyst")}, "only its owner and administrators release"},
		"an environment not named":      {Request{Endpoint: "shop-api", Person: as("admin")}, "one of dev, prod"},
		"an external person":            {Request{Endpoint: "open", Person: as("external")}, "external persona"},
		"nobody":                        {Request{Endpoint: "open"}, ErrNobody.Error()},
		"no endpoint":                   {Request{Person: as("admin")}, "endpoint is required"},
		"a method no endpoint answers":  {Request{Endpoint: "open", Person: as("admin"), Method: "CONNECT"}, "method is one of"},
		"a query in the path":           {Request{Endpoint: "open", Path: "/a?b=c", Person: as("admin")}, ErrPath.Error()},
		"a host in the path":            {Request{Endpoint: "open", Path: "https://example.com/a", Person: as("admin")}, ErrPath.Error()},
		"a path that does not decode":   {Request{Endpoint: "open", Path: "/%zz", Person: as("admin")}, ErrPath.Error()},
		"a query value that is a table": {Request{Endpoint: "open", Person: as("admin"), Query: map[string]any{"a": map[string]any{}}}, ErrQuery.Error()},
		"a body that is not JSON":       {Request{Endpoint: "open", Person: as("admin"), Body: func() {}}, "body could not be written"},
	} {
		out, refusal := w.calls.Answer(t.Context(), tc.req)
		assert.Nil(t, out, name)
		assert.Contains(t, refusal, tc.says, name)
	}
	assert.Empty(t, w.audit.rows, "no handler ran")

	w.calls.Apps = apps{err: errors.New("host=db: down")}
	_, refusal := w.calls.Answer(t.Context(), Request{Endpoint: "shop-api", Environment: "dev", Person: as("admin")})
	assert.Equal(t, errRead.Error(), refusal)

	for _, off := range []*Service{nil, {}} {
		_, refusal = off.Answer(t.Context(), Request{Endpoint: "open", Person: as("admin")})
		assert.Equal(t, ErrOff.Error(), refusal)
	}
}

// TestAnswer_TheOwnerOfTheApplication calls it too, where the endpoint admits
// them.
func TestAnswer_TheOwnerOfTheApplication(t *testing.T) {
	w := newWorld()
	owner := Person{UserID: "u_jane", Email: "jane@example.com", AuthType: "oidc", Roles: []string{"analyst"}}
	out := w.answer(t, Request{Endpoint: "shop-api", Environment: "dev", Path: "plain", Person: owner})
	assert.Equal(t, 201, out["status"])
	assert.Equal(t, "done", out["body"])
	headers, _ := out["headers"].(map[string]string)
	assert.Equal(t, "handler", headers["X-From"])
}

// TestAnswer_ABodyThatIsNotText is #3195: it is described, and its bytes come
// back only to a call that asks for them.
func TestAnswer_ABodyThatIsNotText(t *testing.T) {
	const logo = "\x89PNG\xff"
	w := newWorld()
	out := w.answer(t, Request{Endpoint: "orders", Path: "logo", Person: as("analyst")})
	sum := sha256.Sum256([]byte(logo))
	assert.Equal(t, 200, out["status"])
	assert.Equal(t, "image/png", out["content_type"])
	assert.Equal(t, len(logo), out["body_bytes"])
	assert.Equal(t, hex.EncodeToString(sum[:]), out["body_sha256"])
	assert.Contains(t, out["body_note"], "binary_body=true")
	assert.NotContains(t, out, "body_base64")
	assert.NotContains(t, out, "body")

	out = w.answer(t, Request{Endpoint: "orders", Path: "logo", Person: as("analyst"), BinaryBody: true})
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte(logo)), out["body_base64"])
	assert.NotContains(t, out, "body_note")

	// Text is answered the same with and without it.
	text := w.answer(t, Request{Endpoint: "orders", Path: "plain", Person: as("analyst")})
	asked := w.answer(t, Request{Endpoint: "orders", Path: "plain", Person: as("analyst"), BinaryBody: true})
	assert.Equal(t, text, asked)
	assert.Equal(t, "done", text["body"])
}

// TestBody is how an answer's body is handed back.
func TestBody(t *testing.T) {
	out := map[string]any{}
	body(out, []byte{0xff, 0xfe})
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte{0xff, 0xfe}), out["body_base64"])

	out = map[string]any{}
	long := "a" + strings.Repeat("é", MaxAnswer)
	body(out, []byte(long))
	assert.Equal(t, len(long), out["body_bytes"])
	assert.Equal(t, true, out["body_truncated"])
	assert.Equal(t, long[:MaxAnswer-1], out["body"], "cut between characters")
}

// TestEncode is each JSON form body admits.
func TestEncode(t *testing.T) {
	for name, tc := range map[string]struct {
		in        any
		content   string
		mediaType string
	}{
		"nothing":        {nil, "", ""},
		"an object":      {map[string]any{"a": float64(1)}, `{"a":1}`, mediaJSON},
		"a list":         {[]any{"a"}, `["a"]`, mediaJSON},
		"a number":       {float64(3), `3`, mediaJSON},
		"a boolean":      {false, `false`, mediaJSON},
		"text that is":   {`{"a":1}`, `{"a":1}`, mediaJSON},
		"text that isnt": {"a=1", "a=1", mediaText},
	} {
		content, mediaType, err := encode(tc.in)
		require.NoError(t, err, name)
		assert.Equal(t, tc.content, string(content), name)
		assert.Equal(t, tc.mediaType, mediaType, name)
	}
}

// TestDetached: the request ends with the tool call and reads none of its
// context's values, as one from the network reads none.
func TestDetached(t *testing.T) {
	type key struct{}
	parent, cancel := context.WithCancel(context.WithValue(t.Context(), key{}, "secret"))
	r, _, err := build(parent, Request{Endpoint: "open"})
	require.NoError(t, err)
	assert.Nil(t, r.Context().Value(key{}))
	cancel()
	assert.Error(t, r.Context().Err())
}

// TestProperties_DescribeEveryFieldSent: a field handler_call reads and its
// schema does not list is one no client can send.
func TestProperties_DescribeEveryFieldSent(t *testing.T) {
	raw, err := json.Marshal(Sent{Method: "POST", Query: map[string]any{"a": 1}, Body: "b", BinaryBody: true})
	require.NoError(t, err)
	var sent map[string]any
	require.NoError(t, json.Unmarshal(raw, &sent))
	props := Properties()
	assert.Len(t, props, len(sent))
	for name := range sent {
		prop, ok := props[name].(map[string]any)
		require.True(t, ok, name)
		assert.Contains(t, prop["description"], "handler_call", name)
	}
	body, _ := props["body"].(map[string]any)
	assert.NotContains(t, body, "type", "a body is any JSON value")
}
