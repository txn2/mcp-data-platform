//go:build integration

package sitehttp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/branchhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/mounthttp"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitemounts"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// libraryObjects is the fixture's object storage as the library writes to it.
type libraryObjects struct{ *memObjects }

func (o libraryObjects) PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, contentType string) (int64, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return 0, err
	}
	return int64(len(data)), o.PutObject(ctx, bucket, key, data, contentType)
}

func (o libraryObjects) Walk(_ context.Context, _, prefix string, fn func(s3adapter.WalkedObject) error) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for key, body := range o.put {
		if strings.HasPrefix(key, prefix) {
			if err := fn(s3adapter.WalkedObject{Key: key, Size: int64(len(body))}); err != nil {
				return err
			}
		}
	}
	return nil
}

// file puts a file into a library, and answers its id.
func (p *pages) file(scope resource.Scope, scopeID, folder, name, body string) string {
	p.t.Helper()
	id := "res_" + uuid.NewString()
	key := "resources/" + id + "/" + name
	require.NoError(p.t, p.objects.PutObject(p.t.Context(), "resources", key, []byte(body), "text/plain"))
	require.NoError(p.t, resource.NewPostgresStore(p.db).Insert(p.t.Context(), resource.Resource{
		ID: id, Scope: scope, ScopeID: scopeID, Path: folder, Filename: name, DisplayName: name, Description: name, MIMEType: "text/plain", SizeBytes: int64(len(body)),
		S3Key: key, URI: resource.URIInLibrary(resource.DefaultURIScheme, scope, scopeID, folder+"/"+name), Tags: []string{}, UploaderEmail: userAdmin.Email,
	}))
	return id
}

// based sends a change that began from a version.
func (p *pages) based(u *portal.User, version, target, body string) *httptest.ResponseRecorder {
	p.t.Helper()
	r := httptest.NewRequestWithContext(portal.ContextWithUser(p.t.Context(), u), http.MethodPost, target, strings.NewReader(body))
	r.Header.Set(basedon.Header, `"`+version+`"`)
	w := httptest.NewRecorder()
	basedon.Guard("/api/v1/portal/", p.mux).ServeHTTP(w, r)
	return w
}

func TestFoldersPage_RealDB(t *testing.T) {
	p := newPages(t)
	p.change("First", map[string]string{"index.html": `<img src="/photos/a.jpg">`})
	p.file(resource.ScopeGlobal, "", "stores/photos", "a.jpg", "a")
	p.file(resource.ScopeGlobal, "", "stores/photos", "b.jpg", "b")
	p.file(resource.ScopeGlobal, "", "stores/other", "c.jpg", "c")
	p.file(resource.ScopeUser, "sub-of-somebody", "private", "salary.csv", "x")
	folders := shop + "/folders"
	list := decodeBody[sitemounts.List](t, p.ok(userOwner, http.MethodGet, folders, nil))
	assert.Empty(t, list.Items)
	assert.Equal(t, 20, list.Most)

	added := decodeBody[mounthttp.Changed](t, p.ok(userOwner, http.MethodPost, folders+"/add", sitemounts.Change{Prefix: "/photos/", Scope: "global", Folder: "stores/photos"}))
	require.Len(t, added.Items, 1)
	assert.Equal(t, sitemounts.Seen{State: sitemounts.StateOpen, Files: 2, Examples: []string{"a.jpg", "b.jpg"}}, added.Items[0].Seen)
	require.NotNil(t, added.Undo)
	assert.Contains(t, p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, folders+"/add", sitemounts.Change{Prefix: "/photos/", Scope: "global", Folder: "stores/other"}), "already has a folder at /photos/")
	assert.NotContains(t, p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, folders+"/add", sitemounts.Change{Prefix: "/x/", Scope: "user", ScopeID: "sub-of-somebody", Folder: "private"}), "salary")

	// Nobody but the people who manage the site reads or changes them.
	for _, path := range []string{"/add", "/change", "/remove"} {
		p.refused(userViewer, http.StatusForbidden, http.MethodPost, folders+path, map[string]any{"prefix": "/photos/"})
		p.refused(userStranger, http.StatusNotFound, http.MethodPost, folders+path, map[string]any{"prefix": "/photos/"})
	}
	p.refused(userViewer, http.StatusForbidden, http.MethodGet, folders, nil)

	// Two people at once: the second is told who was first.
	changed := decodeBody[mounthttp.Changed](t, p.ok(userManager, http.MethodPost, folders+"/change", sitemounts.Change{Prefix: "/photos/", Scope: "global", Folder: "stores/other"}))
	assert.Equal(t, 1, changed.Items[0].Files)
	stale := p.based(userOwner, added.Version, folders+"/remove", `{"prefix":"/photos/"}`)
	require.Equal(t, http.StatusConflict, stale.Code, stale.Body)
	assert.Equal(t, userManager.Email, decodeBody[basedon.Conflict](t, stale).ChangedBy)

	// An environment's own folder comes back with the site's.
	p.ok(userOwner, http.MethodPut, shop+"/environments/stage", map[string]any{"media": []map[string]any{{"prefix": "/photos/", "scope": "global", "folder": "stores/photos"}}})
	assert.Len(t, decodeBody[sitemounts.List](t, p.ok(userOwner, http.MethodGet, folders, nil)).Items[0].Own, 1)
	removed := decodeBody[mounthttp.Changed](t, p.ok(userOwner, http.MethodPost, folders+"/remove", map[string]any{"prefix": "/photos/"}))
	assert.Empty(t, removed.Items)
	p.ok(userOwner, http.MethodPost, "/api/v1/portal/undo/"+removed.Undo.ID, nil)
	back := decodeBody[sitemounts.List](t, p.ok(userOwner, http.MethodGet, folders, nil))
	require.Len(t, back.Items, 1)
	assert.Equal(t, "stores/other", back.Items[0].Folder)
	require.Len(t, back.Items[0].Own, 1)
	assert.Equal(t, "stage", back.Items[0].Own[0].Environment)

	// A folder of their own library comes back too, and removing one that is
	// gone, from an older list, says who was first.
	p.file(resource.ScopeUser, userOwner.UserID, "own", "a.txt", "a")
	own := decodeBody[mounthttp.Changed](t, p.ok(userOwner, http.MethodPost, folders+"/add", sitemounts.Change{Prefix: "/own/", Scope: "user", ScopeID: userOwner.UserID, Folder: "own"}))
	removed = decodeBody[mounthttp.Changed](t, p.ok(userOwner, http.MethodPost, folders+"/remove", map[string]any{"prefix": "/own/"}))
	assert.Equal(t, http.StatusConflict, p.based(userOwner, own.Version, folders+"/remove", `{"prefix":"/own/"}`).Code)
	p.ok(userOwner, http.MethodPost, "/api/v1/portal/undo/"+removed.Undo.ID, nil)
	assert.Len(t, decodeBody[sitemounts.List](t, p.ok(userOwner, http.MethodGet, folders, nil)).Items, 2)
	p.ok(userOwner, http.MethodPost, folders+"/remove", map[string]any{"prefix": "/own/"})

	// A folder that is gone, and one in a library the reader cannot open.
	_, err := p.db.ExecContext(t.Context(), `DELETE FROM resources WHERE path = 'stores/other'`)
	require.NoError(t, err)
	_, err = p.db.ExecContext(t.Context(), `DELETE FROM resource_folders WHERE path = 'stores/other'`)
	require.NoError(t, err)
	_, err = p.db.ExecContext(t.Context(), `INSERT INTO site_media (site_id, prefix, scope, scope_id, folder, created_by) SELECT id, '/private/', 'user', 'sub-of-somebody', 'private', 'x@example.com' FROM sites WHERE name = 'shop'`)
	require.NoError(t, err)
	got := decodeBody[sitemounts.List](t, p.ok(userOwner, http.MethodGet, folders, nil))
	states := map[string]sitemounts.Seen{}
	for _, f := range got.Items {
		states[f.Prefix] = f.Seen
	}
	assert.Equal(t, map[string]sitemounts.Seen{"/photos/": {State: sitemounts.StateGone}, "/private/": {State: sitemounts.StateClosed}}, states)
}

func TestPagesOfFolders_RealDB(t *testing.T) {
	p := newPages(t)
	p.change("Templates", map[string]string{
		"index.html": "<p>Home</p>",
		"post.html":  "---\npages: site.data.news\npermalink: /news/{{ page.slug }}/\n---\n<h1>{{ page.title }}</h1>",
	})
	p.file(resource.ScopeGlobal, "", "content/news", "winter.json", `{"title":"Winter"}`)
	bad := p.file(resource.ScopeGlobal, "", "content/news", "broken.json", `{"title":`)
	p.ok(userOwner, http.MethodPost, shop+"/folders/add", sitemounts.Change{Prefix: "/content/", Scope: "global", Folder: "content", Content: true})
	list := decodeBody[sitemounts.List](t, p.ok(userOwner, http.MethodGet, shop+"/folders", nil))
	var dev *sitemounts.Made
	for i := range list.Pages {
		if list.Pages[i].Environment == site.EnvDev {
			dev = &list.Pages[i]
		}
	}
	require.NotNil(t, dev)
	assert.Nil(t, dev.MadeAt, "not made yet")
	assert.True(t, dev.Updating)
	raw := `[{"record":"news/broken.json","line":1,"message":"the text ends early","since":"2026-12-23T10:00:00Z"}]`
	_, err := p.db.ExecContext(t.Context(), `UPDATE site_environments SET content_failures = $1 WHERE name = 'dev'`, raw)
	require.NoError(t, err)
	list = decodeBody[sitemounts.List](t, p.ok(userOwner, http.MethodGet, shop+"/folders", nil))
	for _, m := range list.Pages {
		if m.Environment == site.EnvDev {
			require.Len(t, m.Failures, 1)
			assert.Equal(t, bad, m.Failures[0].Resource)
			assert.NotNil(t, m.Failures[0].Since)
		}
	}
}

func TestBranchPages_RealDB(t *testing.T) {
	p := newPages(t)
	p.change("First", map[string]string{"index.html": "<p>Home</p>", "prices.html": "<p>Prices</p>", "jobs.html": "<p>Jobs</p>"})
	plan := decodeBody[sitebranch.StartPlan](t, p.ok(userOwner, http.MethodGet, shop+"/branches/plan?from=dev", nil))
	assert.Equal(t, 1, plan.Release)
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodGet, shop+"/branches/plan?from=prod", nil)
	p.ok(userOwner, http.MethodPost, shop+"/branches", map[string]any{"name": "shop-new", "description": "Winter colors", "from": "dev"})

	page := func(q string) branchhttp.Page {
		return decodeBody[branchhttp.Page](t, p.ok(userOwner, http.MethodGet, shop+"/branches/list"+q, nil))
	}
	require.Len(t, page("").Items, 1)
	assert.Nil(t, page("").Items[0].ReleasedAt)
	assert.Empty(t, page("?f.state=ended").Items)
	assert.Len(t, page("?q=winter&f.state=open&sort=owner").Items, 1)
	p.refused(userOwner, http.StatusBadRequest, http.MethodGet, shop+"/branches/list?sort=size", nil)
	p.refused(userViewer, http.StatusForbidden, http.MethodGet, shop+"/branches/list", nil)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/branches/list", nil)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/branches/plan", nil)

	branch := base + "/shop-new"
	p.ok(userOwner, http.MethodPost, branch+"/files/move", map[string]any{"from": "prices.html", "to": "costs/prices.html", "base": 1})
	p.ok(userOwner, http.MethodPost, branch+"/files/remove", map[string]any{"path": "jobs.html", "base": 2})
	assert.NotNil(t, page("").Items[0].ReleasedAt)
	choose := branch + "/branch/redirects/chosen"
	p.refused(userManager, http.StatusNotFound, http.MethodPut, choose, map[string]any{"redirects": []map[string]string{{"page": "/jobs.html", "to": "/"}}})
	p.status(http.StatusNoContent, userOwner, http.MethodPut, branch+"/branch/left-gone", map[string]any{"page": "/jobs.html", "left_gone": true})
	p.ok(userOwner, http.MethodPut, choose, map[string]any{"redirects": []map[string]string{{"page": "/prices.html", "to": "/costs/prices"}, {"page": "/jobs.html", "to": "/"}}})
	check := decodeBody[sitebranch.Check](t, p.ok(userOwner, http.MethodGet, branch+"/branch/check", nil))
	assert.Equal(t, 3, check.BranchRelease)
	assert.True(t, check.CanRelease)
	require.Len(t, check.Missing, 2)
	assert.Equal(t, "/", check.Missing[0].Chosen)
	assert.False(t, check.Missing[0].LeftGone, "a page that leads somewhere is not left without a redirect")
	assert.Equal(t, "/costs/prices", check.Missing[1].Similar)

	p.change("Holidays", map[string]string{"holidays.html": "<p>Closed</p>"})
	done := decodeBody[sitebranch.Released](t, p.ok(userOwner, http.MethodPost, branch+"/branch/release", map[string]any{"note": "New look"}))
	assert.Equal(t, 4, done.BranchRelease)
	assert.Contains(t, p.text("_redirects"), "/costs/prices")
}
