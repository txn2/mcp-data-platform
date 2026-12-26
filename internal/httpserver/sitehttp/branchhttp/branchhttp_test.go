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

	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

const base = "/api/v1/portal/sites/marketing-home"

type fake struct {
	err      error
	asked    []any
	branches []site.BranchSummary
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
	return append([]site.BranchSummary{}, f.branches...), f.err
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

func (f *fake) PlanStart(_ context.Context, _ sitesvc.Actor, _, from string) (*sitebranch.StartPlan, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &sitebranch.StartPlan{From: from, Release: 18, LeftOut: []sitebranch.LeftOutFolder{{Prefix: "/photos/", AddedBy: "alex@example.com"}}}, nil
}

func (f *fake) Choose(_ context.Context, _ sitesvc.Actor, _ string, in []sitebranch.PageRedirect) ([]sitebranch.PageRedirect, error) {
	f.asked = append(f.asked, in)
	return in, f.err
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

func (f *fake) PlanCopy(_ context.Context, _ sitesvc.Actor, ref string) (*sitebranch.CopyPlan, error) {
	f.asked = append(f.asked, ref)
	return &sitebranch.CopyPlan{From: []sitebranch.CopySource{{Environment: "prod", Release: 12, Files: 148}}}, f.err
}

func (f *fake) CopySite(_ context.Context, _ sitesvc.Actor, req sitebranch.SiteCopyRequest) (*sitebranch.SiteCopied, error) {
	f.asked = append(f.asked, req)
	if f.err != nil {
		return nil, f.err
	}
	return &sitebranch.SiteCopied{
		Site: &site.Site{Name: req.Name}, Release: 1, CopiedFrom: sitebranch.CopiedFrom{Site: req.Original, Environment: "prod", Release: 12},
		NotCopied: []sitebranch.LeftOut{{What: sitebranch.LeftDomains, Names: []string{"fair.example.com"}}, {What: sitebranch.LeftApplications, Names: []string{"tickets (prod)"}}},
	}, nil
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
		Names: func(context.Context, []string) (map[string]string, error) {
			return map[string]string{"pat@example.com": "Pat Moss"}, nil
		},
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

// A copy of a site (#3256) is audited as the create it is, and names the
// applications the original has only to someone who may open them.
func TestCopies(t *testing.T) {
	f := &fake{}
	s := serve(f)
	rec := s.do(http.MethodGet, "/copies/plan", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"from":[{"environment":"prod","release":12,"files":148}],"folders":{"content":0,"media":0,"own":0}}`, rec.Body.String())
	assert.Empty(t, s.audited)

	const body = `{"name":"spring-fair","description":"d","from":"prod"}`
	rec = s.do(http.MethodPost, "/copies", body)
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Contains(t, rec.Body.String(), "fair.example.com")
	assert.NotContains(t, rec.Body.String(), "tickets")
	assert.Equal(t, sitebranch.SiteCopyRequest{Original: "marketing-home", Name: "spring-fair", Description: "d", From: "prod"}, f.asked[1])
	assert.Equal(t, []map[string]any{{"command": "create", "ok": true, "params": map[string]any{
		"name": "spring-fair", "copy_of": "marketing-home", "from": "prod",
		"result": map[string]any{"site": "spring-fair", "copy_of": "marketing-home", "start_release": 12},
	}}}, s.audited)

	rec = httptest.NewRecorder()
	r := httptest.NewRequestWithContext(portalperm.WithAccess(context.Background(), persona.FullPortalAccess()), http.MethodPost, base+"/copies", strings.NewReader(body))
	s.mux.ServeHTTP(rec, r)
	assert.Contains(t, rec.Body.String(), "tickets (prod)")
}

var all = []struct{ method, path, body string }{
	{http.MethodGet, "/branches", ""},
	{http.MethodPost, "/branches", `{}`},
	{http.MethodGet, "/copies/plan", ""},
	{http.MethodPost, "/copies", `{}`},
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
	assert.Len(t, s.audited, 7)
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
	for _, path := range []string{"/branches", "/copies"} {
		rec = s.do(http.MethodPost, path, `{"name":"x"}`)
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.Contains(t, rec.Body.String(), "does not include creating sites")
	}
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

// The page of branches, the plan of a new one, and the choice of where missing
// pages lead (#3393).
func TestPageRoutes(t *testing.T) {
	f := &fake{branches: []site.BranchSummary{
		{Name: "winter", OwnerEmail: "pat@example.com", Status: site.BranchOpen},
		{Name: "map", OwnerEmail: "new@example.com", Status: site.BranchClosed},
	}}
	s := serve(f)
	rec := s.do(http.MethodGet, "/branches/list?q=moss", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var page struct {
		Items []struct{ Name string } `json:"items"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 1, "found by the name of its owner")
	assert.Equal(t, "winter", page.Items[0].Name)
	rec = s.do(http.MethodGet, "/branches/list?sort=owner", "")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 2)
	assert.Equal(t, "map", page.Items[0].Name, "somebody with no name goes by the address")
	assert.Equal(t, http.StatusBadRequest, s.do(http.MethodGet, "/branches/list?sort=size", "").Code)

	rec = s.do(http.MethodGet, "/branches/plan?from=dev", "")
	assert.JSONEq(t, `{"from":"dev","release":18,"left_out":[{"prefix":"/photos/","added_by":"alex@example.com"}]}`, rec.Body.String())
	assert.Empty(t, s.audited)

	const chosen = `{"redirects":[{"page":"/team/","to":"/about/"}]}`
	rec = s.do(http.MethodPut, "/branch/redirects/chosen", chosen)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, chosen, rec.Body.String())
	assert.Equal(t, http.StatusBadRequest, s.do(http.MethodPut, "/branch/redirects/chosen", "{").Code)
	require.Len(t, s.audited, 1)
	assert.Equal(t, true, s.audited[0]["ok"])

	routes := [][3]string{{http.MethodGet, "/branches/list", ""}, {http.MethodGet, "/branches/plan", ""}, {http.MethodPut, "/branch/redirects/chosen", chosen}}
	f.err = errors.New("down")
	for _, r := range routes {
		assert.Equal(t, http.StatusTeapot, s.do(r[0], r[1], r[2]).Code, r[1])
	}
	s.signedIn = false
	for _, r := range routes {
		assert.Equal(t, http.StatusUnauthorized, s.do(r[0], r[1], r[2]).Code, r[1])
	}
}
