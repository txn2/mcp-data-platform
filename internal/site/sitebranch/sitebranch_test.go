package sitebranch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
)

func paths(files []site.File) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path+" "+f.SHA256)
	}
	slices.Sort(out)
	return out
}

func TestDevRelease(t *testing.T) {
	require.Zero(t, devRelease(&site.Site{}), "a site with no dev serves nothing there")
	require.Equal(t, 3, devRelease(&site.Site{Environments: []site.Environment{{Name: site.EnvDev, Release: 3}}}))
}

func TestStart_CopiesTheFilesOfProd(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.publish(t, original, 1, map[string]string{"draft.html": "not promoted"})

	got := f.start(t, "")
	assert.Equal(t, 1, got.Release)
	assert.Equal(t, owner.Email, got.OwnerEmail, "whoever starts a branch owns it")
	assert.Equal(t, site.Branch{
		OriginalID: f.orig.ID, Original: original, StartedFrom: "prod", StartRelease: 1, Status: "open",
		CreatedBy: owner.Email, CreatedAt: got.Branch.CreatedAt,
	}, *got.Branch)
	assert.Equal(t, []string{}, got.FoldersLeftOut)
	assert.Equal(t, 1, got.Environment(site.EnvDev).Release)
	assert.Zero(t, got.Environment(site.EnvProd).Release)
	assert.Equal(t, map[string]any{"site": "marketing-2026", "branch_of": original, "start_release": 1}, got.AuditFacts())

	theirs, mine := f.store.releases[f.orig.ID][0], f.store.releases[got.ID][0]
	assert.Equal(t, paths(theirs.Files), paths(mine.Files), "the very files prod serves, and nothing of dev's")
	assert.Equal(t, theirs.Redirects, mine.Redirects)
	assert.Equal(t, theirs.ManifestSHA256, mine.ManifestSHA256)
	assert.Equal(t, "Started from prod release 1 of marketing-home", mine.Note)
	for _, file := range mine.Files {
		assert.Contains(t, f.objs.keys(got.ID), sitesvc.ObjectKey(got.ID, file, ""))
		if file.GzipSize > 0 {
			assert.Contains(t, f.objs.keys(got.ID), sitesvc.ObjectKey(got.ID, file, "gz"))
		}
	}

	list, err := f.svc.List(ctx, owner, original)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "marketing-2026", list[0].Name)
	_, err = f.svc.List(ctx, viewer, original)
	require.ErrorIs(t, err, site.ErrNotAllowed, "a site's branches are its managers' to read")
	_, err = f.svc.List(ctx, owner, "nope")
	require.ErrorIs(t, err, site.ErrNotFound)
}

func TestStart_FromDevAndEmpty(t *testing.T) {
	f := newFixture(t)
	f.publish(t, original, 1, map[string]string{"draft.html": "not promoted"})
	dev := f.start(t, "dev")
	assert.Equal(t, 2, dev.Branch.StartRelease)
	assert.Len(t, f.store.releases[dev.ID][0].Files, 5)

	empty, err := f.svc.Start(context.Background(), owner, StartRequest{Original: original, Name: "blank", From: "empty"})
	require.NoError(t, err)
	assert.Zero(t, empty.Release)
	assert.Empty(t, f.store.releases[empty.ID])
	assert.Equal(t, 1, empty.Branch.StartRelease, "it is compared from what prod served when it started")
}

func TestStart_Refusals(t *testing.T) {
	ctx := context.Background()
	t.Run("someone who does not manage the original", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Start(ctx, viewer, StartRequest{Original: original, Name: "mine"})
		require.ErrorIs(t, err, site.ErrNotAllowed)
		assert.EqualError(t, err, "Starting a branch of marketing-home needs manage access to it. Ask its owner, lee.chen@example.com.")
		assert.Len(t, f.store.sites, 1, "no site was made")
	})
	t.Run("a branch of a branch", func(t *testing.T) {
		f := newFixture(t)
		f.start(t, "")
		_, err := f.svc.Start(ctx, owner, StartRequest{Original: "marketing-2026", Name: "again"})
		assert.ErrorContains(t, err, "a branch cannot be branched: start another branch of marketing-home")
	})
	t.Run("no such site", func(t *testing.T) {
		_, err := newFixture(t).svc.Start(ctx, owner, StartRequest{Original: "nope", Name: "x"})
		assert.ErrorIs(t, err, site.ErrNotFound)
	})
	t.Run("nowhere to start from", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Start(ctx, owner, StartRequest{Original: original, Name: "x", From: "qa"})
		require.ErrorContains(t, err, "a branch starts from prod, dev or empty")
		f.promote(0)
		_, err = f.svc.Start(ctx, owner, StartRequest{Original: original, Name: "x"})
		require.EqualError(t, err, "prod of marketing-home has no release to start from: start from dev or empty")
		f.store.sites[f.orig.ID].Environment(site.EnvDev).Release = 0
		_, err = f.svc.Start(ctx, owner, StartRequest{Original: original, Name: "x"})
		require.ErrorContains(t, err, "start from empty")
		_, err = f.svc.Start(ctx, owner, StartRequest{Original: original, Name: "x", From: "dev"})
		require.ErrorContains(t, err, "start from empty")
	})
	t.Run("a name in use", func(t *testing.T) {
		_, err := newFixture(t).svc.Start(ctx, owner, StartRequest{Original: original, Name: original})
		assert.ErrorIs(t, err, site.ErrNameTaken)
	})
	t.Run("the access check fails", func(t *testing.T) {
		f := newFixture(t)
		f.store.failOn = "HeldLevel"
		_, err := f.svc.Start(ctx, viewer, StartRequest{Original: original, Name: "x"})
		assert.ErrorIs(t, err, errDown)
	})
}

// A branch that cannot be filled leaves no site, so its name can be used
// again.
func TestStart_AFailureLeavesNoSite(t *testing.T) {
	ctx := context.Background()
	for _, on := range []string{"StartBranch", "ServedMedia", "Release", "Tree:output", "Tree:render", "StoredFiles", "RecordRelease", "HoldUpload:site"} {
		t.Run(on, func(t *testing.T) {
			f := newFixture(t)
			f.store.failOn = on
			if on == "HoldUpload:site" {
				f.store.failOn, f.store.err = "HoldUpload:"+f.orig.ID, sitestore.ErrCleanupRunning
			}
			_, err := f.svc.Start(ctx, owner, StartRequest{Original: original, Name: "x"})
			require.ErrorIs(t, err, f.store.err)
			assert.Len(t, f.store.sites, 1)
		})
	}
	for name, breaks := range map[string]func(o *objects){
		"reading": func(o *objects) { o.getErr = errDown }, "storing": func(o *objects) { o.putErr = errDown },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			breaks(f.objs)
			_, err := f.svc.Start(ctx, owner, StartRequest{Original: original, Name: "x"})
			require.ErrorIs(t, err, errDown)
			require.ErrorContains(t, err, name)
			assert.Len(t, f.store.sites, 1)
		})
	}
	t.Run("the release was pruned", func(t *testing.T) {
		f := newFixture(t)
		f.store.releases[f.orig.ID][0].Pruned = true
		_, err := f.svc.Start(ctx, owner, StartRequest{Original: original, Name: "x"})
		assert.ErrorContains(t, err, "removed by the release limit")
	})
}

type folders struct{ deny string }

func (f folders) CheckFolder(_ context.Context, m site.Mount) error {
	if m.Prefix == f.deny {
		return errors.New("you cannot read that folder")
	}
	return nil
}

// A branch serves the folders its owner could mount themselves, and says
// which it leaves out.
func TestStart_FoldersTheOwnerCannotReadAreLeftOut(t *testing.T) {
	f := newFixture(t)
	f.svc.Sites.MediaFolders, f.svc.Sites.MediaStore = folders{deny: "/private/"}, f.store
	f.store.media[f.orig.ID] = []site.Mount{{Prefix: "/media/", Scope: "global", Folder: "a"}, {Prefix: "/private/", Scope: "global", Folder: "b"}}
	got := f.start(t, "")
	assert.Equal(t, []string{"/private/"}, got.FoldersLeftOut)
	require.Len(t, f.store.media[got.ID], 1)
	assert.Equal(t, "/media/", f.store.media[got.ID][0].Prefix)

	f = newFixture(t)
	f.store.media[f.orig.ID] = []site.Mount{{Prefix: "/media/", Scope: "global", Folder: "a"}}
	assert.Equal(t, []string{"/media/"}, f.start(t, "").FoldersLeftOut, "a deployment with no library mounts none")
}

func TestRelease_BecomesAReleaseOfTheOriginalsDev(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.start(t, "")
	f.publish(t, "marketing-2026", 1, map[string]string{"about.html": "the new about", "_redirects": "/old / 301\n/team/ /about.html 301\n"})
	f.publish(t, original, 1, map[string]string{"press.html": "press"})
	var told, hooked []string
	f.svc.Sites.Invalidate = func(name string) { told = append(told, name) }
	f.svc.Sites.AfterPublish = func(_ context.Context, rel *site.Release, env, by string) {
		hooked = append(hooked, rel.SiteID+" "+env+" "+by)
	}

	done, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: "marketing-2026", Note: "Redesign"})
	require.NoError(t, err)
	assert.Equal(t, Released{Branch: "marketing-2026", BranchRelease: 2, Original: original, Release: 3, Environment: "dev", Address: done.Address, Status: "released"}, *done)
	assert.Equal(t, map[string]any{"site": "marketing-2026", "release": 2, "branch_of": original, "original_release": 3}, done.AuditFacts())
	assert.Equal(t, []string{original}, told)
	assert.Equal(t, []string{f.orig.ID + " dev " + owner.Email}, hooked)

	st, err := f.store.Get(ctx, f.orig.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, st.Environment(site.EnvDev).Release)
	assert.Equal(t, 1, st.Environment(site.EnvProd).Release, "a release reaches prod only when it is promoted")
	branch, err := f.store.GetByName(ctx, "marketing-2026")
	require.NoError(t, err)
	rel, source := f.store.releases[f.orig.ID][2], f.store.releases[branch.ID][1]
	assert.Equal(t, paths(source.Files), paths(rel.Files), "the branch's files replace the original's: press.html is gone")
	assert.Equal(t, source.Redirects, rel.Redirects)
	assert.Equal(t, "Redesign\n\nFrom branch marketing-2026, release 2", rel.Note)
	assert.Equal(t, "branch marketing-2026 release 2", rel.Source)
	for _, file := range rel.Files {
		assert.Contains(t, f.objs.keys(f.orig.ID), sitesvc.ObjectKey(f.orig.ID, file, ""), "the original holds its own copy")
	}

	// The branch is read-only from then on, whichever way it is asked.
	_, err = f.svc.Release(ctx, owner, ReleaseRequest{Branch: "marketing-2026"})
	require.ErrorContains(t, err, "read-only")
	_, err = f.svc.Sites.Publish(ctx, owner, sitesvc.PublishRequest{Site: "marketing-2026", Files: []sitesvc.InputFile{{Path: "index.html", Body: []byte("x")}}})
	require.ErrorContains(t, err, "read-only")
	_, err = f.svc.Check(ctx, owner, "marketing-2026")
	require.ErrorContains(t, err, "read-only")
	_, err = f.svc.Close(ctx, owner, "marketing-2026")
	require.ErrorContains(t, err, "read-only")
}

func TestRelease_Refusals(t *testing.T) {
	ctx := context.Background()
	t.Run("someone who manages only the branch", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "")
		f.store.grants[b.ID+"/"+viewer.Email] = site.LevelManage
		_, err := f.svc.Release(ctx, viewer, ReleaseRequest{Branch: b.Name})
		require.ErrorIs(t, err, site.ErrNotAllowed)
		require.EqualError(t, err, "Releasing into marketing-home needs manage access to it. Ask its owner, lee.chen@example.com.")
		assert.Len(t, f.store.releases[f.orig.ID], 1)
	})
	t.Run("someone who manages only the original", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "")
		f.store.grants[f.orig.ID+"/"+viewer.Email] = site.LevelManage
		_, err := f.svc.Release(ctx, viewer, ReleaseRequest{Branch: b.Name})
		assert.ErrorIs(t, err, site.ErrNotFound)
	})
	t.Run("a site that is no branch", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: original})
		require.EqualError(t, err, "marketing-home is not a branch of another site")
		_, err = f.svc.Release(ctx, owner, ReleaseRequest{Branch: "nope"})
		assert.ErrorIs(t, err, site.ErrNotFound)
	})
	t.Run("an original that was deleted leaves an ordinary site", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "")
		require.NoError(t, f.svc.Sites.Delete(ctx, admin, original))
		_, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
		require.ErrorContains(t, err, "not a branch of another site")
		f.publish(t, b.Name, 1, map[string]string{"index.html": "still published to"})
	})
	t.Run("a branch with no release", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "empty")
		_, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
		assert.ErrorContains(t, err, "has no release yet")
	})
	t.Run("a release it does not have, and one that was pruned", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "")
		_, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name, Release: 9})
		require.ErrorIs(t, err, site.ErrNoRelease)
		f.store.releases[b.ID][0].Pruned = true
		_, err = f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
		assert.ErrorContains(t, err, "removed by the release limit")
	})
	t.Run("a note too long", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "")
		_, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name, Note: strings.Repeat("x", site.MaxNote)})
		assert.ErrorContains(t, err, "with the name and release of the branch. It can have at most 2000.")
	})
	t.Run("the write fails", func(t *testing.T) {
		f := newFixture(t)
		b := f.start(t, "")
		f.store.failOn = "ReleaseBranch"
		_, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
		require.ErrorIs(t, err, errDown)
		f.store.failOn = "HoldUpload:" + f.orig.ID
		_, err = f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
		assert.ErrorIs(t, err, errDown)
	})
}

type content struct {
	err  error
	seen sitesvc.ReleaseTrees
}

func (c *content) Prepare(_ context.Context, _ *site.Site, _ string, t sitesvc.ReleaseTrees) (site.Rendering, error) {
	c.seen = t
	return site.Rendering{}, c.err
}

// errNoPreview is the fake's answer to a preview: no test here previews a
// release against content.
var errNoPreview = errors.New("the test renderer makes no preview")

func (*content) Preview(context.Context, *site.Site, string, sitesvc.ReleaseTrees) (*sitetree.ContentPreview, error) {
	return nil, errNoPreview
}

func (*content) Forget(context.Context, string) {}

func (*content) Collections(context.Context, *site.Site, string) ([]string, error) { return nil, nil }

// A site with content folders renders its pages from the released files before
// the release is recorded, and one that does not render is not released.
func TestRelease_IntoASiteWithContent(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	b := f.start(t, "")
	f.store.sites[f.orig.ID].Media = []site.Mount{{Prefix: "/posts/", Folder: "p", Content: true}}
	c := &content{err: &siterender.RenderError{Failures: []siterender.Failure{}}}
	f.svc.Sites.Content = c
	_, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
	require.ErrorContains(t, err, "does not render with the content of marketing-home")
	assert.Len(t, f.store.releases[f.orig.ID], 1)

	c.err = nil
	done, err := f.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
	require.NoError(t, err)
	assert.Equal(t, 2, done.Release)
	assert.Equal(t, 2, c.seen.Meta.Release)
	assert.Equal(t, original, c.seen.Meta.Site)
}

func TestClose(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	b := f.start(t, "")
	_, err := f.svc.Close(ctx, viewer, b.Name)
	require.ErrorIs(t, err, site.ErrNotFound)
	f.store.failOn = "CloseBranch"
	_, err = f.svc.Close(ctx, owner, b.Name)
	require.ErrorIs(t, err, errDown)
	f.store.failOn = ""

	got, err := f.svc.Close(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, Closed{Branch: b.Name, Original: original, Status: "closed"}, *got)
	assert.Equal(t, map[string]any{"site": b.Name, "branch_of": original}, got.AuditFacts())
	assert.Len(t, f.store.releases[f.orig.ID], 1, "the original is not touched")
	_, err = f.svc.Close(ctx, owner, b.Name)
	assert.ErrorContains(t, err, "read-only")
}
