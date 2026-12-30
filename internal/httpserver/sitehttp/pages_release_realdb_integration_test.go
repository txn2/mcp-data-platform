//go:build integration

package sitehttp

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitereleases"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func (p *pages) change(note string, files map[string]string, remove ...string) int {
	p.t.Helper()
	req := sitesvc.PublishRequest{Site: "shop", Note: note, Remove: remove}
	st, err := p.rt.Service.Find(p.t.Context(), "shop")
	require.NoError(p.t, err)
	req.Base = st.Environment(site.EnvDev).Release
	for name, body := range files {
		req.Files = append(req.Files, sitesvc.InputFile{Path: name, Body: []byte(body)})
	}
	out, err := p.rt.Service.Publish(p.t.Context(), sitesvc.Actor{Email: userOwner.Email, Persona: userOwner.Roles[0]}, req)
	require.NoError(p.t, err)
	return out.Release.Number
}

func TestReleasePages_RealDB(t *testing.T) {
	p := newPages(t)
	list := func(u *portal.User, query string) sitereleases.List {
		return decodeBody[sitereleases.List](t, p.ok(u, http.MethodGet, shop+"/releases/list?"+query, nil))
	}
	before := list(userOwner, "").Total
	two := p.change("New opening hours", map[string]string{"hours.html": "<p>9 to 5</p>", "index.html": "<h1>Two</h1>"})
	three := p.change("Hours are gone", map[string]string{"about.html": "<p>About</p>"}, "hours.html")
	four := p.change("", map[string]string{"index.html": "<h1>Four</h1>"})

	all := list(userOwner, "")
	require.Equal(t, before+3, all.Total)
	assert.Equal(t, four, all.Items[0].Number)
	assert.Equal(t, []string{"dev"}, all.Items[0].ServedIn)
	assert.Contains(t, all.Items[1].KeptBy, "dev")
	assert.NotEmpty(t, all.Online)
	for query, want := range map[string]int{"q=opening": two, "q=hours.html": three, "q=about.html": three} {
		found := list(userOwner, query)
		require.NotEmpty(t, found.Items, query)
		assert.Equal(t, want, found.Items[0].Number, query)
	}
	assert.Equal(t, "about.html", list(userOwner, "q=ABOUT.h").Items[0].Match)
	assert.Empty(t, list(userOwner, "q=opening").Items[0].Match, "it is in the note")
	assert.Empty(t, list(userViewer, "q=about.html").Items)
	assert.NotZero(t, list(userOwner, "q=jane").Total, "by person")
	assert.Equal(t, before+3, list(userOwner, "f.environment=dev").Total)

	// Somebody who can open prod only is told of no other environment, in the
	// rows, in the counts, or by asking for it.
	seen := list(userViewer, "")
	assert.Empty(t, seen.Items[0].ServedIn)
	assert.NotContains(t, seen.Filters["environment"], "dev")
	for _, r := range seen.Items {
		assert.NotContains(t, r.KeptBy, "dev")
		assert.Nil(t, r.Origin)
	}
	// The names of files are searched for managers only, the notes for a viewer too.
	find := func(u *portal.User, text string) int {
		return decodeBody[ReleaseList](t, p.ok(u, http.MethodGet, shop+"/releases?find="+text, nil)).Total
	}
	assert.NotZero(t, find(userOwner, "hours.html"))
	assert.NotZero(t, find(userManager, "hours.html"))
	assert.Zero(t, find(userViewer, "hours.html"))
	assert.Equal(t, find(userOwner, "opening"), find(userViewer, "opening"))
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/releases?find=hours.html", nil)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/releases/list", nil)
	for _, path := range []string{"/changes/list", "/files/list", "/redirects/list", "/gone?path=hours.html", "/download"} {
		p.refused(userViewer, http.StatusForbidden, http.MethodGet, shop+"/releases/2"+path, nil)
	}
	p.refused(userViewer, http.StatusForbidden, http.MethodGet, shop+"/environments/dev/earlier", nil)

	number := func(n int) string { return shop + "/releases/" + strconv.Itoa(n) }
	changes := decodeBody[sitereleases.Changes](t, p.ok(userOwner, http.MethodGet, number(three)+"/changes/list", nil))
	assert.Equal(t, two, changes.From)
	require.Len(t, changes.Items, 2)
	assert.Equal(t, "about.html added", changes.Items[0].Path+" "+changes.Items[0].Change)
	assert.Equal(t, "hours.html deleted", changes.Items[1].Path+" "+changes.Items[1].Change)
	one := decodeBody[sitereleases.Changes](t, p.ok(userOwner, http.MethodGet, number(four)+"/changes/list?from="+strconv.Itoa(two)+"&f.change=changed", nil))
	assert.Equal(t, 1, one.Total)
	files := decodeBody[sitereleases.Files](t, p.ok(userOwner, http.MethodGet, number(two)+"/files/list?q=hours", nil))
	assert.Equal(t, 1, files.Total)
	assert.Zero(t, decodeBody[sitereleases.Redirects](t, p.ok(userOwner, http.MethodGet, number(two)+"/redirects/list", nil)).Total)

	gone := decodeBody[sitereleases.Gone](t, p.ok(userOwner, http.MethodGet, number(four)+"/gone?path=hours.html", nil))
	assert.Equal(t, two, gone.LastIn)
	assert.Equal(t, three, gone.DeletedIn)
	assert.Equal(t, userOwner.Email, gone.DeletedBy)
	assert.Zero(t, decodeBody[sitereleases.Gone](t, p.ok(userOwner, http.MethodGet, number(four)+"/gone?path=never.html", nil)).LastIn)

	back := decodeBody[sitereleases.EarlierList](t, p.ok(userOwner, http.MethodGet, shop+"/environments/dev/earlier?limit=2", nil))
	require.Len(t, back.Items, 2)
	assert.Equal(t, before+2, back.Total)
	assert.Equal(t, three, back.Items[0].Number)
	assert.True(t, back.Items[0].Default)
	assert.Equal(t, 1, back.Items[0].FilesBack)
	assert.Equal(t, 3, back.Items[1].FilesBack)

	// The picture of a release stays when the environment moves on.
	st, err := p.rt.Service.Find(t.Context(), "shop")
	require.NoError(t, err)
	_, err = p.db.ExecContext(t.Context(), `INSERT INTO site_tiles (site_id, environment) VALUES ($1, 'dev') ON CONFLICT DO NOTHING`, st.ID)
	require.NoError(t, err)
	key := sitetile.Key("portal", st.ID, "dev", two)
	require.NoError(t, p.objects.PutObject(t.Context(), "portal", key, []byte("png"), "image/png"))
	require.NoError(t, sitetile.NewStore(p.db).Record(t.Context(), sitetile.Work{SiteID: st.ID, Environment: "dev", Release: two}, key, 1, true))
	require.NoError(t, sitetile.NewStore(p.db).Record(t.Context(), sitetile.Work{SiteID: st.ID, Environment: "dev", Release: four}, "other", 1, true))
	assert.Equal(t, []string{"dev"}, decodeBody[sitereleases.Release](t, p.ok(userOwner, http.MethodGet, number(two)+"/facts", nil)).Pictures)
	assert.Equal(t, "png", p.ok(userOwner, http.MethodGet, number(two)+"/picture?environment=dev", nil).Body.String())
	p.refused(userViewer, http.StatusNotFound, http.MethodGet, number(two)+"/picture?environment=dev", nil)
	assert.Empty(t, decodeBody[sitereleases.Release](t, p.ok(userViewer, http.MethodGet, number(two)+"/facts", nil)).Pictures)

	w := p.ok(userOwner, http.MethodGet, number(two)+"/download", nil)
	assert.Contains(t, w.Header().Get("Content-Disposition"), "shop-"+strconv.Itoa(two)+".zip")
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	require.NoError(t, err)
	f, err := z.Open("hours.html")
	require.NoError(t, err)
	body, err := io.ReadAll(f)
	require.NoError(t, err)
	assert.Equal(t, "<p>9 to 5</p>", string(body))

	// Past every limit, a release says when its files will be deleted and why,
	// and after that that they were.
	keep := 1
	_, err = p.db.ExecContext(t.Context(), `UPDATE site_environments SET keep_releases = $2 WHERE site_id = $1`, st.ID, keep)
	require.NoError(t, err)
	leaving := list(userOwner, "f.state=leaving")
	require.NotEmpty(t, leaving.Items)
	require.NotNil(t, leaving.Items[0].Leaving)
	assert.Equal(t, "dev", leaving.Items[0].Leaving.Environment)
	assert.Equal(t, 1, leaving.Items[0].Leaving.Keeps)
	assert.False(t, leaving.Items[0].Leaving.At.IsZero())
	_, err = p.rt.Store.Prune(t.Context(), st.ID, true)
	require.NoError(t, err)
	was := decodeBody[sitereleases.Release](t, p.ok(userOwner, http.MethodGet, number(two)+"/facts", nil))
	assert.NotNil(t, was.Deleted)
	assert.Empty(t, was.Pictures)
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodGet, number(two)+"/files/list", nil)
	assert.NotZero(t, decodeBody[sitereleases.EarlierList](t, p.ok(userOwner, http.MethodGet, shop+"/environments/dev/earlier", nil)).Deleted)
}
