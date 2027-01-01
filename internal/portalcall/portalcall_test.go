package portalcall

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

func answering(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func signedIn(t *testing.T) context.Context {
	t.Helper()
	return mcpcontext.WithCaller(t.Context(), mcpcontext.Caller{UserID: "u1", Email: "priya@example.com"})
}

// TestARequestIsTheCallers: the route is asked as the caller of the tool, with
// the version the change began from, and its answer is read.
func TestARequestIsTheCallers(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, _ := selfcall.From(r.Context())
		assert.Equal(t, "priya@example.com", who.Email)
		v, sent := basedon.Version(r.Context())
		assert.True(t, sent)
		assert.Equal(t, "7", v)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		body, _ := io.ReadAll(r.Body)
		assert.JSONEq(t, `{"title":"Launch"}`, string(body))
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"p1"}`)
	})
	var out struct{ ID string }
	call := Call{Method: http.MethodPost, Path: "/api/v1/portal/projects", Body: map[string]string{"title": "Launch"}, Version: "7"}
	require.NoError(t, Client{Handler: h}.Do(signedIn(t), call, &out))
	assert.Equal(t, "p1", out.ID)
	require.NoError(t, Client{Handler: answering(http.StatusOK, "")}.Do(signedIn(t), Call{Method: http.MethodGet, Path: "/x"}, nil))
}

// TestARefusalIsTheRoutes: its own words and status, and nobody is asked for
// without a caller.
func TestARefusalIsTheRoutes(t *testing.T) {
	refused := func(h http.Handler) *RefusedError {
		t.Helper()
		var r *RefusedError
		require.ErrorAs(t, Client{Handler: h}.Do(signedIn(t), Call{Method: http.MethodGet, Path: "/x"}, nil), &r)
		return r
	}
	got := refused(answering(http.StatusForbidden, `{"title":"Forbidden","detail":"only a Lead may"}`))
	assert.Equal(t, RefusedError{Status: http.StatusForbidden, Msg: "only a Lead may"}, *got)
	assert.Equal(t, "only a Lead may", got.Error())
	assert.Equal(t, "Gone", refused(answering(http.StatusGone, `{"title":"Gone"}`)).Msg)
	long := refused(answering(http.StatusBadGateway, " "+strings.Repeat("é", 400)))
	assert.LessOrEqual(t, len(long.Msg), maxQuote+3)
	assert.True(t, strings.HasSuffix(long.Msg, "é..."))
	assert.Equal(t, "the portal refused to post: no (HTTP 403)", Refusal("post", http.StatusForbidden, []byte("no")))

	never := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("asked with no caller") })
	var r *RefusedError
	require.ErrorAs(t, Client{Handler: never}.Do(t.Context(), Call{Method: http.MethodGet, Path: "/x"}, nil), &r)
	assert.Equal(t, http.StatusUnauthorized, r.Status)
}

// TestWhatCannotBeAskedOrRead: a request that cannot be made and an answer
// that is no JSON are failures, never a refusal.
func TestWhatCannotBeAskedOrRead(t *testing.T) {
	var r *RefusedError
	c := Client{Handler: answering(http.StatusOK, "<html>")}
	for name, call := range map[string]Call{
		"a body that is no JSON": {Method: http.MethodPost, Path: "/x", Body: make(chan int)},
		"no method there is":     {Method: "a b", Path: "/x"},
		"an answer of HTML":      {Method: http.MethodGet, Path: "/x"},
	} {
		var out map[string]any
		err := c.Do(signedIn(t), call, &out)
		require.Error(t, err, name)
		assert.False(t, errors.As(err, &r), name)
	}
}

// A route of Resources answers its reason as error, and is quoted like the rest.
func TestReasonOfEachRoute(t *testing.T) {
	for answer, want := range map[string]string{
		`{"detail":"no such chat","title":"Not Found"}`: "no such chat",
		`{"title":"Not Found"}`:                         "Not Found",
		`{"error":"the file is too large"}`:             "the file is too large",
		`{}`:                                            "{}",
		" plain ":                                       "plain",
	} {
		if got := Reason([]byte(answer)); got != want {
			t.Errorf("Reason(%s) = %q, want %q", answer, got, want)
		}
	}
}
