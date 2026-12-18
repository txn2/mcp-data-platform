package pathcheckhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

type fake struct {
	actor    sitesvc.Actor
	ref, env string
	lines    []string
	err      error
}

func (f *fake) Check(_ context.Context, actor sitesvc.Actor, ref, env string, lines []string) (*sitepaths.Check, error) {
	f.actor, f.ref, f.env, f.lines = actor, ref, env, lines
	if f.err != nil {
		return nil, f.err
	}
	return &sitepaths.Check{Environment: env, Checked: len(lines), Counts: map[string]int{sitepaths.Page: len(lines)}, NotPages: []sitepaths.Answer{}}, nil
}

func serve(t *testing.T, f *fake, signedIn bool, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, Deps{
		Checker: f,
		Who: func(w http.ResponseWriter, r *http.Request) (sitesvc.Actor, *http.Request, bool) {
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
			}
			return sitesvc.Actor{Email: "pat@example.com"}, r, signedIn
		},
		Fail: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusTeapot) },
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/sites/acme-docs/environments/prod/check-paths", strings.NewReader(body)))
	return rec
}

// TestCheck: the paths reach the service as the caller, for the site and
// environment the route names, and its answer is the body.
func TestCheck(t *testing.T) {
	f := &fake{}
	rec := serve(t, f, true, `{"paths":["/","/about/"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "pat@example.com", f.actor.Email)
	assert.Equal(t, "acme-docs", f.ref)
	assert.Equal(t, "prod", f.env)
	assert.Equal(t, []string{"/", "/about/"}, f.lines)
	var out sitepaths.Check
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	assert.Equal(t, 2, out.Checked)
	assert.Equal(t, "[]", strings.TrimSpace(string(mustRaw(t, rec.Body.Bytes(), "not_pages"))), "an empty list is [] never null")
}

func mustRaw(t *testing.T, body []byte, key string) json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &m))
	return m[key]
}

// TestCheck_Refusals: a body that is no JSON, a caller who is not signed in,
// and the service's refusal.
func TestCheck_Refusals(t *testing.T) {
	assert.Equal(t, http.StatusBadRequest, serve(t, &fake{}, true, `not json`).Code)
	assert.Equal(t, http.StatusUnauthorized, serve(t, &fake{}, false, `{"paths":["/"]}`).Code)
	assert.Equal(t, http.StatusTeapot, serve(t, &fake{err: site.ErrNotFound}, true, `{"paths":["/"]}`).Code)
}
