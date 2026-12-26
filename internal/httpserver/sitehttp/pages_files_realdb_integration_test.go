//go:build integration

package sitehttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/filehttp"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitefiles"
	"github.com/txn2/mcp-data-platform/internal/site/siteupload"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func (p *pages) dev() int {
	p.t.Helper()
	st, err := p.rt.Service.Find(p.t.Context(), "shop")
	require.NoError(p.t, err)
	return st.Environment(site.EnvDev).Release
}

func (p *pages) status(want int, u *portal.User, method, target string, body any) *httptest.ResponseRecorder {
	p.t.Helper()
	w := p.do(u, method, target, body)
	require.Equal(p.t, want, w.Code, "%s %s: %s", method, target, w.Body)
	return w
}

// uploads are the objects held for uploads.
func (p *pages) uploads() []string {
	p.objects.mu.Lock()
	defer p.objects.mu.Unlock()
	out := []string{}
	for key := range p.objects.put {
		if strings.Contains(key, "/uploads/") {
			out = append(out, key)
		}
	}
	return out
}

func (p *pages) text(path string) string {
	p.t.Helper()
	return p.ok(userOwner, http.MethodGet, shop+"/file/content?path="+path, nil).Body.String()
}

func TestFilePages_RealDB(t *testing.T) {
	p := newPages(t)
	first := p.change("First", map[string]string{
		"index.html":         "<link rel=stylesheet href=/css/site.css><a href=\"/news/holidays\">Holidays</a><p>Open until 20:00</p>",
		"about.html":         "<a href=\"news/holidays.html\">Holidays</a><img src=\"img/logo.svg\">",
		"news/holidays.html": "<img src=\"/img/logo.svg\"><p>Closed</p>",
		"news/sale.html":     "<p>Sale until 20:00</p>",
		"img/logo.svg":       "<svg/>",
		"css/site.css":       "body{background:url(../img/logo.svg)}",
	})
	second := p.change("Longer", map[string]string{"news/sale.html": "<p>Sale until 21:00</p>"})

	folder := decodeBody[sitefiles.Folder](t, p.ok(userOwner, http.MethodGet, shop+"/files/folder", nil))
	assert.True(t, folder.CanChange)
	assert.Equal(t, second, folder.Release)
	require.Len(t, folder.Folders, 3)
	assert.Equal(t, sitefiles.Sub{Name: "news", Path: "news/", Files: 2}, folder.Folders[2])
	news := decodeBody[sitefiles.Folder](t, p.ok(userOwner, http.MethodGet, shop+"/files/folder?path=news/&sort=-changed", nil))
	require.Len(t, news.Items, 2)
	assert.Equal(t, "sale.html", news.Items[0].Name)
	assert.Equal(t, second, news.Items[0].ChangedIn)
	assert.Equal(t, first, news.Items[1].ChangedIn)
	assert.Equal(t, userOwner.Email, news.Items[0].ChangedBy)

	found := decodeBody[sitefiles.Found](t, p.ok(userOwner, http.MethodGet, shop+"/files/search?q=20:00", nil))
	assert.Equal(t, 1, found.LinesTotal)
	assert.Equal(t, "index.html", found.Lines[0].Path)
	assert.Equal(t, 1, decodeBody[sitefiles.Found](t, p.ok(userOwner, http.MethodGet, shop+"/files/search?q=sale", nil)).NamesTotal)

	uses := decodeBody[sitefiles.Uses](t, p.ok(userOwner, http.MethodGet, shop+"/files/uses?path=img/logo.svg", nil))
	assert.Equal(t, 3, uses.Total, "two pages show it, and one through its style")
	assert.Equal(t, 3, decodeBody[sitefiles.Uses](t, p.ok(userOwner, http.MethodGet, shop+"/files/uses?path=img/", nil)).Total)

	// Somebody who can open prod only, and somebody who knows nothing of the
	// site, read and change nothing.
	for _, path := range []string{"/files/folder", "/files/search?q=sale", "/files/uses?path=img/logo.svg", "/jobs/results"} {
		p.refused(userViewer, http.StatusForbidden, http.MethodGet, shop+path, nil)
		p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+path, nil)
	}
	for _, path := range []string{"/files/move", "/files/remove"} {
		p.refused(userViewer, http.StatusForbidden, http.MethodPost, shop+path, map[string]any{"base": second, "path": "about.html", "from": "about.html", "to": "b.html"})
	}
	for _, path := range []string{"/files/preview", "/uploads/compare", "/uploads/publish", "/forms/replace"} {
		p.refused(userViewer, http.StatusForbidden, http.MethodPost, shop+path, map[string]any{})
		p.refused(userStranger, http.StatusNotFound, http.MethodPost, shop+path, map[string]any{})
	}

	// A move changes the links and keeps the old address.
	move := map[string]any{"from": "news/holidays.html", "to": "news/christmas.html", "base": second, "redirect": true, "dry_run": true}
	dry := decodeBody[filehttp.Moved](t, p.ok(userOwner, http.MethodPost, shop+"/files/move", move))
	assert.Equal(t, 2, dry.Links)
	assert.Equal(t, second, p.dev(), "nothing is saved")
	delete(move, "dry_run")
	moved := decodeBody[filehttp.Moved](t, p.ok(userOwner, http.MethodPost, shop+"/files/move", move))
	assert.Equal(t, second+1, moved.Release)
	require.NotNil(t, moved.Undo)
	assert.Contains(t, p.text("index.html"), "/news/christmas")
	assert.Contains(t, p.text("about.html"), "news/christmas.html")
	require.NotEmpty(t, moved.Redirects)

	stale := p.do(userManager, http.MethodPost, shop+"/files/move", move)
	require.Equal(t, http.StatusConflict, stale.Code, stale.Body.String())
	conflict := decodeBody[basedon.Conflict](t, stale)
	assert.Equal(t, userOwner.Email, conflict.ChangedBy)
	assert.NotNil(t, conflict.ChangedAt)
	saved := p.do(userManager, http.MethodPut, shop+"/file", map[string]any{"path": "about.html", "content": "x", "base": first})
	require.Equal(t, http.StatusConflict, saved.Code)
	assert.Equal(t, userOwner.Email, decodeBody[basedon.Conflict](t, saved).ChangedBy)

	p.ok(userOwner, http.MethodPost, "/api/v1/portal/undo/"+moved.Undo.ID, nil)
	assert.Contains(t, p.text("index.html"), "/news/holidays")

	gone := decodeBody[filehttp.Changed](t, p.ok(userOwner, http.MethodPost, shop+"/files/remove", map[string]any{"path": "news/", "base": p.dev()}))
	assert.Equal(t, 2, gone.Files)
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodGet, shop+"/file/content?path=news/sale.html", nil)

	at := p.dev()
	preview := decodeBody[sitefiles.Preview](t, p.ok(userOwner, http.MethodPost, shop+"/files/preview", map[string]any{"path": "css/site.css", "content": "p{color:teal}"}))
	assert.Contains(t, preview.HTML, base64.StdEncoding.EncodeToString([]byte("p{color:teal}")), "the style is in the page")
	assert.Equal(t, at, p.dev(), "a preview saves nothing")
}

func (p *pages) wait(u *portal.User, id string) site.Job {
	p.t.Helper()
	var job site.Job
	require.Eventually(p.t, func() bool {
		job = decodeBody[site.Job](p.t, p.ok(u, http.MethodGet, shop+"/jobs/"+id, nil))
		return job.Status != site.JobRunning
	}, 30*time.Second, 50*time.Millisecond)
	return job
}

func TestUploadPage_RealDB(t *testing.T) {
	p := newPages(t)
	p.change("First", map[string]string{"index.html": "<h1>One</h1>", "old.html": "old", "same.css": "p{}"})
	bodies := map[string]string{"index.html": "<h1>Two</h1>", "same.css": "p{}", "copy.css": "p{}", "new.html": "<form action=/x><input></form>"}
	files, sent := []siteupload.File{}, map[string]string{}
	for _, name := range []string{"index.html", "same.css", "copy.css", "new.html"} {
		sum := sha256.Sum256([]byte(bodies[name]))
		files = append(files, siteupload.File{Path: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(bodies[name]))})
		sent[hex.EncodeToString(sum[:])] = bodies[name]
	}
	compare := func() siteupload.Compared {
		return decodeBody[siteupload.Compared](t, p.ok(userOwner, http.MethodPost, shop+"/uploads/compare", filehttp.Upload{Files: files}))
	}
	c := compare()
	assert.Equal(t, []string{"copy.css", "new.html"}, c.New.First)
	assert.Equal(t, []string{"index.html"}, c.Changed.First)
	assert.Contains(t, c.Missing.First, "old.html")
	assert.Equal(t, 1, c.Same)
	assert.True(t, c.HasStart)
	require.Len(t, c.Send, 2, "a file the release has is not sent")

	put := func(u *portal.User, sum, body string) int {
		r := httptest.NewRequestWithContext(portal.ContextWithUser(context.Background(), u), http.MethodPut, shop+"/uploads/"+sum, bytes.NewReader([]byte(body)))
		w := httptest.NewRecorder()
		p.mux.ServeHTTP(w, r)
		return w.Code
	}
	assert.Equal(t, http.StatusForbidden, put(userViewer, c.Send[0], sent[c.Send[0]]))
	assert.Equal(t, http.StatusUnprocessableEntity, put(userOwner, c.Send[0], "something else"))
	require.Equal(t, http.StatusNoContent, put(userOwner, c.Send[0], sent[c.Send[0]]))
	c2 := compare()
	assert.Equal(t, []string{c.Send[1]}, c2.Send, "an upload that was cut off sends the rest only")
	require.Equal(t, http.StatusNoContent, put(userOwner, c.Send[1], sent[c.Send[1]]))

	job := decodeBody[site.Job](t, p.status(http.StatusAccepted, userOwner, http.MethodPost, shop+"/uploads/publish", filehttp.Upload{Files: files, Note: "New look", Source: "website"}))
	job = p.wait(userOwner, job.ID)
	require.Equal(t, site.JobDone, job.Status, job.Error)
	assert.Equal(t, 4, job.Step)
	assert.Equal(t, "<h1>Two</h1>", p.text("index.html"))
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodGet, shop+"/file/content?path=old.html", nil)
	var held int
	require.NoError(t, p.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM site_upload_files`).Scan(&held))
	assert.Zero(t, held, "what a release was made of is not held twice")

	results := decodeBody[filehttp.Results](t, p.ok(userOwner, http.MethodGet, shop+"/jobs/results", nil))
	require.Len(t, results.Items, 1)
	p.refused(userViewer, http.StatusForbidden, http.MethodPost, shop+"/jobs/"+job.ID+"/seen", nil)
	p.status(http.StatusNoContent, userOwner, http.MethodPost, shop+"/jobs/"+job.ID+"/seen", nil)
	assert.Empty(t, decodeBody[filehttp.Results](t, p.ok(userOwner, http.MethodGet, shop+"/jobs/results", nil)).Items)

	// The form of a copied page becomes one of the portal's.
	at := p.dev()
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, shop+"/forms/replace", map[string]any{"base": at, "forms": map[string]string{"/new": "secret"}})
	replaced := decodeBody[filehttp.Changed](t, p.ok(userOwner, http.MethodPost, shop+"/forms/replace", map[string]any{"base": at, "forms": map[string]string{"/new": "contact"}}))
	assert.Equal(t, at+1, replaced.Release)
	assert.Contains(t, p.text("new.html"), "https://portal.example.com")
	assert.NotContains(t, p.text("new.html"), "<form")

	// What nobody published is dropped after a day.
	body := "left " + strconv.Itoa(at)
	sum := sha256.Sum256([]byte(body))
	require.Equal(t, http.StatusNoContent, put(userOwner, hex.EncodeToString(sum[:]), body))
	require.NoError(t, p.rt.Uploads.Expire(t.Context()))
	assert.Len(t, p.uploads(), 1)
	_, err := p.db.ExecContext(t.Context(), `UPDATE site_upload_files SET created_at = NOW() - INTERVAL '25 hours'`)
	require.NoError(t, err)
	require.NoError(t, p.rt.Uploads.Expire(t.Context()))
	assert.Empty(t, p.uploads())
}

// What a site holds of uploads stays within its limit, is offered only once it
// is stored, and is dropped only when nobody needs it.
func TestUploads_RealDB(t *testing.T) {
	p := newPages(t)
	ctx, up := t.Context(), p.rt.Uploads
	st, err := p.rt.Service.Find(ctx, "shop")
	require.NoError(t, err)
	owner := p.actor(userOwner)
	of := func(name, body string) siteupload.File {
		sum := sha256.Sum256([]byte(body))
		return siteupload.File{Path: name, SHA256: hex.EncodeToString(sum[:]), Size: 1}
	}
	put := func(body string) error { return up.Put(ctx, owner, "shop", of("", body).SHA256, []byte(body)) }
	exec := func(stmt string) {
		t.Helper()
		_, err := p.db.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	page := strings.Repeat("a", 500)
	files := []siteupload.File{of("index.html", page), of("b.html", page)}
	require.NoError(t, put(page))
	c, err := up.Compare(ctx, owner, "shop", files)
	require.NoError(t, err)
	assert.EqualValues(t, 1000, c.Bytes, "the size it is stored with")
	exec(`UPDATE site_upload_files SET arrived = FALSE`)
	c, err = up.Compare(ctx, owner, "shop", files)
	require.NoError(t, err)
	assert.Len(t, c.Send, 1, "it is not stored yet")
	require.NoError(t, put(page))

	// A publish keeps what it needs; what is sent again meanwhile stays.
	exec(`UPDATE site_upload_files SET created_at = NOW() - INTERVAL '25 hours'`)
	_, held, err := up.Read(ctx, owner, "shop", files)
	require.NoError(t, err)
	require.NoError(t, up.Expire(ctx))
	assert.Len(t, p.uploads(), 1, "it is being published")
	require.NoError(t, put(page))
	require.NoError(t, up.Published(ctx, st.ID, files, held))
	assert.Len(t, p.uploads(), 1, "it was sent again")
	_, held, err = up.Read(ctx, owner, "shop", files)
	require.NoError(t, err)
	require.NoError(t, up.Published(ctx, st.ID, files, held))
	assert.Empty(t, p.uploads())

	// Two files sent at the same moment are within the limit together.
	cfg := p.rt.Service.Live.Get()
	cfg.MaxReleaseBytes = 800
	p.rt.Service.Live.Set(cfg)
	errs := testdb.AtOnce(t, p.db, `SELECT pg_advisory_xact_lock(hashtextextended('site_upload_files/`+st.ID+`', 0))`,
		func() error { return put(page) }, func() error { return put(page + "b") })
	require.NoError(t, errs[0])
	assert.ErrorContains(t, errs[1], "as many uploaded files as one release can have")
	assert.Len(t, p.uploads(), 1)
}

func TestFilesAddedToAFolderAreTakenBack_RealDB(t *testing.T) {
	p := newPages(t)
	first := p.change("First", map[string]string{"index.html": "<h1>One</h1>", "img/logo.svg": "<svg/>"})
	send := func(name, body string) Uploaded {
		t.Helper()
		var form bytes.Buffer
		w := multipart.NewWriter(&form)
		require.NoError(t, w.WriteField("base", strconv.Itoa(p.dev())))
		require.NoError(t, w.WriteField("folder", "img/"))
		part, err := w.CreateFormFile("files", name)
		require.NoError(t, err)
		_, err = part.Write([]byte(body))
		require.NoError(t, err)
		require.NoError(t, w.Close())
		r := httptest.NewRequestWithContext(portal.ContextWithUser(context.Background(), userOwner), http.MethodPost, shop+"/files", &form)
		r.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		p.mux.ServeHTTP(rec, r)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body)
		return decodeBody[Uploaded](t, rec)
	}
	replaced := send("logo.svg", "<svg id=2/>")
	assert.Equal(t, first+1, replaced.Release.Number)
	assert.Less(t, p.undo(userOwner, replaced.Undo).Code, 300)
	assert.Equal(t, first, p.dev())
	older := send("a.svg", "<svg id=3/>")
	send("b.svg", "<svg id=4/>")
	assert.Equal(t, http.StatusConflict, p.undo(userOwner, older.Undo).Code, "another release came after it")
}

func TestPagePicker_RealDB(t *testing.T) {
	p := newPages(t)
	p.change("First", map[string]string{
		"index.html": "<html><head><title>Our  shop &amp; more</title></head></html>", "about.html": "<title>Who we are</title>", "news/index.html": "<h1>News</h1><title>late</title>",
		"news/shop.html": "<title>A new branch</title>", "404.html": "<title>Nothing here</title>", "a.css": "x",
	})
	find := func(q string) *sitefiles.Uses {
		got := decodeBody[sitefiles.Uses](t, p.ok(userOwner, http.MethodGet, shop+"/pages"+q, nil))
		return &got
	}
	assert.Equal(t, []sitefiles.Page{
		{Path: "index.html", Address: "/", Title: "Our shop & more"},
		{Path: "about.html", Address: "/about", Title: "Who we are"},
		{Path: "news/index.html", Address: "/news/", Title: "late"},
		{Path: "news/shop.html", Address: "/news/shop", Title: "A new branch"},
	}, find("").Pages)
	assert.Equal(t, 2, find("?q=shop").Total)
	assert.Equal(t, "/", find("?q=SHOP").Pages[0].Address)
	assert.Equal(t, "/news/", find("?q=news").Pages[0].Address)
	p.refused(userOwner, http.StatusBadRequest, http.MethodGet, shop+"/pages?q="+strings.Repeat("a", 201), nil)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/pages", nil)
	p.refused(userViewer, http.StatusForbidden, http.MethodGet, shop+"/pages", nil) // dev does not open for a viewer of prod
}
