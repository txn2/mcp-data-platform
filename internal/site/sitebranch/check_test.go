package sitebranch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestCheck_WhatTheOriginalChangedSince(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.publish(t, original, 1, map[string]string{"keep.html": "k", "gone.html": "g", "both.html": "b"})
	f.promote(2)
	b := f.start(t, "")

	got, err := f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []Change{}, got.Changes, "nothing changed since")
	assert.Equal(t, []MissingPage{}, got.Missing)
	assert.Equal(t, "prod", got.OriginalEnvironment)

	f.publish(t, b.Name, 1, map[string]string{"about.html": "the branch's about", "same.html": "copied by hand"}, "both.html")
	f.publish(t, original, 2, map[string]string{
		"about.html": "about us, 2026", "keep.html": "k2", "both.html": "b2", "press.html": "new", "same.html": "copied by hand", "_redirects": "/old / 301\n",
	}, "gone.html")
	got, err = f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Empty(t, got.Changes, "a release not promoted is not what people see")
	assert.Equal(t, 3, got.DevRelease, "but it is named: releasing the branch replaces it in dev")

	f.promote(3)
	got, err = f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []Change{
		{Path: "_redirects", There: "changed", Here: "unchanged"},
		{Path: "about.html", There: "changed", Here: "changed"},
		{Path: "both.html", There: "changed", Here: "changed"},
		{Path: "gone.html", There: "removed", Here: "still_here"},
		{Path: "keep.html", There: "changed", Here: "unchanged"},
		{Path: "press.html", There: "added", Here: "missing"},
		{Path: "same.html", There: "added", Here: "same"},
	}, got.Changes)
	assert.Equal(t, 7, got.ChangesTotal)
	assert.Equal(t, []int{2, 2, 3, 0}, []int{got.StartRelease, got.BranchRelease, got.OriginalRelease, got.DevRelease})

	f.promote(1)
	got, err = f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Empty(t, got.Changes, "an original rolled back behind where the branch started has changed nothing since")
}

func TestCheck_WhoMayCompare(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := f.start(t, "")
	_, err := f.svc.Check(ctx, viewer, b.Name)
	require.ErrorIs(t, err, site.ErrNotFound, "someone who can open none of the branch does not learn of it")
	f.store.grants[b.ID+"/"+viewer.Email] = site.LevelView
	_, err = f.svc.Check(ctx, viewer, b.Name)
	require.ErrorIs(t, err, site.ErrNotAllowed, "a check is the branch managers'")

	f.store.grants[b.ID+"/"+viewer.Email] = site.LevelManage
	f.publish(t, original, 1, map[string]string{"about.html": "changed"})
	got, err := f.svc.Check(ctx, viewer, b.Name)
	require.NoError(t, err)
	assert.Zero(t, got.DevRelease, "what waits in the original's dev is for its managers")

	// Someone the original is not shared with learns nothing of what it
	// published since the branch started.
	delete(f.store.grants, f.orig.ID+"/"+viewer.Email)
	_, err = f.svc.Check(ctx, viewer, b.Name)
	require.ErrorIs(t, err, site.ErrNotAllowed)
	require.EqualError(t, err, "Comparing with marketing-home needs access to it. Ask its owner, lee.chen@example.com.")
	f.store.failOn = "SiteAccess"
	_, err = f.svc.Check(ctx, viewer, b.Name)
	assert.ErrorIs(t, err, errDown)
}

func TestCheck_MissingPagesAndAddRedirects(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.publish(t, original, 1, map[string]string{
		"blog/index.html": "blog", "blog/launch/index.html": "post", "contact.html": "contact", "404.html": "nothing here", "draw.html": "d",
	})
	f.promote(2)
	b := f.start(t, "")
	f.publish(t, b.Name, 1, map[string]string{"about/team/index.html": "the team, moved", "_redirects": "/draw.html /about.html 200\n/old / 301\n"},
		"team/index.html", "blog/launch/index.html", "contact.html", "404.html", "draw.html")

	got, err := f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []MissingPage{
		{Page: "/blog/launch/", RedirectTo: "/blog/"},
		{Page: "/contact.html", RedirectTo: "/"},
		{Page: "/team/", RedirectTo: "/about/team/", Similar: "/about/team/"},
	}, got.Missing, "a page of its name, then the section above, then the home page")
	assert.Equal(t, 3, got.MissingTotal)

	require.NoError(t, f.svc.LeaveGone(ctx, owner, b.Name, "/blog/launch/", true))
	got, err = f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.True(t, got.Missing[0].LeftGone)
	require.NoError(t, f.svc.LeaveGone(ctx, owner, b.Name, "/blog/launch/", false))

	pub, err := f.svc.AddRedirects(ctx, owner, b.Name, []PageRedirect{
		{Page: "/blog/launch/", To: "/blog/"}, {Page: "/contact.html", To: " / "}, {Page: "/team/", To: "/about/team/"},
	})
	require.NoError(t, err)
	assert.Equal(t, 3, pub.Release.Number)
	rules := f.store.releases[b.ID][2].Redirects
	assert.Equal(t, []site.Redirect{
		{From: "/blog/launch/", To: "/blog/", Status: 301},
		{From: "/contact.html", To: "/", Status: 301},
		{From: "/contact", To: "/", Status: 301},
		{From: "/team/", To: "/about/team/", Status: 301},
		{From: "/draw.html", To: "/about.html", Status: 200},
		{From: "/old", To: "/", Status: 301},
	}, rules, "added before the rules it had, and a page's address without .html is sent on too")
	got, err = f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []MissingPage{}, got.Missing)
}

func TestCheck_AnEmptyBranchIsMissingEveryPage(t *testing.T) {
	f := newFixture(t)
	b := f.start(t, "empty")
	got, err := f.svc.Check(context.Background(), owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []MissingPage{{Page: "/"}, {Page: "/about.html"}, {Page: "/team/"}}, got.Missing, "nowhere to suggest")
	_, err = f.svc.AddRedirects(context.Background(), owner, b.Name, []PageRedirect{{Page: "/team/", To: "/"}})
	assert.ErrorContains(t, err, "publish its files first")
}

// Pages from content folders are pages the original serves.
func TestCheck_PagesRenderedFromContentCount(t *testing.T) {
	f := newFixture(t)
	b := f.start(t, "")
	f.store.renders[f.orig.ID+"/prod"] = []site.File{{Path: "index.html"}, {Path: "posts/one/index.html"}}
	got, err := f.svc.Check(context.Background(), owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []MissingPage{{Page: "/posts/one/", RedirectTo: "/"}}, got.Missing)
}

func TestCheck_AReadThatFails(t *testing.T) {
	ctx := context.Background()
	for _, on := range []string{"Release", "Tree:output", "ServedRender", "LeftGone"} {
		t.Run(on, func(t *testing.T) {
			f := newFixture(t)
			b := f.start(t, "")
			f.publish(t, original, 1, map[string]string{"about.html": "v2"})
			f.promote(2)
			f.store.failOn = on
			_, err := f.svc.Check(ctx, owner, b.Name)
			assert.ErrorIs(t, err, errDown)
		})
	}
	t.Run("a release the limit removed", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "")
		f.publish(t, original, 1, map[string]string{"about.html": "v2"})
		f.promote(2)
		f.store.releases[f.orig.ID][0].Pruned = true
		_, err := f.svc.Check(ctx, owner, b.Name)
		assert.ErrorContains(t, err, "cannot be compared")
	})
	t.Run("an original with nothing promoted is compared in dev", func(t *testing.T) {
		f := newFixture(t)
		f.promote(0)
		b := f.start(t, "dev")
		got, err := f.svc.Check(ctx, owner, b.Name)
		require.NoError(t, err)
		assert.Equal(t, "dev", got.OriginalEnvironment)
		f.store.sites[f.orig.ID].Environment(site.EnvDev).Release = 0
		got, err = f.svc.Check(ctx, owner, b.Name)
		require.NoError(t, err)
		assert.Equal(t, []MissingPage{}, got.Missing)
	})
}

func TestAddRedirects_Refusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := f.start(t, "")
	for name, c := range map[string]struct {
		in   []PageRedirect
		says string
	}{
		"none":          {nil, "from 1 to 500"},
		"to itself":     {[]PageRedirect{{Page: "/team/", To: "/team"}}, "to itself"},
		"to a script":   {[]PageRedirect{{Page: "/team/", To: "javascript:alert(1)"}}, "the redirect of /team/"},
		"a line broken": {[]PageRedirect{{Page: "/team/\n/x", To: "/"}}, "the redirect of"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.svc.AddRedirects(ctx, owner, b.Name, c.in)
			assert.ErrorContains(t, err, c.says)
		})
	}
	_, err := f.svc.AddRedirects(ctx, viewer, b.Name, []PageRedirect{{Page: "/x/", To: "/"}})
	require.ErrorIs(t, err, site.ErrNotFound)
	require.ErrorContains(t, f.svc.LeaveGone(ctx, owner, b.Name, "team", true), "starting with /")
	require.ErrorIs(t, f.svc.LeaveGone(ctx, viewer, b.Name, "/team/", true), site.ErrNotFound)
	f.store.failOn = "Release"
	_, err = f.svc.AddRedirects(ctx, owner, b.Name, []PageRedirect{{Page: "/x/", To: "/"}})
	assert.ErrorIs(t, err, errDown)
}
