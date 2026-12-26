//go:build integration

package sitehttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/addresshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/shothttp"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitegw"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/internal/site/siteshots"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// drawn is a renderer that opens a page when it is told to.
type drawn struct{ open chan error }

func (d drawn) Capture(ctx context.Context, _ sitesvc.Actor, req sitecapture.Request) (*sitecapture.Result, error) {
	for _, stage := range []string{headless.StageSteps, headless.StagePicture} {
		if req.Stage != nil {
			req.Stage(stage)
		}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-d.open:
		if err != nil {
			return nil, err
		}
	}
	places := &headless.Places{Elements: []headless.Place{{Name: "Menu", Kind: "button", Selector: "#menu"}}, Total: 1, Marked: map[string]headless.Place{}}
	return &sitecapture.Result{
		Environment: req.Environment, Release: 1, Path: "/a", Size: "phone", Places: places,
		Pictures: []sitecapture.Picture{
			{Size: "phone", Image: []byte("one"), ContentType: "image/png", Width: 390, Height: 800, Shows: &headless.Rect{Width: 390, Height: 800}},
			{Size: "phone", Y: 800, Image: []byte("two"), ContentType: "image/png", Width: 390, Height: 800},
		},
	}, nil
}

func TestCapturePage_RealDB(t *testing.T) {
	p := newPages(t)
	p.change("First", map[string]string{"index.html": "<p>Home</p>", "a.html": "<p>A</p>"})
	open := make(chan error, 1)
	p.rt.Shots.Capture = drawn{open: open}
	take := shop + "/environments/dev/captures"
	body := map[string]any{"path": "/a", "size": "phone", "steps": []any{map[string]any{"fill": "#q", "value": "typed-secret"}}}

	// Somebody else learns of no picture and no job, and cannot take one of an
	// environment they cannot open.
	p.refused(userViewer, http.StatusNotFound, http.MethodPost, take, body)
	p.refused(userStranger, http.StatusNotFound, http.MethodPost, take, body)
	p.refused(userViewer, http.StatusNotFound, http.MethodGet, shop+"/environments/dev/page-elements?path=/a", nil)
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, take, map[string]any{"path": "/a", "size": "watch"})

	job := decodeBody[site.Job](t, p.status(http.StatusAccepted, userOwner, http.MethodPost, take, body))
	assert.Equal(t, "Opening the page", job.Phase)
	assert.Equal(t, 1, job.Step)
	assert.Equal(t, 3, job.Steps)
	p.refused(userManager, http.StatusNotFound, http.MethodGet, shop+"/jobs/"+job.ID, nil)
	p.refused(userManager, http.StatusNotFound, http.MethodPost, shop+"/jobs/"+job.ID+"/stop", nil)
	assert.Empty(t, decodeBody[struct{ Items []site.Job }](t, p.ok(userOwner, http.MethodGet, shop+"/jobs/results", nil)).Items, "it is no work on the site")
	open <- nil
	job = p.wait(userOwner, job.ID)
	require.Equal(t, site.JobDone, job.Status, job.Error)
	var taken siteshots.Taken
	require.NoError(t, json.Unmarshal(job.Result, &taken))

	list := decodeBody[shothttp.List](t, p.ok(userOwner, http.MethodGet, shop+"/captures", nil))
	require.Len(t, list.Items, 1)
	assert.Nil(t, list.Items[0].Found)
	assert.Equal(t, 7, list.Days)
	assert.Empty(t, decodeBody[shothttp.List](t, p.ok(userManager, http.MethodGet, shop+"/captures", nil)).Items)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/captures", nil)

	one := shop + "/captures/" + taken.Shot
	got := p.ok(userOwner, http.MethodGet, one, nil)
	assert.NotContains(t, got.Body.String(), "typed-secret")
	shot := decodeBody[siteshots.Shot](t, got)
	assert.Equal(t, "Menu", shot.Found.Places.Elements[0].Name)
	require.Len(t, shot.Pictures, 2)
	assert.Equal(t, "two", p.ok(userOwner, http.MethodGet, one+"/pictures/2", nil).Body.String())
	assert.Equal(t, "PK", p.ok(userOwner, http.MethodGet, one+"/download", nil).Body.String()[:2])
	for _, u := range []string{one, one + "/pictures/1", one + "/download"} {
		p.refused(userManager, http.StatusNotFound, http.MethodGet, u, nil)
	}
	p.refused(userOwner, http.StatusNotFound, http.MethodGet, one+"/pictures/3", nil)
	p.refused(userManager, http.StatusNotFound, http.MethodDelete, one, nil)
	var stored string
	require.NoError(t, p.db.QueryRowContext(t.Context(), `SELECT report::text FROM site_captures`).Scan(&stored))
	assert.NotContains(t, stored, "typed-secret")

	// A deleted picture can be brought back until its images are gone.
	p.status(http.StatusNoContent, userOwner, http.MethodDelete, one, nil)
	p.refused(userOwner, http.StatusNotFound, http.MethodGet, one, nil)
	p.refused(userManager, http.StatusNotFound, http.MethodPost, one+"/restore", nil)
	require.NoError(t, p.rt.Shots.Expire(t.Context()))
	p.status(http.StatusNoContent, userOwner, http.MethodPost, one+"/restore", nil)
	p.ok(userOwner, http.MethodGet, one, nil)
	_, err := p.db.ExecContext(t.Context(), `UPDATE site_captures SET created_at = NOW() - INTERVAL '8 days'`)
	require.NoError(t, err)
	p.refused(userOwner, http.StatusNotFound, http.MethodGet, one, nil)
	require.NoError(t, p.rt.Shots.Expire(t.Context()))
	p.objects.mu.Lock()
	for key := range p.objects.put {
		assert.NotContains(t, key, "/captures/")
	}
	p.objects.mu.Unlock()

	// A picture that was not taken says why, and one can be stopped.
	open <- &sitesvc.RefusedError{Msg: "The page did not open."}
	job = decodeBody[site.Job](t, p.status(http.StatusAccepted, userOwner, http.MethodPost, take, body))
	job = p.wait(userOwner, job.ID)
	assert.Equal(t, site.JobFailed, job.Status)
	assert.Equal(t, "The page did not open.", job.Error)
	job = decodeBody[site.Job](t, p.status(http.StatusAccepted, userOwner, http.MethodPost, take, body))
	p.ok(userOwner, http.MethodPost, shop+"/jobs/"+job.ID+"/stop", nil)
	assert.Equal(t, site.JobStopped, p.wait(userOwner, job.ID).Status)

	open <- nil
	places := decodeBody[headless.Places](t, p.ok(userOwner, http.MethodGet, shop+"/environments/dev/page-elements?path=/a", nil))
	assert.Equal(t, 1, places.Total)
	open <- errors.New("a machine at 10.0.0.1 did not answer")
	job = decodeBody[site.Job](t, p.status(http.StatusAccepted, userOwner, http.MethodPost, take, body))
	assert.NotContains(t, p.wait(userOwner, job.ID).Error, "10.0.0.1")
}

// byRange reads a part of an object, as the gateway does for a large file.
type byRange struct{ *memObjects }

func (o byRange) GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) ([]byte, int64, error) {
	body, _, err := o.GetObject(ctx, bucket, key)
	if err != nil {
		return nil, 0, err
	}
	return body[offset:min(offset+length, int64(len(body)))], int64(len(body)), nil
}

func TestAddressPage_RealDB(t *testing.T) {
	p := newPages(t)
	base := p.change("First", map[string]string{"index.html": "<p>Home</p>", "opening-hours.html": "<p>Hours</p>", "logo.svg": "<svg/>", "_redirects": "/old /opening-hours 301\n"})
	p.rt.Paths.Router = sitegw.New(sitegw.Deps{Store: p.rt.Store, Objects: byRange{p.objects}, Bucket: "portal", Config: p.rt.Config, Live: p.rt.Live}).Router
	check := shop + "/environments/dev/addresses/check"
	text := "# from the old website\nhttps://www.example.org/Opening_Hours.php\n/\n/logo.svg\n/old\n/old\n/none"
	p.refused(userStranger, http.StatusNotFound, http.MethodPost, check, map[string]any{"text": text})
	p.refused(userViewer, http.StatusNotFound, http.MethodPost, check, map[string]any{"text": text})
	assert.Equal(t, "Paste at least one address.", p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, check, map[string]any{"text": "\n# x"}))
	many := strings.Builder{}
	for i := range 5001 {
		many.WriteString("/p" + url.QueryEscape(time.Duration(i).String()) + "\n")
	}
	assert.Contains(t, p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, check, map[string]any{"text": many.String()}), "The limit is 5000")

	run := func(text string) sitepaths.List {
		job := decodeBody[site.Job](t, p.status(http.StatusAccepted, userOwner, http.MethodPost, check, map[string]any{"text": text}))
		p.refused(userManager, http.StatusNotFound, http.MethodGet, shop+"/jobs/"+job.ID, nil)
		job = p.wait(userOwner, job.ID)
		require.Equal(t, site.JobDone, job.Status, job.Error)
		var out sitepaths.List
		require.NoError(t, json.Unmarshal(job.Result, &out))
		return out
	}
	list := run(text)
	assert.Equal(t, base, list.Release)
	assert.Equal(t, 1, list.Repeated)
	assert.Equal(t, map[string]int{"page": 1, "file": 1, "redirect": 1, "not_found": 2}, list.Counts)
	assert.Equal(t, "/opening-hours", list.Items[0].Similar)
	assert.Empty(t, list.Items[4].Similar)

	add := shop + "/addresses/redirects"
	in := map[string]any{"base": base, "redirects": []map[string]string{{"address": "https://www.example.org/Opening_Hours.php", "to": "/opening-hours"}, {"address": "/none", "to": "https://www.example.com/"}}}
	p.refused(userViewer, http.StatusForbidden, http.MethodPost, add, in)
	p.refused(userStranger, http.StatusNotFound, http.MethodPost, add, in)
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, add, map[string]any{"base": base, "redirects": []map[string]string{{"address": "/x", "to": "javascript:alert(1)"}}})
	added := decodeBody[addresshttp.Added](t, p.ok(userOwner, http.MethodPost, add, in))
	assert.Equal(t, 2, added.Redirects)
	assert.Equal(t, base+1, added.Release)
	assert.Equal(t, map[string]int{"page": 1, "file": 1, "redirect": 3}, run(text).Counts)
	stale := p.do(userManager, http.MethodPost, add, in)
	require.Equal(t, http.StatusConflict, stale.Code, stale.Body)
	assert.Equal(t, userOwner.Email, decodeBody[basedon.Conflict](t, stale).ChangedBy)
	p.ok(userOwner, http.MethodPost, "/api/v1/portal/undo/"+added.Undo.ID, nil)
	assert.Equal(t, 2, run(text).Counts["not_found"])

	sitemap := run("<urlset><url><loc>https://www.example.org/</loc></url><url><loc>https://www.example.org/a?b=1&amp;c=2</loc></url></urlset>")
	assert.True(t, sitemap.Sitemap)
	assert.Len(t, sitemap.Items, 2)

	var jobs int
	require.NoError(t, p.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM site_jobs WHERE kind = 'check'`).Scan(&jobs))
	assert.LessOrEqual(t, jobs, 4, "only a person's newest checks are kept")
}
