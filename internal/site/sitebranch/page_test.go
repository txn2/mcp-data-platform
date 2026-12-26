package sitebranch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestSimilarName(t *testing.T) {
	for address, want := range map[string]string{
		"/Opening_Hours.php": "opening-hours", "/about/index.html": "about", "/about/": "about", "/": "", "/a%20b.aspx": "a-b", "/price-list": "price-list", "/default.asp": "",
	} {
		assert.Equal(t, want, similarName(address), address)
	}
}

func TestChoose_IsPublishedWithTheBranch(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := f.start(t, "")
	f.publish(t, b.Name, 1, map[string]string{"people/team.html": "moved"}, "team/index.html", "about.html")

	all, err := f.svc.Choose(ctx, owner, b.Name, []PageRedirect{{Page: "/team/", To: "/people/team"}, {Page: "/about.html", To: "https://www.example.org/"}})
	require.NoError(t, err)
	assert.Len(t, all, 2)
	all, err = f.svc.Choose(ctx, owner, b.Name, []PageRedirect{{Page: "/about.html"}})
	require.NoError(t, err)
	assert.Equal(t, []PageRedirect{{Page: "/team/", To: "/people/team"}}, all, "an empty address takes a choice back")
	for _, bad := range []PageRedirect{{Page: "team", To: "/"}, {Page: "/team/", To: "javascript:alert(1)"}} {
		_, err = f.svc.Choose(ctx, owner, b.Name, []PageRedirect{bad})
		require.Error(t, err)
	}
	_, err = f.svc.Choose(ctx, viewer, b.Name, nil)
	require.Error(t, err)

	got, err := f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, 2, got.BranchRelease, "no release for a choice")
	assert.True(t, got.CanRelease)
	assert.Equal(t, owner.Email, got.OriginalOwner)
	for _, m := range got.Missing {
		if m.Page == "/team/" {
			assert.Equal(t, "/people/team", m.Chosen)
		} else {
			assert.Empty(t, m.Chosen)
		}
	}

	_, err = f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name, Release: 1})
	require.ErrorContains(t, err, "Release 1 does not contain the redirects you selected")
	done, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
	require.NoError(t, err)
	assert.Equal(t, 3, done.BranchRelease, "the choices are a release of the branch once, now")
	rel, err := f.svc.Sites.Store.Release(ctx, f.orig.ID, done.Release)
	require.NoError(t, err)
	assert.Contains(t, site.RenderRedirects(rel.Redirects), "/people/team")
}

func TestPlanStart(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.store.media[f.orig.ID] = []site.Mount{{Prefix: "/photos/", Scope: "global", Folder: "photos", CreatedBy: "alex@example.com"}}
	got, err := f.svc.PlanStart(ctx, owner, original, "")
	require.NoError(t, err)
	assert.Equal(t, &StartPlan{From: site.EnvProd, Release: 1, LeftOut: []LeftOutFolder{{Prefix: "/photos/", AddedBy: "alex@example.com"}}}, got)
	got, err = f.svc.PlanStart(ctx, owner, original, site.FromEmpty)
	require.NoError(t, err)
	assert.Empty(t, got.LeftOut)
	_, err = f.svc.PlanStart(ctx, viewer, original, "")
	require.Error(t, err)
	_, err = f.svc.PlanStart(ctx, owner, original, "stage")
	require.Error(t, err)
}
