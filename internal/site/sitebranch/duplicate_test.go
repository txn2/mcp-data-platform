package sitebranch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// library is the folders a caller can read: every one but those named.
type library struct{ closed map[string]bool }

func (l library) CheckFolder(_ context.Context, m site.Mount) error {
	if l.closed[m.Folder] {
		return sitesvc.ErrNoFolder
	}
	return nil
}

// newFair is a site with a stage environment, a content and a media folder,
// stage serving another in place of one, and everything a copy leaves.
func newFair(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	st := f.store.sites[f.orig.ID]
	st.Environments = []site.Environment{
		{Name: "dev", Release: 1, Application: &site.EnvironmentApplication{ID: "app_1", Name: "tickets"}},
		{Name: "test"},
		{Name: "stage"},
		{Name: "prod", Release: 1, RequiresApproval: true, InternalView: true, Application: &site.EnvironmentApplication{ID: "app_1", Name: "tickets"}},
	}
	f.store.media[f.orig.ID] = []site.Mount{
		{Prefix: "/content/", Scope: "global", Folder: "events/news", Content: true},
		{Prefix: "/photos/", Scope: "global", Folder: "events/photos"},
	}
	f.store.own[f.orig.ID+"/stage"] = []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "events/news-stage", Content: true}}
	f.store.shared = []site.Grant{{Email: "sam@example.com", Level: site.LevelView}, {Persona: "finance", Level: site.LevelView}}
	f.store.domains = []site.Domain{{Hostname: "fair.example.com", Environment: "prod", Public: true}}
	f.svc.Sites.MediaFolders, f.svc.Sites.MediaStore = library{}, f.store
	f.svc.TeamNames = func(_ context.Context, _ sitesvc.Actor, siteID string) ([]string, error) {
		require.Equal(t, f.orig.ID, siteID)
		return []string{"the Events team"}, nil
	}
	return f
}

func (f *fixture) copySite(req SiteCopyRequest) (*SiteCopied, error) {
	req.Original, req.Name = original, "spring-fair"
	return f.svc.CopySite(context.Background(), owner, req)
}

func changed(files map[string]string, remove ...string) func(context.Context) ([]sitesvc.InputFile, []string, error) {
	return func(context.Context) ([]sitesvc.InputFile, []string, error) {
		in := make([]sitesvc.InputFile, 0, len(files))
		for p, body := range files {
			in = append(in, sitesvc.InputFile{Path: p, Body: []byte(body)})
		}
		return in, remove, nil
	}
}

func TestCopySite_CopiesTheFilesAndTheFolders(t *testing.T) {
	f := newFair(t)
	f.publish(t, original, 1, map[string]string{"draft.html": "not promoted"})
	got, err := f.copySite(SiteCopyRequest{Description: "Spring"})
	require.NoError(t, err)

	assert.Equal(t, CopiedFrom{Site: original, Environment: "prod", Release: 1}, got.CopiedFrom, "prod unless it says otherwise")
	assert.Equal(t, 1, got.Release)
	assert.Equal(t, owner.Email, got.OwnerEmail)
	assert.Nil(t, got.Branch, "a copy is no branch")
	assert.Equal(t, []string{"dev", "test", "stage", "prod"}, got.Order())
	for _, e := range got.Environments {
		assert.Equal(t, e.Name == "dev", e.Release == 1, "only dev has a release: %s", e.Name)
		assert.False(t, e.RequiresApproval || e.InternalView, "an environment's settings are not copied")
		assert.Nil(t, e.Application)
	}
	assert.Equal(t, f.store.media[f.orig.ID], got.Media)
	assert.Equal(t, f.store.own[f.orig.ID+"/stage"], got.Environment("stage").Media)
	assert.Equal(t, Folders{Content: 1, Media: 1, Own: 1}, got.Folders)
	assert.Equal(t, []LeftOut{
		{LeftDomains, []string{"fair.example.com"}},
		{LeftAccess, []string{"sam@example.com", "everyone with the persona finance", "the Events team"}},
		{LeftApplications, []string{"tickets (dev, prod)"}},
	}, got.NotCopied)
	assert.Len(t, got.WithoutApplications().NotCopied, 2)
	assert.Len(t, got.NotCopied, 3, "what a reader without applications is shown is a copy")
	assert.Equal(t, map[string]any{"site": "spring-fair", "copy_of": original, "start_release": 1}, got.AuditFacts())

	theirs, mine := f.store.releases[f.orig.ID][0], f.store.releases[got.ID][0]
	assert.Equal(t, paths(theirs.Files), paths(mine.Files))
	assert.Equal(t, theirs.Redirects, mine.Redirects)
	assert.Equal(t, "Copied from prod release 1 of marketing-home", mine.Note)
	assert.Equal(t, mine.FileCount, got.Files)
	for _, file := range mine.Files {
		assert.Contains(t, f.objs.keys(got.ID), sitesvc.ObjectKey(got.ID, file, ""), "the copy holds its own files")
	}
}

func TestCopySite_WithFilesChanged(t *testing.T) {
	f := newFair(t)
	got, err := f.copySite(SiteCopyRequest{From: "dev", Changes: changed(map[string]string{"about.html": "spring", "extra.html": "more"}, "team/index.html")})
	require.NoError(t, err)
	assert.Equal(t, 2, got.Release)
	served := f.store.releases[got.ID][1]
	names := strings.Join(paths(served.Files), "\n")
	assert.Contains(t, names, "extra.html")
	assert.Contains(t, names, "index.html")
	assert.NotContains(t, names, "team/index.html")
	assert.Len(t, f.store.releases[f.orig.ID], 1, "the original is not written")

	f = newFair(t)
	got, err = f.copySite(SiteCopyRequest{Changes: changed(map[string]string{"about.html": "about us"})})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Release, "files equal to the copied ones make no second release")
}

func TestCopySite_From(t *testing.T) {
	f := newFair(t)
	for _, from := range []string{"stage", "empty"} {
		_, err := f.copySite(SiteCopyRequest{From: from})
		require.ErrorContains(t, err, "a copy starts from prod or dev")
	}
	f.promote(0)
	_, err := f.copySite(SiteCopyRequest{From: "prod"})
	require.ErrorContains(t, err, "prod of marketing-home has no release to copy")
	got, err := f.copySite(SiteCopyRequest{})
	require.NoError(t, err)
	assert.Equal(t, "dev", got.CopiedFrom.Environment, "a site never promoted is copied from dev")

	_, err = copyFrom(&site.Site{Name: "bare"}, "")
	require.ErrorContains(t, err, "dev of bare has no release to copy")
}

func TestCopySite_NeedsManageAccess(t *testing.T) {
	f := newFair(t)
	f.store.shared = nil
	asked := false
	req := SiteCopyRequest{Original: original, Name: "spring-fair", Changes: func(context.Context) ([]sitesvc.InputFile, []string, error) {
		asked = true
		return nil, nil, nil
	}}
	_, err := f.svc.CopySite(context.Background(), viewer, req)
	require.ErrorIs(t, err, site.ErrNotAllowed)
	require.ErrorContains(t, err, "Copying marketing-home needs manage access to it. Ask its owner, "+owner.Email)

	stranger := sitesvc.Actor{Email: "nobody@example.com"}
	_, hidden := f.svc.CopySite(context.Background(), stranger, req)
	req.Original = "no-such-site"
	_, missing := f.svc.CopySite(context.Background(), stranger, req)
	require.ErrorIs(t, hidden, site.ErrNotFound)
	assert.Equal(t, missing.Error(), hidden.Error(), "a site they cannot open is answered as one that is not there")
	_, err = f.svc.PlanCopy(context.Background(), stranger, original)
	require.ErrorIs(t, err, site.ErrNotFound)
	_, err = f.svc.PlanCopy(context.Background(), viewer, original)
	require.ErrorIs(t, err, site.ErrNotAllowed)
	assert.False(t, asked, "no file is read for someone who may not copy the site")
	assert.Len(t, f.store.sites, 1)
}

func TestCopySite_AFolderTheCallerCannotReadRefusesIt(t *testing.T) {
	for folder, prefix := range map[string]string{"events/photos": "/photos/", "events/news-stage": "/content/"} {
		f := newFair(t)
		f.svc.Sites.MediaFolders = library{closed: map[string]bool{folder: true}}
		_, err := f.copySite(SiteCopyRequest{})
		require.ErrorIs(t, err, sitesvc.ErrNoFolder)
		require.ErrorContains(t, err, folder)
		require.ErrorContains(t, err, prefix)
		require.ErrorContains(t, err, "No site was created")
		assert.Len(t, f.store.sites, 1)
	}
	f := newFair(t)
	f.svc.Sites.MediaFolders = nil
	_, err := f.copySite(SiteCopyRequest{})
	require.ErrorContains(t, err, "cannot mount media")
}

// A copy that fails at any step leaves no site and no file of one.
func TestCopySite_AFailureLeavesNothing(t *testing.T) {
	for _, method := range []string{
		"SiteDomains", "Grants", "HeldLevel", "SetEnvironment", "SetEnvironmentMedia", "HoldUpload:", "Release", "StoredFiles", "RecordRelease",
	} {
		t.Run(method, func(t *testing.T) {
			f := newFair(t)
			f.store.failOn = method
			req := SiteCopyRequest{Original: original, Name: "spring-fair"}
			who := owner
			switch method {
			case "HeldLevel":
				who = viewer
			case "HoldUpload:":
				f.store.failOn += f.orig.ID
			}
			before := len(f.objs.kept)
			_, err := f.svc.CopySite(context.Background(), who, req)
			require.ErrorIs(t, err, errDown)
			assert.Len(t, f.store.sites, 1)
			assert.Len(t, f.objs.kept, before)
		})
	}
	f := newFair(t)
	bad := errors.New("no such file")
	_, err := f.copySite(SiteCopyRequest{Changes: func(context.Context) ([]sitesvc.InputFile, []string, error) { return nil, nil, bad }})
	require.ErrorIs(t, err, bad)
	assert.Len(t, f.store.sites, 1)

	_, err = f.copySite(SiteCopyRequest{Changes: changed(map[string]string{"../escape.html": "x"})})
	require.Error(t, err, "a file a publish refuses")
	assert.Len(t, f.store.sites, 1)

	f.svc.TeamNames = func(context.Context, sitesvc.Actor, string) ([]string, error) { return nil, errDown }
	_, err = f.copySite(SiteCopyRequest{})
	require.ErrorIs(t, err, errDown)

	// A stored file that cannot be removed again changes neither the answer
	// nor that the site is gone.
	f = newFair(t)
	f.store.failOn, f.objs.delErr = "RecordRelease", errors.New("storage down")
	_, err = f.copySite(SiteCopyRequest{})
	require.ErrorIs(t, err, errDown)
	assert.Len(t, f.store.sites, 1)

	f = newFair(t)
	f.store.failOn = "SiteAccess"
	_, err = f.svc.CopySite(context.Background(), viewer, SiteCopyRequest{Original: original, Name: "spring-fair"})
	require.ErrorIs(t, err, errDown)
}

func TestPlanCopy(t *testing.T) {
	f := newFair(t)
	f.publish(t, original, 1, map[string]string{"draft.html": "not promoted"})
	got, err := f.svc.PlanCopy(context.Background(), owner, original)
	require.NoError(t, err)
	files := f.store.releases[f.orig.ID][0].FileCount
	assert.Equal(t, &CopyPlan{
		From:    []CopySource{{"prod", 1, files}, {"dev", 2, files + 1}},
		Folders: Folders{Content: 1, Media: 1, Own: 1},
	}, got)
	f.promote(0)
	got, err = f.svc.PlanCopy(context.Background(), owner, original)
	require.NoError(t, err)
	assert.Len(t, got.From, 1)
	f.store.failOn = "Release"
	_, err = f.svc.PlanCopy(context.Background(), owner, original)
	require.ErrorIs(t, err, errDown)
}
