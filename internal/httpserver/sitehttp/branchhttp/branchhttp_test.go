package branchhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const base = "/api/v1/portal/sites/marketing-home"

type fake struct {
	err   error
	asked []any
}

func (f *fake) Start(_ context.Context, _ sitesvc.Actor, req sitebranch.StartRequest) (*sitebranch.Started, error) {
	f.asked = append(f.asked, req)
	if f.err != nil {
		return nil, f.err
	}
	st := &site.Site{Name: req.Name, Branch: &site.Branch{Original: "marketing-home", StartRelease: 82, Status: site.BranchOpen}}
	return &sitebranch.Started{Site: st, Release: 1, FoldersLeftOut: []string{}}, nil
}

func (f *fake) List(context.Context, sitesvc.Actor, string) ([]site.BranchSummary, error) {
	return []site.BranchSummary{}, f.err
}

func (f *fake) Check(context.Context, sitesvc.Actor, string) (*sitebranch.Check, error) {
	return &sitebranch.Check{Branch: "marketing-2026", Changes: []sitebranch.Change{}, Missing: []sitebranch.MissingPage{}}, f.err
}

func (f *fake) Copy(_ context.Context, _ sitesvc.Actor, req sitebranch.CopyRequest) (*sitebranch.Copied, error) {
	f.asked = append(f.asked, req)
	if f.err != nil {
		return nil, f.err
	}
	return &sitebranch.Copied{Branch: req.Branch, Original: "acme-www", OriginalRelease: 86, Release: 5, Copied: []string{"pricing.html"}, Removed: []string{}}, nil
}

func (f *fake) AddRedirects(_ context.Context, _ sitesvc.Actor, _ string, in []sitebranch.PageRedirect) (*sitesvc.Published, error) {
	f.asked = append(f.asked, in)
	return &sitesvc.Published{Env: site.EnvDev}, f.err
}

func (f *fake) LeaveGone(_ context.Context, _ sitesvc.Actor, _, page string, gone bool) error {
	f.asked = append(f.asked, LeftGoneBody{Page: page, LeftGone: gone})
	return f.err
}

func (f *fake) Release(_ context.Context, _ sitesvc.Actor, req sitebranch.ReleaseRequest) (*sitebranch.Released, error) {
	f.asked = append(f.asked, req)
	if f.err != nil {
		return nil, f.err
	}
	return &sitebranch.Released{Branch: req.Branch, BranchRelease: 18, Original: "marketing-home", Release: 87}, nil
}

func (f *fake) Close(_ context.Context, _ sitesvc.Actor, ref string) (*sitebranch.Closed, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &sitebranch.Closed{Branch: ref, Original: "marketing-home", Status: site.BranchClosed}, nil
}

// server is the routes over f, for a person whose persona may create sites
// when creates is set; each audited write is added to audited.
type server struct {
	mux      *http.ServeMux
	creates  bool
	signedIn bool
	silent   bool
	audited  []map[string]any
}

func serve(f *fake) *server {
	s := &server{mux: http.NewServeMux(), creates: true, signedIn: true}
	Register(s.mux, Deps{
		Branches: f,
		Who: func(w http.ResponseWriter, r *http.Request) (Caller, *http.Request, bool) {
			if !s.signedIn {
				w.WriteHeader(http.StatusUnauthorized)
			}
			c := Caller{Actor: sitesvc.Actor{Email: "pat@example.com"}, CanCreate: s.creates}
			if !s.silent {
				c.Record = func(_ context.Context, cmd string, params map[string]any, err error) {
					s.audited = append(s.audited, map[string]any{"command": cmd, "params": params, "ok": err == nil})
				}
			}
			return c, r, s.signedIn
		},
		Fail: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusTeapot) },
	})
	return s
}

func (s *server) do(method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, base+path, strings.NewReader(body)))
	return rec
}

func TestReads(t *testing.T) {
	s := serve(&fake{})
	rec := s.do(http.MethodGet, "/branches", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"branches":[]}`, rec.Body.String())
	rec = s.do(http.MethodGet, "/branch/check", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"missing_pages":[]`)
	assert.Empty(t, s.audited, "a read writes no audit row")
}

// Every write is audited as the manage_site call it stands for, naming both
// sites.
func TestWrites(t *testing.T) {
	f := &fake{}
	s := serve(f)
	rec := s.do(http.MethodPost, "/branches", `{"name":"marketing-2026","description":"d","from":"prod"}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	var made map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &made))
	assert.Equal(t, "marketing-2026", made["name"])
	assert.Equal(t, http.StatusOK, s.do(http.MethodPost, "/branch/copy", `{"paths":["pricing.html"],"replace":true}`).Code)
	assert.Equal(t, http.StatusOK, s.do(http.MethodPost, "/branch/redirects", `{"redirects":[{"page":"/team/","to":"/about/"}]}`).Code)
	assert.Equal(t, http.StatusNoContent, s.do(http.MethodPut, "/branch/left-gone", `{"page":"/x/","left_gone":true}`).Code)
	assert.Equal(t, http.StatusOK, s.do(http.MethodPost, "/branch/release", `{"release":18,"note":"n"}`).Code)
	assert.Equal(t, http.StatusOK, s.do(http.MethodPost, "/branch/close", "").Code)

	assert.Equal(t, []any{
		sitebranch.StartRequest{Original: "marketing-home", Name: "marketing-2026", Description: "d", From: "prod"},
		sitebranch.CopyRequest{Branch: "marketing-home", Paths: []string{"pricing.html"}, Replace: true},
		[]sitebranch.PageRedirect{{Page: "/team/", To: "/about/"}},
		LeftGoneBody{Page: "/x/", LeftGone: true},
		sitebranch.ReleaseRequest{Branch: "marketing-home", Release: 18, Note: "n"},
	}, f.asked)
	assert.Equal(t, []map[string]any{
		{"command": "create", "ok": true, "params": map[string]any{
			"name": "marketing-2026", "branch_of": "marketing-home", "from": "prod",
			"result": map[string]any{"site": "marketing-2026", "branch_of": "marketing-home", "start_release": 82},
		}},
		{"command": "branch_copy", "ok": true, "params": map[string]any{
			"site": "marketing-home", "paths": 1, "all_unchanged": false, "replace": true,
			"result": map[string]any{"site": "marketing-home", "branch_of": "acme-www", "original_release": 86, "release": 5, "copied": 1, "removed": 0},
		}},
		{"command": "publish", "ok": true, "params": map[string]any{"site": "marketing-home", "redirects": 1}},
		{"command": "update", "ok": true, "params": map[string]any{"site": "marketing-home", "page": "/x/", "left_gone": true}},
		{"command": "release_branch", "ok": true, "params": map[string]any{
			"site": "marketing-home", "release": 18,
			"result": map[string]any{"site": "marketing-home", "release": 18, "branch_of": "marketing-home", "original_release": 87},
		}},
		{"command": "close_branch", "ok": true, "params": map[string]any{
			"site": "marketing-home", "result": map[string]any{"site": "marketing-home", "branch_of": "marketing-home"},
		}},
	}, s.audited)
}

var all = []struct{ method, path, body string }{
	{http.MethodGet, "/branches", ""},
	{http.MethodPost, "/branches", `{}`},
	{http.MethodGet, "/branch/check", ""},
	{http.MethodPost, "/branch/copy", `{}`},
	{http.MethodPost, "/branch/redirects", `{}`},
	{http.MethodPut, "/branch/left-gone", `{}`},
	{http.MethodPost, "/branch/release", `{}`},
	{http.MethodPost, "/branch/close", ""},
}

func TestFailures(t *testing.T) {
	f := &fake{err: errors.New("down")}
	s := serve(f)
	for _, c := range all {
		assert.Equal(t, http.StatusTeapot, s.do(c.method, c.path, c.body).Code, c.path)
	}
	assert.Len(t, s.audited, 6)
	for _, row := range s.audited {
		assert.Equal(t, false, row["ok"], "a refused write is audited too")
	}

	// A refusal for want of access says whom to ask, as a 403.
	f.err = &sitesvc.RefusedError{Err: site.ErrNotAllowed, Msg: "Ask its owner, lee.chen@example.com."}
	rec := s.do(http.MethodPost, "/branch/release", `{}`)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "lee.chen@example.com")

	for _, c := range all {
		if c.body != "" {
			assert.Equal(t, http.StatusBadRequest, s.do(c.method, c.path, "{").Code, c.path)
		}
	}
	s.creates = false
	rec = s.do(http.MethodPost, "/branches", `{"name":"x"}`)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "does not include creating sites")
	s.signedIn = false
	for _, c := range all {
		assert.Equal(t, http.StatusUnauthorized, s.do(c.method, c.path, c.body).Code, c.path)
	}
}

func TestRegister_WithoutBranchesOrAudit(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, Deps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, base+"/branches", http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)

	s := serve(&fake{})
	s.silent = true
	assert.Equal(t, http.StatusOK, s.do(http.MethodPost, "/branch/close", "").Code)
}
