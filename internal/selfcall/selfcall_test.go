package selfcall

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

func TestWithFrom(t *testing.T) {
	if _, ok := From(context.Background()); ok {
		t.Error("an unmarked request carries no caller")
	}
	if _, ok := From(With(context.Background(), mcpcontext.Caller{})); ok {
		t.Error("a caller naming no user is no caller")
	}
	c, ok := From(With(context.Background(), mcpcontext.Caller{UserID: "script:s", Roles: []string{"admin"}}))
	if !ok || c.UserID != "script:s" || c.Roles[0] != "admin" {
		t.Errorf("From = %+v, %v", c, ok)
	}
}

func TestHandler(t *testing.T) {
	var h Handler
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("before Set: %d; want 503", rec.Code)
	}
	h.Set(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody))
	if rec.Code != http.StatusTeapot {
		t.Errorf("after Set: %d; want the installed handler's answer", rec.Code)
	}
}

func TestForCall(t *testing.T) {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	caller := mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "script:s"})
	if _, ok := ForCall(context.Background(), req); ok {
		t.Error("a call with no caller is not served in process")
	}
	if _, ok := ForCall(mcpcontext.WithAuthToken(caller, "tok"), req); ok {
		t.Error("a call carrying a token goes over the wire with it")
	}
	marked, ok := ForCall(caller, req)
	if c, ok2 := From(marked.Context()); !ok || !ok2 || c.UserID != "script:s" {
		t.Errorf("a token-less call with a caller is marked for it: %v %v %+v", ok, ok2, c)
	}
}

type tripper func(*http.Request)

func (t tripper) RoundTrip(r *http.Request) (*http.Response, error) {
	t(r)
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

// TestTransport: every request the platform-admin connection sends is marked
// as a tool call's, token or not, and names no caller unless ForCall named one
// (#2656).
func TestTransport(t *testing.T) {
	var byTool, named bool
	rt := Transport(tripper(func(r *http.Request) {
		byTool = ByTool(r.Context())
		_, named = From(r.Context())
	}))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	req.Header.Set("Authorization", "Bearer tok")
	res, err := rt.RoundTrip(req)
	if err == nil {
		_ = res.Body.Close()
	}
	if err != nil || !byTool || named {
		t.Errorf("RoundTrip err=%v byTool=%v named=%v; want marked as a tool call naming no one", err, byTool, named)
	}
	if ByTool(req.Context()) {
		t.Error("the caller's own request was changed")
	}
}

func TestByTool(t *testing.T) {
	if ByTool(context.Background()) {
		t.Error("a person's request is not a tool call's")
	}
	if !ByTool(With(context.Background(), mcpcontext.Caller{UserID: "script:s"})) {
		t.Error("a request served for a script's caller is a tool call's")
	}
	if _, ok := From(MarkTool(context.Background())); ok {
		t.Error("the tool marker names no caller")
	}
}

type installer struct{ h http.Handler }

func (i *installer) SetSelfHandler(h http.Handler) { i.h = h }

func TestInstall(t *testing.T) {
	takes, ignores := &installer{}, struct{}{}
	h := http.NotFoundHandler()
	Install([]any{ignores, takes}, h)
	if takes.h == nil {
		t.Error("the toolkit that serves a self connection was not given the handler")
	}
}

func TestPersonaError(t *testing.T) {
	err := &PersonaError{Surface: "admin API", Persona: "admin", Need: []string{"admin"}, Caller: "script:s", Has: []string{"analyst"}}
	want := `the admin API requires the persona "admin", which the roles [admin] reach; script:s presents [analyst]`
	if err.Error() != want {
		t.Errorf("Error() = %q", err.Error())
	}
}

func TestCallerToken(t *testing.T) {
	tok, err := callerToken(mcpcontext.WithAuthToken(context.Background(), "t1"), "kind", "c")
	if err != nil || tok != "t1" {
		t.Fatalf("with a token: %q, %v", tok, err)
	}
	_, err = callerToken(mcpcontext.WithSource(context.Background(), mcpcontext.SourceScript), "kind", "c")
	if err == nil || !strings.HasPrefix(err.Error(), `kind: connection "c" sends each call with the caller's own sign-in token`) ||
		!strings.Contains(err.Error(), "holds its own credentials") {
		t.Errorf("a script's run: %v", err)
	}
	_, err = callerToken(context.Background(), "kind", "c")
	if err == nil || err.Error() != "kind: identity passthrough requires an authenticated caller token, but none was present on the request" {
		t.Errorf("no caller: %v", err)
	}
}

// TestAsCaller: a token is forwarded; on a connection to the platform itself a
// call with a caller and no token is marked to be served in process, and any
// other call without a token is refused.
func TestAsCaller(t *testing.T) {
	fresh := func() *http.Request {
		return httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://u/x", http.NoBody)
	}
	caller := mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "script:s"})
	out, err := AsCaller(mcpcontext.WithAuthToken(caller, "tok"), fresh(), true, "k", "c")
	if err != nil || out.Header.Get("Authorization") != "Bearer tok" {
		t.Fatalf("with a token: %v %v", out, err)
	}
	marked, err := AsCaller(caller, fresh(), true, "k", "c")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := From(marked.Context()); !ok || marked.Header.Get("Authorization") != "" {
		t.Fatalf("the platform itself: %v", marked)
	}
	if _, err := AsCaller(caller, fresh(), false, "k", "c"); err == nil {
		t.Fatal("a call without a token to another upstream was not refused")
	}
}
