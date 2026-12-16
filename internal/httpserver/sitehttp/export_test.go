package sitehttp

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/exporthttp"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// memLander files a zip in memory.
type memLander struct {
	filed map[string][]byte
}

func (*memLander) CheckResourceDestination(context.Context, toolkit.ResourceDestination) error {
	return nil
}

func (l *memLander) LandResource(_ context.Context, dest toolkit.ResourceDestination, content io.Reader, contentType string) (*toolkit.ResourceLanding, error) {
	body, err := io.ReadAll(content)
	if err != nil {
		return nil, fmt.Errorf("reading the zip: %w", err)
	}
	l.filed[dest.Path+"/"+dest.Filename] = body
	return &toolkit.ResourceLanding{ResourceID: "res_zip", Reference: "mcp:resource:res_zip", Filename: dest.Filename, Path: dest.Path, Scope: "user", ContentType: contentType, SizeBytes: int64(len(body))}, nil
}

// manyReleases files n releases, the newest served in dev and the one before
// it promoted to stage.
func manyReleases(f *fixture, n int) {
	for i := 1; i <= n; i++ {
		env := ""
		if i == n-1 {
			env = "stage"
		}
		if i == n {
			env = site.EnvDev
		}
		f.release(i, env)
	}
}

// The release list is a page of the newest 20, with the total, paged by
// offset and limit; an out-of-range page is 400 naming the range (#3091).
func TestPortal_ReleasesArePaged(t *testing.T) {
	f := newFixture(t)
	manyReleases(f, 30)

	first := decodeBody[ReleaseList](t, f.statusIs(t, 200, route{http.MethodGet, siteBase + "/releases", nil}, userOwner))
	require.Len(t, first.Releases, 20)
	assert.Equal(t, 30, first.Releases[0].Number)
	assert.Equal(t, 11, first.Releases[19].Number)
	assert.Equal(t, 30, first.Total)
	assert.Equal(t, 20, first.Limit)
	assert.Equal(t, []string{site.EnvDev}, first.Releases[0].ServedIn)
	assert.Equal(t, []string{"stage"}, first.Releases[1].ServedIn)

	page := decodeBody[ReleaseList](t, f.statusIs(t, 200, route{http.MethodGet, siteBase + "/releases?offset=20&limit=5", nil}, userOwner))
	numbers := make([]int, 0, len(page.Releases))
	for _, r := range page.Releases {
		numbers = append(numbers, r.Number)
	}
	assert.Equal(t, []int{10, 9, 8, 7, 6}, numbers)
	assert.Equal(t, 20, page.Offset)

	for _, q := range []string{"limit=201", "limit=-1", "offset=-1", "limit=many", "offset=x"} {
		rec := f.statusIs(t, http.StatusBadRequest, route{http.MethodGet, siteBase + "/releases?" + q, nil}, userOwner)
		assert.Contains(t, rec.Body.String(), "limit is 0 to 200 (0 or none is 20) and offset is 0 or more", q)
	}
}

// The environment filter keeps the releases an environment has served, from
// its moves, and pages them the same way; an environment the caller cannot
// see, or the site does not have, is 404.
func TestPortal_ReleasesOfAnEnvironment(t *testing.T) {
	f := newFixture(t)
	manyReleases(f, 30)
	stage := decodeBody[ReleaseList](t, f.statusIs(t, 200, route{http.MethodGet, siteBase + "/releases?environment=stage", nil}, userOwner))
	require.Len(t, stage.Releases, 1)
	assert.Equal(t, 29, stage.Releases[0].Number)
	assert.Equal(t, 1, stage.Total)

	dev := decodeBody[ReleaseList](t, f.statusIs(t, 200, route{http.MethodGet, siteBase + "/releases?environment=default&limit=1", nil}, userOwner))
	assert.Equal(t, 30, dev.Releases[0].Number, "dev's old name reads as dev")
	assert.Equal(t, 1, dev.Total)

	f.statusIs(t, http.StatusNotFound, route{http.MethodGet, siteBase + "/releases?environment=qa", nil}, userOwner)
	f.store.grants[siteID][userViewer.Email] = site.Grant{Email: userViewer.Email, Level: site.LevelView, Environments: []string{envProd}}
	f.statusIs(t, http.StatusNotFound, route{http.MethodGet, siteBase + "/releases?environment=stage", nil}, userViewer)

	f.store.failDeployments = errBoom
	f.statusIs(t, http.StatusInternalServerError, route{http.MethodGet, siteBase + "/releases?environment=stage", nil}, userOwner)
}

func exportFixture(t *testing.T) (*fixture, *memLander) {
	t.Helper()
	f := newFixture(t)
	lander := &memLander{filed: map[string][]byte{}}
	f.rt.Exports = &sitetool.Exports{Service: f.rt.Service, Lander: lander}
	id := f.release(1, site.EnvDev)
	f.objects.put[sitesvc.ObjectKey(siteID, f.store.files[id][0], "")] = []byte("<p>home</p>")
	return f, lander
}

// Download release files the zip in the caller's library and answers where;
// someone who cannot edit the site is refused and nothing is filed (#3093).
func TestPortal_ExportARelease(t *testing.T) {
	f, lander := exportFixture(t)
	got := decodeBody[sitetool.Exported](t, f.statusIs(t, 200, route{http.MethodPost, siteBase + "/releases/1/export", map[string]any{}}, userManager))
	assert.Equal(t, "mcp:resource:res_zip", got.Reference)
	assert.True(t, got.Rendered)
	assert.Equal(t, 1, got.Files)
	body := lander.filed["exports/sites/marketing/marketing-1.zip"]
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	require.Len(t, zr.File, 1)
	r, err := zr.File[0].Open()
	require.NoError(t, err)
	page, _ := io.ReadAll(r)
	assert.Equal(t, "<p>home</p>", string(page))
	last := f.audit.events[len(f.audit.events)-1]
	assert.Equal(t, sitetool.CmdExport, last.Parameters["command"])
	assert.Equal(t, true, last.Success)

	src := false
	f.statusIs(t, 200, route{http.MethodPost, siteBase + "/releases/1/export", exporthttp.Body{Rendered: &src, Path: "handover", Filename: "docs.zip"}}, userOwner)
	assert.Contains(t, lander.filed, "handover/docs.zip")

	filed := len(lander.filed)
	f.statusIs(t, http.StatusForbidden, route{http.MethodPost, siteBase + "/releases/1/export", map[string]any{}}, userViewer)
	f.statusIs(t, http.StatusForbidden, route{http.MethodPost, siteBase + "/releases/1/export", map[string]any{}}, userStranger)
	assert.Len(t, lander.filed, filed, "a refused export files nothing")
	f.statusIs(t, http.StatusNotFound, route{http.MethodPost, siteBase + "/releases/9/export", map[string]any{}}, userOwner)
	f.statusIs(t, http.StatusBadRequest, route{http.MethodPost, siteBase + "/releases/one/export", map[string]any{}}, userOwner)
	f.statusIs(t, http.StatusBadRequest, route{http.MethodPost, siteBase + "/releases/1/export", "{"}, userOwner)
	f.statusIs(t, http.StatusUnauthorized, route{http.MethodPost, siteBase + "/releases/1/export", map[string]any{}}, nil)

	f.rt.Exports = nil
	rec := f.statusIs(t, http.StatusUnprocessableEntity, route{http.MethodPost, siteBase + "/releases/" + strconv.Itoa(1) + "/export", map[string]any{}}, userOwner)
	assert.Contains(t, rec.Body.String(), "no resource library")
}
