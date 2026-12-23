//go:build integration

package sitebranch

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

type real struct {
	*testing.T
	svc   *Service
	store *sitestore.Store
	objs  *objects
}

// newReal is marketing-home over PostgreSQL, with release 1 in prod and dev.
func newReal(t *testing.T) *real {
	t.Helper()
	store := sitestore.New(testdb.New(t))
	r := &real{T: t, store: store, objs: &objects{kept: map[string][]byte{}}}
	r.svc = &Service{Sites: &sitesvc.Service{Store: store, Objects: r.objs, Bucket: "sites", PublicScheme: "https"}, Store: store}
	_, err := r.svc.Sites.Create(context.Background(), owner, original, "The public site")
	require.NoError(t, err)
	r.publish(original, map[string]string{"index.html": "home", "about.html": "about us", "team/index.html": "the team", "_redirects": "/old /about.html 301\n"})
	r.promote(1)
	return r
}

func (r *real) site(name string) *site.Site {
	r.Helper()
	st, err := r.svc.Sites.Find(context.Background(), name)
	require.NoError(r, err)
	return st
}

func (r *real) publish(name string, files map[string]string) {
	r.Helper()
	in := []sitesvc.InputFile{}
	for p, body := range files {
		in = append(in, sitesvc.InputFile{Path: p, Body: []byte(body)})
	}
	_, err := r.svc.Sites.Publish(context.Background(), owner, sitesvc.PublishRequest{Site: name, Base: devRelease(r.site(name)), Files: in})
	require.NoError(r, err)
}

func (r *real) promote(n int) {
	r.Helper()
	st := r.site(original)
	require.NoError(r, r.store.Point(context.Background(), site.Pointer{
		SiteID: st.ID, Environment: site.EnvProd, After: st.Environment(site.EnvProd).Release, To: n, Action: site.ActionPromote, Actor: owner.Email,
	}))
}

func (r *real) start(name string) *Started {
	r.Helper()
	got, err := r.svc.Start(context.Background(), owner, StartRequest{Original: original, Name: name})
	require.NoError(r, err)
	return got
}

func (r *real) files(name string, n int) []string {
	r.Helper()
	rel, err := r.store.Release(context.Background(), r.site(name).ID, n)
	require.NoError(r, err)
	files, err := r.store.Files(context.Background(), rel.ID)
	require.NoError(r, err)
	return paths(files)
}

// A branch's life over the real store: started from prod, checked, released
// into dev, and undone with the original's ordinary rollback.
func TestRealDB_ABranchFromStartToRelease(t *testing.T) {
	r := newReal(t)
	ctx := context.Background()
	b := r.start("marketing-2026")
	assert.Equal(t, r.files(original, 1), r.files(b.Name, 1))
	_, err := r.svc.Start(ctx, owner, StartRequest{Original: b.Name, Name: "again"})
	require.ErrorContains(t, err, "cannot be branched")

	r.publish(b.Name, map[string]string{"about.html": "redesigned"})
	r.publish(original, map[string]string{"about.html": "about us, 2026"})
	r.promote(2)
	got, err := r.svc.Check(ctx, owner, b.Name)
	require.NoError(t, err)
	assert.Equal(t, []Change{{Path: "about.html", There: "changed", Here: "changed"}}, got.Changes)
	require.NoError(t, r.svc.LeaveGone(ctx, owner, b.Name, "/team/", true))
	gone, err := r.store.LeftGone(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"/team/"}, gone)

	list, err := r.svc.List(ctx, owner, original)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, 1, list[0].Releases, "the releases since the one it started with")

	done, err := r.svc.Release(ctx, owner, ReleaseRequest{Branch: b.Name})
	require.NoError(t, err)
	assert.Equal(t, 3, done.Release)
	assert.Equal(t, r.files(b.Name, 2), r.files(original, 3))
	st := r.site(original)
	assert.Equal(t, 3, st.Environment(site.EnvDev).Release)
	assert.Equal(t, 2, st.Environment(site.EnvProd).Release)
	moves, err := r.store.Deployments(ctx, st.ID, site.EnvDev, 5)
	require.NoError(t, err)
	assert.Equal(t, site.ActionBranch, moves[0].Action)
	assert.Equal(t, "marketing-2026 release 2", moves[0].Detail, "the original's history names the branch")

	ended := r.site(b.Name)
	assert.Equal(t, []any{"released", 2, 3, owner.Email}, []any{ended.Branch.Status, ended.Branch.Released, ended.Branch.OriginalRelease, ended.Branch.EndedBy})
	require.NotNil(t, ended.Branch.EndedAt)
	for name, write := range map[string]func() error{
		"a move": func() error {
			return r.store.Point(ctx, site.Pointer{SiteID: b.ID, Environment: site.EnvDev, After: 2, To: 1, Action: site.ActionRollback})
		},
		"a release": func() error {
			return r.store.RecordRelease(ctx, &site.Release{ID: sitestore.NewReleaseID(), SiteID: b.ID, ManifestSHA256: "x", Redirects: []site.Redirect{}}, nil)
		},
		"closing":   func() error { return r.store.CloseBranch(ctx, b.ID, owner.Email) },
		"left gone": func() error { return r.store.SetLeftGone(ctx, b.ID, "/x/", true) },
	} {
		_, refused := errors.AsType[*site.BranchEndedError](write())
		assert.True(t, refused, "%s of a released branch, asked of the store itself", name)
	}
}

// Of two people releasing one branch at once, one does, and the other leaves
// no release behind.
func TestRealDB_TwoReleasesAtOnce(t *testing.T) {
	r := newReal(t)
	b := r.start("marketing-2026")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = r.svc.Release(context.Background(), owner, ReleaseRequest{Branch: b.Name}) })
	}
	wg.Wait()
	failed := errors.Join(errs...)
	require.ErrorContains(t, failed, "read-only")
	assert.True(t, errs[0] == nil || errs[1] == nil, "one went through")
	rels, err := r.store.Releases(context.Background(), r.site(original).ID)
	require.NoError(t, err)
	assert.Len(t, rels, 2, "one release, not two")
}

// The release an open branch started from outlives the original's release
// limit, and one that ended no longer holds it. Deleting the original leaves
// its branch an ordinary site.
func TestRealDB_TheStartingReleaseIsKept(t *testing.T) {
	r := newReal(t)
	ctx := context.Background()
	b := r.start("marketing-2026")
	st := r.site(original)
	one := 1
	for _, env := range []string{site.EnvDev, site.EnvProd} {
		require.NoError(t, r.store.SetEnvironment(ctx, st.ID, env, site.EnvironmentSettings{Keep: &one}, owner.Email))
	}
	r.publish(original, map[string]string{"about.html": "2"})
	r.publish(original, map[string]string{"about.html": "3"})
	r.promote(3)
	why, err := r.store.KeptBy(ctx, st.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"branch marketing-2026"}, why[1])

	_, err = r.svc.Close(ctx, owner, b.Name)
	require.NoError(t, err)
	why, err = r.store.KeptBy(ctx, st.ID)
	require.NoError(t, err)
	assert.Empty(t, why[1])

	second := r.start("second")
	require.NoError(t, r.svc.Sites.Delete(ctx, admin, original))
	assert.Nil(t, r.site(second.Name).Branch)
	assert.Nil(t, r.site(b.Name).Branch)
	r.publish(second.Name, map[string]string{"about.html": "its own site now"})
}

// A start that fails after the site is made leaves neither.
func TestRealDB_AStartThatFailsLeavesNoSite(t *testing.T) {
	r := newReal(t)
	r.objs.putErr = errDown
	_, err := r.svc.Start(context.Background(), owner, StartRequest{Original: original, Name: "marketing-2026"})
	require.ErrorIs(t, err, errDown)
	_, err = r.svc.Sites.Find(context.Background(), "marketing-2026")
	assert.ErrorIs(t, err, site.ErrNotFound)
}

// A copy (#3256) over the real store: the environments in the original's
// order, the site's folders and each environment's own, one release in dev,
// and the original deleted without the copy.
func TestRealDB_ACopyOfASite(t *testing.T) {
	r := newReal(t)
	ctx := context.Background()
	r.svc.Sites.MediaFolders, r.svc.Sites.MediaStore = library{}, r.store
	_, err := r.svc.Sites.SetEnvironment(ctx, owner, original, "stage", sitesvc.EnvironmentChange{})
	require.NoError(t, err)
	_, err = r.svc.Sites.SetEnvironment(ctx, owner, original, "test", sitesvc.EnvironmentChange{Place: &site.Place{After: "dev"}})
	require.NoError(t, err)
	news := site.Mount{Prefix: "/content/", Scope: "global", Folder: "events/news", Content: true}
	_, err = r.svc.Sites.Update(ctx, owner, original, sitesvc.UpdateRequest{Media: &[]site.Mount{news, {Prefix: "/photos/", Scope: "global", Folder: "events/photos"}}})
	require.NoError(t, err)
	news.Folder = "events/news-stage"
	require.NoError(t, r.store.SetEnvironmentMedia(ctx, site.EnvironmentRef{SiteID: r.site(original).ID, Name: "stage"}, []site.Mount{news}, nil, owner.Email))
	require.NoError(t, r.store.SetGrant(ctx, r.site(original).ID, &site.Grant{Email: viewer.Email, Level: site.LevelView, GrantedBy: owner.Email}))

	got, err := r.svc.CopySite(ctx, owner, SiteCopyRequest{Original: original, Name: "spring-fair", Changes: changed(map[string]string{"about.html": "spring"})})
	require.NoError(t, err)
	orig, made := r.site(original), r.site("spring-fair")
	assert.Equal(t, []string{"dev", "test", "stage", "prod"}, made.Order())
	assert.Equal(t, orig.Order(), made.Order())
	folders := func(st *site.Site) (out []string) {
		for _, e := range st.Environments {
			for _, f := range e.Folders {
				out = append(out, e.Name+" "+f.Folder+" "+f.Prefix)
			}
		}
		return out
	}
	assert.Equal(t, folders(orig), folders(made))
	assert.Len(t, folders(made), 8)
	assert.Equal(t, 2, made.Environment("dev").Release)
	assert.Zero(t, made.Environment("prod").Release)
	assert.Equal(t, []LeftOut{{LeftAccess, []string{viewer.Email}}}, got.NotCopied)
	grants, err := r.store.Grants(ctx, made.ID)
	require.NoError(t, err)
	assert.Empty(t, grants)

	require.NoError(t, r.svc.Sites.Delete(ctx, admin, original))
	r.publish("spring-fair", map[string]string{"about.html": "its own"})

	r.objs.putErr = errDown
	_, err = r.svc.CopySite(ctx, owner, SiteCopyRequest{Original: "spring-fair", Name: "third"})
	require.ErrorIs(t, err, errDown)
	_, err = r.svc.Sites.Find(ctx, "third")
	assert.ErrorIs(t, err, site.ErrNotFound)
}
