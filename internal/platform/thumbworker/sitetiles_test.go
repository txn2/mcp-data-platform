package thumbworker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
)

// fakeSites hands out work and keeps what the worker recorded.
type fakeSites struct {
	work     []sitetile.Work
	recorded map[string]string
	whole    map[string]bool
	failed   map[string]string
	held     map[string]time.Duration
}

func newFakeSites(work ...sitetile.Work) *fakeSites {
	return &fakeSites{work: work, recorded: map[string]string{}, whole: map[string]bool{}, failed: map[string]string{}, held: map[string]time.Duration{}}
}

func (f *fakeSites) Claim(context.Context, int, time.Duration, int, int) ([]sitetile.Work, error) {
	w := f.work
	f.work = nil
	return w, nil
}

func (f *fakeSites) Record(_ context.Context, w sitetile.Work, key string, _ int, whole bool) error {
	f.recorded[w.SiteID+"/"+w.Environment] = key
	f.whole[w.SiteID+"/"+w.Environment] = whole
	return nil
}

func (f *fakeSites) RecordFailure(_ context.Context, w sitetile.Work, reason string, _ int) error {
	f.failed[w.SiteID+"/"+w.Environment] = reason
	return nil
}

func (f *fakeSites) Hold(_ context.Context, siteID, env string, h time.Duration) error {
	f.held[siteID+"/"+env] = h
	return nil
}

func siteRelease() SitePage {
	return func(context.Context, string, string, int, tilepage.Platform) (headless.Page, error) {
		return headless.Page{Document: []byte("<index.html>")}, nil
	}
}

// TestDrawSite: an environment's release is drawn from its own files and kept
// under the release it is of; a release whose files cannot be read is tried
// again later (#2658).
func TestDrawSite(t *testing.T) {
	d, blobs := &fakeDrawer{}, newBlobs()
	w := worker(d, nil, blobs)
	w.deps.CollectionPrefix = "p"
	sites := newFakeSites(sitetile.Work{SiteID: "s1", Environment: "prod", Release: 4, Attempts: 1})
	var drawnFor []string
	w.deps.Sites = sites
	w.deps.SitePage = func(ctx context.Context, siteID, env string, release int, p tilepage.Platform) (headless.Page, error) {
		drawnFor = append(drawnFor, fmt.Sprintf("%s/%s/%d", siteID, env, release))
		return siteRelease()(ctx, siteID, env, release, p)
	}

	require.True(t, w.drawBatch(context.Background(), w.claimSites(context.Background())))
	require.Len(t, d.pages, 1)
	assert.Equal(t, "<index.html>", string(d.pages[0].Document))
	assert.Equal(t, "p/sites/s1/prod/4.png", sites.recorded["s1/prod"])
	assert.Contains(t, blobs.objects, bucket+"/p/sites/s1/prod/4.png")
	assert.Equal(t, []string{"s1/prod/4"}, drawnFor, "the page is built for the environment claimed, which its application's endpoints run in")

	assert.Positive(t, d.pages[0].SettleWithin, "a page that is never quiet is taken as it stands")
	assert.True(t, sites.whole["s1/prod"])

	sites.work = []sitetile.Work{{SiteID: "s3", Environment: "qa", Release: 2, Attempts: 1}}
	w.deps.SitePage = func(context.Context, string, string, int, tilepage.Platform) (headless.Page, error) {
		return headless.Page{}, errors.New("storage down")
	}
	w.drawBatch(context.Background(), w.claimSites(context.Background()))
	assert.Positive(t, sites.held["s3/qa"], "an unreadable release is held and tried again")

	w.deps.Sites = nil
	assert.Nil(t, w.claimSites(context.Background()), "no store draws none")
}

// TestDrawSite_ADeadlineIsTheReleasesFailure pins #2664: a page that does not
// finish drawing by the deadline is recorded on its first attempt, counted as
// a document failure and never as storage; a renderer that stops answering
// mid-draw is still held back and tried again.
func TestDrawSite_ADeadlineIsTheReleasesFailure(t *testing.T) {
	_, scrape := installMetrics(t)
	deadline := errors.New("headless: the document did not finish drawing before the deadline")
	d := &fakeDrawer{results: []error{deadline}}
	w := worker(d, nil, newBlobs())
	sites := newFakeSites(sitetile.Work{SiteID: "s1", Environment: "prod", Release: 4, Attempts: 1})
	var drawnFor []string
	w.deps.Sites = sites
	w.deps.SitePage = func(ctx context.Context, siteID, env string, release int, p tilepage.Platform) (headless.Page, error) {
		drawnFor = append(drawnFor, fmt.Sprintf("%s/%s/%d", siteID, env, release))
		return siteRelease()(ctx, siteID, env, release, p)
	}

	w.drawBatch(context.Background(), w.claimSites(context.Background()))
	assert.Equal(t, "the document did not finish drawing before the deadline", sites.failed["s1/prod"])
	assert.Empty(t, sites.held, "a deadline the release owns is not held back")
	body := scrape()
	assert.Contains(t, body, `thumbnail_render_failures_total{kind="site",reason="document"} 1`)
	assert.NotContains(t, body, `thumbnail_render_failures_total{kind="site",reason="storage"}`)

	d.results = []error{headless.ErrUnavailable}
	sites.work = []sitetile.Work{{SiteID: "s2", Environment: "prod", Release: 1, Attempts: 1}}
	w.drawBatch(context.Background(), w.claimSites(context.Background()))
	assert.Positive(t, sites.held["s2/prod"], "a renderer gone mid-draw is held and tried again")
	assert.NotContains(t, sites.failed, "s2/prod")
}

// TestDrawSite_WhatThePageAnswers (#3706): a page is drawn whatever a call of
// it answered, and drawn again later when what it lacked may arrive another
// time; a start page that could not be served is not a picture of the site.
func TestDrawSite_WhatThePageAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		shot                headless.Shot
		drawn, whole, holds bool
		failure             string
	}{
		"everything":             {shot: headless.Shot{Status: http.StatusOK}, drawn: true, whole: true},
		"an endpoint failed":     {shot: headless.Shot{Status: http.StatusOK, Failed: []headless.FailedFile{{Status: http.StatusInternalServerError}}}, drawn: true},
		"a server was busy":      {shot: headless.Shot{Status: http.StatusOK, Failed: []headless.FailedFile{{Status: http.StatusTooManyRequests}}}, drawn: true},
		"a host did not answer":  {shot: headless.Shot{Status: http.StatusOK, Failed: []headless.FailedFile{{Reason: headless.NotFetched}}}, drawn: true},
		"a file is not there":    {shot: headless.Shot{Status: http.StatusOK, Failed: []headless.FailedFile{{Status: http.StatusNotFound}}}, drawn: true, whole: true},
		"a write was refused":    {shot: headless.Shot{Status: http.StatusOK, Failed: []headless.FailedFile{{Reason: "refused"}}}, drawn: true, whole: true},
		"never quiet":            {shot: headless.Shot{Status: http.StatusOK, Unsettled: true}, drawn: true, whole: true},
		"a map was not drawn":    {shot: headless.Shot{Status: http.StatusOK, Unsettled: true, MapsUnfinished: true}, drawn: true},
		"its own 404 page":       {shot: headless.Shot{Status: http.StatusNotFound}, drawn: true, whole: true},
		"the site did not serve": {shot: headless.Shot{Status: http.StatusBadGateway}, holds: true},
		"too large":              {shot: headless.Shot{Status: http.StatusRequestEntityTooLarge}, failure: "larger than the 16 MiB"},
	} {
		t.Run(name, func(t *testing.T) {
			d := &fakeDrawer{shot: tc.shot}
			w := worker(d, nil, newBlobs())
			sites := newFakeSites(sitetile.Work{SiteID: "s1", Environment: "prod", Release: 4, Attempts: 1})
			w.deps.Sites, w.deps.SitePage = sites, siteRelease()
			w.drawBatch(context.Background(), w.claimSites(context.Background()))
			_, drawn := sites.recorded["s1/prod"]
			assert.Equal(t, tc.drawn, drawn)
			assert.Equal(t, tc.whole, sites.whole["s1/prod"])
			assert.Equal(t, tc.holds, sites.held["s1/prod"] > 0)
			if tc.failure == "" {
				assert.Empty(t, sites.failed)
			} else {
				assert.Contains(t, sites.failed["s1/prod"], tc.failure)
			}
		})
	}
}

// TestDrawSite_AnotherWebsiteIsAFailureThatSaysSo: a start page that goes to
// another website is recorded with that reason, and no picture.
func TestDrawSite_AnotherWebsiteIsAFailureThatSaysSo(t *testing.T) {
	d := &fakeDrawer{results: []error{headless.ErrLeft}}
	w := worker(d, nil, newBlobs())
	sites := newFakeSites(sitetile.Work{SiteID: "s1", Environment: "prod", Release: 4, Attempts: 1})
	w.deps.Sites, w.deps.SitePage = sites, siteRelease()
	w.drawBatch(context.Background(), w.claimSites(context.Background()))
	assert.Empty(t, sites.recorded)
	assert.Contains(t, sites.failed["s1/prod"], "goes to another website")
}
