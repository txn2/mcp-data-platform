package comparehttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecompare"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

type fake struct {
	actor    sitesvc.Actor
	ref      string
	from, to int
	req      sitecompare.Request
	path     string
	err      error
}

func (f *fake) Compare(_ context.Context, actor sitesvc.Actor, ref string, from, to int) (*sitesvc.Comparison, error) {
	f.actor = actor
	f.ref, f.from, f.to = ref, from, to
	return &sitesvc.Comparison{Changed: []string{"index.html"}}, f.err
}

// pages is the fake's other Compare.
type pages struct{ *fake }

func (p pages) Compare(_ context.Context, actor sitesvc.Actor, req sitecompare.Request) (*sitecompare.Comparison, error) {
	p.actor, p.req = actor, req
	return &sitecompare.Comparison{Pages: []sitecompare.Page{}, RedirectsAdded: []site.Redirect{}, RedirectsRemoved: []site.Redirect{}}, p.err
}

func (p pages) Page(_ context.Context, actor sitesvc.Actor, from, to sitecompare.Side, path string) (*sitecompare.PageDiff, error) {
	p.actor, p.req, p.path = actor, sitecompare.Request{From: from, To: to}, path
	return &sitecompare.PageDiff{Path: path, Diff: "-a\n+b\n"}, p.err
}

func serve(t *testing.T, f *fake, signedIn bool, query string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, Deps{
		Files: f, Pages: pages{f},
		Who: func(w http.ResponseWriter, r *http.Request) (sitesvc.Actor, *http.Request, bool) {
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
			}
			return sitesvc.Actor{Email: "pat@example.com"}, r, signedIn
		},
		Fail: func(w http.ResponseWriter, _ *http.Request, err error) {
			httpjson.WriteError(w, http.StatusTeapot, err.Error())
		},
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/sites/harbor/compare"+query, http.NoBody))
	return rec
}

func TestFiles(t *testing.T) {
	f := &fake{}
	rec := serve(t, f, true, "?from=1&to=2")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "index.html")
	assert.Equal(t, fake{actor: sitesvc.Actor{Email: "pat@example.com"}, ref: "harbor", from: 1, to: 2}, *f)
	require.Equal(t, http.StatusOK, serve(t, f, true, "?to=3").Code)
	assert.Equal(t, fake{actor: sitesvc.Actor{Email: "pat@example.com"}, ref: "harbor", to: 3}, *f)
	for _, bad := range []string{"", "?to=x", "?to=1&from=x"} {
		assert.Equal(t, http.StatusBadRequest, serve(t, f, true, bad).Code, bad)
	}
}

// TestPages: the caller, both sides and what narrows the list reach the
// service, and its answer, page text, is kept by nobody.
func TestPages(t *testing.T) {
	f := &fake{}
	rec := serve(t, f, true, "-pages?from=harbor-footer/dev&to=12&change=added&change=removed&path_pattern=*.html&limit=50&offset=100")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "pat@example.com", f.actor.Email)
	assert.Equal(t, sitecompare.Request{
		From: sitecompare.Side{Site: "harbor-footer", Environment: "dev"}, To: sitecompare.Side{Site: "harbor", Release: 12},
		PathPattern: "*.html", Changes: []string{"added", "removed"}, Limit: 50, Offset: 100,
	}, f.req)
	assert.Contains(t, rec.Body.String(), `"pages":[]`)
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	for _, bad := range []string{"-pages?limit=x", "-pages?offset=x"} {
		assert.Equal(t, http.StatusBadRequest, serve(t, f, true, bad).Code, bad)
	}
}

func TestPage(t *testing.T) {
	f := &fake{}
	rec := serve(t, f, true, "-pages/diff?from=1&to=dev&path=about/index.html")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "about/index.html", f.path)
	assert.Equal(t, sitecompare.Side{Site: "harbor", Environment: "dev"}, f.req.To)
	assert.Contains(t, rec.Body.String(), `-a\n+b\n`)
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
}

func TestRefusals(t *testing.T) {
	for _, q := range []string{"?to=1", "-pages", "-pages/diff?path=a"} {
		assert.Equal(t, http.StatusUnauthorized, serve(t, &fake{}, false, q).Code, q)
		assert.Equal(t, http.StatusTeapot, serve(t, &fake{err: site.ErrNotAllowed}, true, q).Code, q)
	}
	for _, q := range []string{"-pages?from=no!", "-pages?to=no!", "-pages/diff?from=no!&path=a", "-pages/diff?to=no!&path=a"} {
		assert.Equal(t, http.StatusTeapot, serve(t, &fake{}, true, q).Code, q)
	}
}
