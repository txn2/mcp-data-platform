package sitebranch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// changedSince is a branch of marketing-home after the original changed a
// page, added an image, removed a page and changed its redirects, and the
// branch changed about.html too.
func changedSince(t *testing.T) (*fixture, *Started) {
	t.Helper()
	f := newFixture(t)
	b := f.start(t, "")
	f.publish(t, b.Name, 1, map[string]string{"about.html": "the branch's about"})
	f.publish(t, original, 1, map[string]string{
		"index.html": "home, 2026", "about.html": "about us, 2026", "img/team.jpg": "\xff\xd8\xff\xe0 jpeg bytes", "_redirects": "/old / 301\n",
	}, "team/index.html")
	f.promote(2)
	return f, b
}

func TestCopy_BringsTheOriginalsChangesIntoOneRelease(t *testing.T) {
	f, b := changedSince(t)
	ctx := context.Background()

	got, err := f.svc.Copy(ctx, owner, CopyRequest{Branch: b.Name, AllUnchanged: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"_redirects", "img/team.jpg", "index.html"}, got.Copied)
	assert.Equal(t, []string{"team/index.html"}, got.Removed)
	assert.Equal(t, []int{2, 3}, []int{got.OriginalRelease, got.Release}, "one release of the branch")
	assert.Equal(t, map[string]any{"site": b.Name, "branch_of": original, "original_release": 2, "release": 3, "copied": 3, "removed": 1}, got.AuditFacts())

	check, err := f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []Change{
		{Path: "_redirects", There: "changed", Here: "same"},
		{Path: "about.html", There: "changed", Here: "changed"},
		{Path: "img/team.jpg", There: "added", Here: "same"},
		{Path: "index.html", There: "changed", Here: "same"},
		{Path: "team/index.html", There: "removed", Here: "same"},
	}, check.Changes, "all but the file changed on both sides")

	branch := f.store.releases[b.ID]
	rel := branch[len(branch)-1]
	assert.Equal(t, "copy from "+original, rel.Source)
	assert.Equal(t, []site.Redirect{{From: "/old", To: "/", Status: 301}}, rel.Redirects)
	for _, file := range rel.Files {
		if file.Path == "img/team.jpg" {
			body, _, err := f.objs.GetObject(ctx, "", sitesvc.ObjectKey(b.ID, file, ""))
			require.NoError(t, err)
			assert.Equal(t, "\xff\xd8\xff\xe0 jpeg bytes", string(body), "byte for byte the original's")
		}
	}
	assert.Equal(t, 2, f.store.sites[f.orig.ID].Environment(site.EnvDev).Release, "the original is not written")
	assert.Equal(t, 3, f.store.sites[b.ID].Environment(site.EnvDev).Release, "the branch's dev serves the copy")
}

func TestCopy_ChangedOnBothSidesAsksToReplace(t *testing.T) {
	f, b := changedSince(t)
	ctx := context.Background()
	_, err := f.svc.Copy(ctx, owner, CopyRequest{Branch: b.Name, Paths: []string{"index.html", "about.html"}})
	require.EqualError(t, err, "about.html was changed in this branch too: send replace true to replace it with marketing-home's")
	assert.Len(t, f.store.releases[b.ID], 2, "nothing written")

	got, err := f.svc.Copy(ctx, owner, CopyRequest{Branch: b.Name, Paths: []string{"/about.html"}, Replace: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"about.html"}, got.Copied)
	check, err := f.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, Change{Path: "about.html", There: "changed", Here: "same"}, check.Changes[1])
}

func TestCopy_Refusals(t *testing.T) {
	f, b := changedSince(t)
	ctx := context.Background()
	tests := []struct {
		name string
		req  CopyRequest
		want string
	}{
		{"a path the original did not change", CopyRequest{Paths: []string{"site.css"}}, "marketing-home did not change site.css since this branch started, so there is nothing to copy: branch_check lists what it changed"},
		{"neither paths nor all", CopyRequest{}, "name the files to copy with paths, or copy every file this branch did not change with all_unchanged, not both"},
		{"both", CopyRequest{Paths: []string{"index.html"}, AllUnchanged: true}, "name the files to copy with paths"},
		{"too many", CopyRequest{Paths: make([]string, maxListed+1)}, "paths: at most 500 files at a time"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.req.Branch = b.Name
			_, err := f.svc.Copy(ctx, owner, tt.req)
			require.ErrorContains(t, err, tt.want)
			assert.Len(t, f.store.releases[b.ID], 2, "nothing written")
		})
	}

	_, err := f.svc.Copy(ctx, owner, CopyRequest{Branch: b.Name, Paths: []string{"index.html"}})
	require.NoError(t, err)
	_, err = f.svc.Copy(ctx, owner, CopyRequest{Branch: b.Name, Paths: []string{"index.html"}})
	require.EqualError(t, err, "nothing to copy: each file is already the same in this branch as on marketing-home")
}

// TestCopy_WhoMayCopy is the threat model: the copy reads the original's
// source files, so it needs manage access to both sites, and someone who can
// only open the original's pages is refused with no file named.
func TestCopy_WhoMayCopy(t *testing.T) {
	f, b := changedSince(t)
	ctx := context.Background()
	_, err := f.svc.Copy(ctx, viewer, CopyRequest{Branch: b.Name, AllUnchanged: true})
	require.ErrorIs(t, err, site.ErrNotFound, "someone who can open none of the branch does not learn of it")

	f.store.grants[b.ID+"/"+viewer.Email] = site.LevelManage
	_, err = f.svc.Copy(ctx, viewer, CopyRequest{Branch: b.Name, AllUnchanged: true})
	require.ErrorIs(t, err, site.ErrNotAllowed)
	require.EqualError(t, err, "Copying from marketing-home needs manage access to it. Ask its owner, lee.chen@example.com.")
	assert.Len(t, f.store.releases[b.ID], 2, "nothing written")

	f.objs.getErr = errDown
	_, err = f.svc.Copy(ctx, owner, CopyRequest{Branch: b.Name, Paths: []string{"index.html"}})
	require.ErrorIs(t, err, errDown)
	f.objs.getErr = nil

	require.NoError(t, f.store.CloseBranch(ctx, b.ID, owner.Email))
	_, err = f.svc.Copy(ctx, owner, CopyRequest{Branch: b.Name, AllUnchanged: true})
	require.Error(t, err, "a closed branch is read-only")
}
