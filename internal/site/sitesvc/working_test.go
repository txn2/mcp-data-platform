package sitesvc

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/siteshown"
)

// Who manages a site reads its templates and records; who may only open it
// reads the pages it serves, and nothing says there is more.
func TestWorking_IsWhatTheReaderMayRead(t *testing.T) {
	ctx := context.Background()
	svc, store, _ := seededRender(t)
	w, err := svc.Working(ctx, owner, refAt(""))
	require.NoError(t, err)
	assert.True(t, w.Manages)
	assert.Contains(t, paths(w.Files), layoutPath)
	assert.NotContains(t, paths(w.Output), layoutPath)
	assert.Contains(t, paths(w.Output), "p/a/index.html")
	require.NotNil(t, w.Index)
	assert.Equal(t, 1, w.Release.Number)

	grant(store, viewer.Email, site.LevelView)
	w, err = svc.Working(ctx, viewer, refAt(""))
	require.NoError(t, err)
	assert.False(t, w.Manages)
	assert.Nil(t, w.Index)
	assert.NotContains(t, paths(w.Files), layoutPath)
	assert.NotContains(t, paths(w.Files), recordPath)
	assert.Equal(t, paths(w.Output), paths(w.Files))

	_, err = svc.Working(ctx, stranger, refAt(""))
	require.Error(t, err)
	_, err = svc.Working(ctx, owner, site.Ref{Site: "gone", Environment: site.EnvDev})
	require.ErrorIs(t, err, site.ErrNotFound)
	_, err = svc.Working(ctx, owner, site.Ref{Site: "marketing", Environment: envProd})
	require.Error(t, err, "prod runs no release")
}

func renderReq(files ...InputFile) PublishRequest {
	return PublishRequest{Site: "marketing", Base: 1, Files: files}
}

// A page is drawn as a publish of the change would make it, and nothing of it
// is kept.
func TestRenderPage(t *testing.T) {
	ctx := context.Background()
	svc, store, objects := seededRender(t)
	before := objects.keys()
	r, err := svc.RenderPage(ctx, owner, renderReq(InputFile{Path: recordPath, Body: []byte(`{"name":"Hammer"}`)}), "p/a/index.html", siteshown.Room())
	require.NoError(t, err)
	assert.Equal(t, "<b>Hammer</b>", string(r.Body))
	assert.Contains(t, paths(r.Files), "p/z/index.html")

	r, err = svc.RenderPage(ctx, owner, renderReq(InputFile{Path: recordPath, Body: []byte(`{"name":"Hammer"}`)}), "p/z/index.html", siteshown.Room())
	require.NoError(t, err)
	assert.Equal(t, "<b>Zip</b>", string(r.Body), "a page the change does not reach is the one that is stored")

	req := renderReq()
	req.Remove = []string{recordPath}
	r, err = svc.RenderPage(ctx, owner, req, "p/a/index.html", siteshown.Room())
	require.NoError(t, err)
	assert.Nil(t, r.Body, "the change leaves the site without this page")

	assert.Equal(t, before, objects.keys())
	assert.Len(t, store.releases[siteID], 1)
}

// Of the pages a change makes, only the one asked for is held.
func TestRenderPage_HoldsOnePage(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := seededRender(t)
	moved := "---\nlayout: base\nfor_each: products\npermalink: /q/{{ item.slug }}/\n---\n{{ item.name }}"
	r, err := svc.RenderPage(ctx, owner, renderReq(InputFile{Path: "product.html", Body: []byte(moved)}), "q/a/index.html", siteshown.Room())
	require.NoError(t, err)
	assert.Equal(t, "<b>Anvil</b>", string(r.Body))
	assert.Contains(t, paths(r.Files), "q/z/index.html")
	held := make([]string, 0, len(r.Bodies))
	for name := range r.Bodies {
		held = append(held, name)
	}
	assert.ElementsMatch(t, []string{"product.html", "q/a/index.html"}, held)
}

func TestRenderPage_OfASiteWithoutTemplates(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := fixture(t)
	_, err := svc.Publish(ctx, owner, PublishRequest{Site: "marketing", Files: []InputFile{{Path: "index.html", Body: []byte("old")}, {Path: "a.html", Body: []byte("a")}}})
	require.NoError(t, err)
	r, err := svc.RenderPage(ctx, owner, renderReq(InputFile{Path: "index.html", Body: []byte("new")}), "index.html", siteshown.Room())
	require.NoError(t, err)
	assert.Equal(t, "new", string(r.Body))
	r, err = svc.RenderPage(ctx, owner, renderReq(InputFile{Path: "index.html", Body: []byte("new")}), "a.html", siteshown.Room())
	require.NoError(t, err)
	assert.Equal(t, "a", string(r.Body))
}

func TestRenderPage_Refusals(t *testing.T) {
	ctx := context.Background()
	svc, store, _ := seededRender(t)
	grant(store, viewer.Email, site.LevelView)
	change := InputFile{Path: recordPath, Body: []byte(`{"name":"Hammer"}`)}
	for _, who := range []Actor{viewer, stranger} {
		_, err := svc.RenderPage(ctx, who, renderReq(change), "index.html", siteshown.Room())
		require.Error(t, err, who.Email)
	}
	var refusal *RefusedError
	_, err := svc.RenderPage(ctx, owner, renderReq(InputFile{Path: "../up.html", Body: []byte("x")}), "index.html", siteshown.Room())
	require.ErrorAs(t, err, &refusal)
	_, err = svc.RenderPage(ctx, owner, renderReq(InputFile{Path: "index.html", Body: []byte("---\nlayout: base\n---\n{% if %}")}), "index.html", siteshown.Room())
	var broken *siterender.RenderError
	require.ErrorAs(t, err, &broken)
	assert.Contains(t, broken.Error(), "index.html:1", "the author is told where")
}

// A person's list of sites holds what they manage whole, what they can open
// only as far as they can, and no trace of the others.
func TestVisible(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := fixture(t)
	envs := func() []site.Environment {
		return []site.Environment{{Name: site.EnvDev}, {Name: envProd}}
	}
	sites := []site.Site{
		{ID: "own", Name: "own", OwnerEmail: owner.Email, Environments: envs()},
		{ID: "managed", Name: "managed", OwnerEmail: stranger.Email, Environments: envs()},
		{ID: "viewed", Name: "viewed", OwnerEmail: stranger.Email, Environments: envs()},
		{ID: "hidden", Name: "hidden", OwnerEmail: stranger.Email, Environments: envs()},
	}
	reaches := map[string]*site.Reach{
		"managed": {Level: site.LevelManage},
		"viewed":  {Level: site.LevelView, Access: map[string]*site.Access{envProd: {ByEmail: true}}},
	}
	names := func(who Actor) map[string]int {
		seen, err := svc.Visible(ctx, who, sites, reaches)
		require.NoError(t, err)
		out := map[string]int{}
		for _, s := range seen {
			out[s.Site.Name] = len(s.Site.Environments)
		}
		return out
	}
	assert.Equal(t, map[string]int{"own": 2, "managed": 2, "viewed": 1}, names(owner))
	assert.Equal(t, map[string]int{"own": 2, "managed": 2, "viewed": 2, "hidden": 2}, names(admin))
	seen, err := svc.Visible(ctx, viewer, sites, nil)
	require.NoError(t, err)
	assert.Empty(t, seen)
}

// The owner before a move goes on managing the site when that was asked, and
// not otherwise.
func TestUpdate_KeepsTheOwnerBefore(t *testing.T) {
	ctx := context.Background()
	for _, keep := range []bool{true, false} {
		svc, store, _, _ := fixture(t)
		var told []site.Change
		svc.Changes = func(_ context.Context, c site.Change) { told = append(told, c) }
		_, err := svc.Update(ctx, admin, "marketing", UpdateRequest{Owner: new(manager.Email), KeepOwner: keep})
		require.NoError(t, err)
		assert.Equal(t, manager.Email, store.sites[siteID].OwnerEmail)
		level, err := store.GrantLevel(ctx, siteID, owner.Email)
		require.NoError(t, err)
		assert.Equal(t, keep, level == site.LevelManage)
		require.Len(t, told, 1)
		assert.Equal(t, [3]string{siteID, site.ActionOwner, admin.Email}, [3]string{told[0].SiteID, told[0].Action, told[0].Actor})
	}
}

func TestLimitsOfASite(t *testing.T) {
	ctx := context.Background()
	svc, store, _, _ := fixture(t)
	st := store.sites[siteID]
	for i := range site.MaxDomains {
		host := "d" + strconv.Itoa(i) + ".example.com"
		store.domains[host] = &site.Domain{Hostname: host, SiteID: siteID, Environment: envProd}
	}
	var refusal *RefusedError
	require.ErrorAs(t, svc.roomForDomain(ctx, st), &refusal)
	assert.Contains(t, refusal.Msg, "has 50 domains")
	delete(store.domains, "d0.example.com")
	require.NoError(t, svc.roomForDomain(ctx, st))

	st.Environments = make([]site.Environment, site.MaxEnvironments)
	require.ErrorAs(t, svc.CheckNewEnvironment(ctx, st, "test"), &refusal)
	assert.Contains(t, refusal.Msg, "has 10 environments")
}

func TestCheckDomain(t *testing.T) {
	ctx := context.Background()
	svc, store, _, _ := fixture(t)
	svc.PortalHost = "portal.example.com"
	store.domains["www.example.com"] = &site.Domain{Hostname: "www.example.com", SiteID: siteID, Environment: envProd}
	require.NoError(t, svc.CheckDomain(ctx, "news.example.com"))
	require.Error(t, svc.CheckDomain(ctx, "www.example.com"), "it is mapped")
	require.Error(t, svc.CheckDomain(ctx, "portal.example.com"), "the portal is not taken away from under everybody")
}

// The domain of an environment somebody cannot open does not exist for them.
func TestDomainSite(t *testing.T) {
	ctx := context.Background()
	svc, store, _, _ := fixture(t)
	d := &site.Domain{Hostname: "www.example.com", SiteID: siteID, Environment: envProd}
	st, err := svc.DomainSite(ctx, owner, d)
	require.NoError(t, err)
	assert.Equal(t, "marketing", st.Name)
	_, err = svc.DomainSite(ctx, stranger, d)
	require.ErrorIs(t, err, site.ErrNoDomain)

	store.grants[siteID] = map[string]site.Grant{viewer.Email: {Email: viewer.Email, Level: site.LevelView, Environments: []string{"stage"}}}
	_, err = svc.DomainSite(ctx, viewer, d)
	require.ErrorIs(t, err, site.ErrNoDomain, "they open stage only")
	d.Environment = "stage"
	_, err = svc.DomainSite(ctx, viewer, d)
	require.ErrorIs(t, err, site.ErrNotAllowed)
	d.SiteID = "gone"
	_, err = svc.DomainSite(ctx, owner, d)
	require.ErrorIs(t, err, site.ErrNotFound)
}

func TestFoldersMoved(t *testing.T) {
	var refusal *RefusedError
	err := foldersMoved(site.ErrFoldersMoved)
	require.ErrorAs(t, err, &refusal)
	require.ErrorIs(t, err, site.ErrFoldersMoved)
	lost := errors.New("connection lost")
	assert.Equal(t, lost, foldersMoved(lost))
}

// The domain of an application is of no site, so no site's History has it.
func TestChanged_NeedsASite(t *testing.T) {
	svc, _, _, _ := fixture(t)
	n := 0
	svc.Changes = func(context.Context, site.Change) { n++ }
	svc.Changed(context.Background(), owner, "", site.Change{})
	assert.Zero(t, n)
	svc.Changed(context.Background(), owner, siteID, site.Change{}, site.Change{})
	assert.Equal(t, 2, n)
}
