package upstreamauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// TestPassthroughRequest: a token is forwarded; on a SelfDispatch connection a
// token-less call with a caller is marked to be served in process, and any
// other token-less call is refused (#2086).
func TestPassthroughRequest(t *testing.T) {
	fresh := func() *http.Request {
		return httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://u/x", http.NoBody)
	}
	caller := mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "script:s"})

	out, err := Config{ErrPrefix: "k"}.PassthroughRequest(mcpcontext.WithAuthToken(caller, "tok"), fresh(), "c")
	if err != nil || out.Header.Get(AuthorizationHeader) != "Bearer tok" {
		t.Fatalf("with a token: %v %v", out, err)
	}
	marked, err := Config{ErrPrefix: "k", SelfDispatch: true}.PassthroughRequest(caller, fresh(), "c")
	if _, ok := selfcall.From(marked.Context()); err != nil || !ok || marked.Header.Get(AuthorizationHeader) != "" {
		t.Fatalf("self dispatch: %v %v", marked, err)
	}
	if _, err := (Config{ErrPrefix: "k"}).PassthroughRequest(caller, fresh(), "c"); err == nil {
		t.Fatal("a token-less call on a connection to another upstream was not refused")
	}
}

func TestValidateIdentityPassthrough_SelfDispatch(t *testing.T) {
	if err := (Config{ErrPrefix: "k", AuthMode: AuthModeNone, SelfDispatch: true}).ValidateIdentityPassthrough(); err == nil ||
		err.Error() != "k: self_dispatch requires identity_passthrough" {
		t.Errorf("err = %v", err)
	}
	if err := (Config{ErrPrefix: "k", AuthMode: AuthModeNone, SelfDispatch: true, IdentityPassthrough: true}).ValidateIdentityPassthrough(); err != nil {
		t.Errorf("err = %v", err)
	}
}
