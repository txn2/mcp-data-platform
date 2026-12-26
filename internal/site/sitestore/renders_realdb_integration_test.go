//go:build integration

package sitestore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// setMounts makes a site's folders exactly these, whatever they were.
func setMounts(ctx context.Context, t *testing.T, s *Store, siteID string, mounts []site.Mount) {
	t.Helper()
	had, err := s.Media(ctx, siteID)
	require.NoError(t, err)
	require.NoError(t, s.SetMedia(ctx, siteID, had, mounts, realOwner))
}

// An environment's own folders stand in for the site's, follow a rename, and go
// with the environment or the prefix (#2956).
func TestRealDB_EnvironmentFolders(t *testing.T) {
	ctx := context.Background()
	s := New(testdb.New(t))
	st := realSite(ctx, t, s, "folders")
	shared := site.Mount{Prefix: "/content/", Scope: "global", Folder: "news/dev", Content: true}
	setMounts(ctx, t, s, st.ID, []site.Mount{shared, {Prefix: "/media/", Scope: "global", Folder: "media"}})
	live := site.Mount{Prefix: "/content/", Scope: "persona", ScopeID: "web", Folder: "news/live"}
	ref := site.EnvironmentRef{SiteID: st.ID, Name: realProd}
	require.NoError(t, s.SetEnvironmentMedia(ctx, ref, []site.Mount{live}, nil, realOwner))

	served := func(env string) site.Mount {
		mounts, err := s.ServedMedia(ctx, st.ID, env)
		require.NoError(t, err)
		require.NotEmpty(t, mounts)
		return mounts[0]
	}
	assert.Equal(t, "news/dev", served(site.EnvDev).Folder)
	assert.Equal(t, "persona/web:news/live", served(realProd).Library())
	assert.False(t, served(realProd).Content, "an environment's folder keeps its own content flag (#3162)")
	assert.True(t, served(site.EnvDev).Content)
	got, err := s.Get(ctx, st.ID)
	require.NoError(t, err)
	assert.Equal(t, site.EnvironmentFolder{Prefix: "/content/", Scope: "persona", ScopeID: "web", Folder: "news/live", Own: true}, got.Environment(realProd).Folders[0])
	assert.True(t, got.Environment(site.EnvDev).Folders[0].Content)
	assert.Nil(t, got.Environment(realProd).Content, "no folder it serves is content")
	assert.NotNil(t, got.Environment(site.EnvDev).Content)
	live.Content = true
	require.NoError(t, s.SetEnvironmentMedia(ctx, ref, []site.Mount{live}, got.Environment(realProd).FoldersChangedAt, realOwner))
	shared.Content = false
	setMounts(ctx, t, s, st.ID, []site.Mount{shared, {Prefix: "/media/", Scope: "global", Folder: "media"}})
	assert.True(t, served(realProd).Content)
	assert.False(t, served(site.EnvDev).Content)
	require.ErrorIs(t, s.SetEnvironmentMedia(ctx, ref, nil, nil, realOwner), site.ErrFoldersMoved)

	require.NoError(t, s.RenameEnvironment(ctx, st.ID, realProd, "live", realOwner))
	assert.Equal(t, "news/live", served("live").Folder)
	got, err = s.Get(ctx, st.ID)
	require.NoError(t, err)
	require.Len(t, got.Environment("live").Media, 1)

	setMounts(ctx, t, s, st.ID, []site.Mount{{Prefix: "/media/", Scope: "global", Folder: "media"}})
	got, err = s.Get(ctx, st.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Environment("live").Media, "a prefix the site no longer serves takes the environment's folder with it")
}

// A render is served until the environment moves, and removed once nothing has
// served it for a while (#2955).
func TestRealDB_Renders(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	st := realSite(ctx, t, s, "content")
	rel := realRelease(ctx, t, s, st.ID, 1)
	require.NoError(t, s.Point(ctx, site.Pointer{SiteID: st.ID, Environment: site.EnvDev, To: 1, Action: site.ActionPublish, Actor: realOwner}))
	setMounts(ctx, t, s, st.ID, []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "news", Content: true}})

	envs, err := s.ContentEnvironments(ctx)
	require.NoError(t, err)
	require.Len(t, envs, 1, "an environment with no release renders nothing")
	env := envs[0]
	assert.Equal(t, site.EnvDev, env.Name)

	files := []site.File{{Path: "a.html", SHA256: "aa", StoredIn: "render:r1", Size: 3}}
	require.NoError(t, s.SaveRender(ctx, Render{ID: "r1", SiteID: st.ID, Records: 2, Pages: 3, Files: files, State: map[string]string{"k": "v"}}))
	bad := []site.ContentFailure{{Record: "posts/a.json", Line: 2, Message: "bad"}}
	ok, err := s.SetRender(ctx, env, site.Rendering{ID: "r1", Stamp: "s1", Failures: bad})
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = s.SetRender(ctx, env, site.Rendering{ID: "r1"})
	require.NoError(t, err)
	assert.False(t, ok, "decided against what it no longer serves")

	route, err := s.RouteEnv(ctx, st.Name, site.EnvDev)
	require.NoError(t, err)
	assert.Equal(t, "r1", route.Release.RenderID)
	got, err := s.RenderFiles(ctx, "r1")
	require.NoError(t, err)
	assert.Equal(t, files, got)
	served, ok, err := s.ServedRender(ctx, st.ID, site.EnvDev, 1)
	require.NoError(t, err)
	require.True(t, ok, "the environment serves the render of release 1 (#3024)")
	assert.Equal(t, files, served)
	_, ok, err = s.ServedRender(ctx, st.ID, site.EnvDev, 2)
	require.NoError(t, err)
	assert.False(t, ok, "a render of another release is not what is served")
	var state map[string]string
	_, found, err := s.RenderState(ctx, "r1", &state)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "v", state["k"])
	all, err := s.RenderedFiles(ctx, st.ID)
	require.NoError(t, err)
	assert.Equal(t, files, all)
	read, err := s.Get(ctx, st.ID)
	require.NoError(t, err)
	status := read.Environment(site.EnvDev).Content
	require.NotNil(t, status)
	assert.Equal(t, []int{2, 3}, []int{status.Records, status.Pages})
	require.Len(t, status.Failures, 1)
	since := status.Failures[0].Since
	require.NotNil(t, since)
	assert.Equal(t, bad[0].Message, status.Failures[0].Message)
	env.RenderID = "r1"
	two := []site.ContentFailure{{Record: "posts/b.json", Message: "new"}, {Record: "posts/a.json", Message: "still"}}
	ok, err = s.SetRender(ctx, env, site.Rendering{ID: "r1", Stamp: "s2", Failures: two})
	require.NoError(t, err)
	require.True(t, ok)
	read, err = s.Get(ctx, st.ID)
	require.NoError(t, err)
	failing := read.Environment(site.EnvDev).Content.Failures
	require.Len(t, failing, 2)
	assert.Equal(t, "posts/b.json", failing[0].Record)
	assert.True(t, failing[0].Since.After(*since), "a record that fails now fails since now")
	assert.True(t, failing[1].Since.Equal(*since), "one that still fails, since it first did")
	assert.NotNil(t, status.RenderedAt)

	age := func() {
		_, err := db.ExecContext(ctx, `UPDATE site_renders SET created_at = created_at - interval '1 hour', retired_at = retired_at - interval '1 hour'`)
		require.NoError(t, err)
	}
	age()
	gone, err := s.ExpireRenders(ctx)
	require.NoError(t, err)
	assert.Empty(t, gone, "one that is served is kept, however old")

	// A move serves the release's own files again unless it brings a render.
	realRelease(ctx, t, s, st.ID, 2)
	require.NoError(t, s.Point(ctx, site.Pointer{SiteID: st.ID, Environment: site.EnvDev, After: rel.Number, To: 2, Action: site.ActionPublish, Actor: realOwner}))
	route, err = s.RouteEnv(ctx, st.Name, site.EnvDev)
	require.NoError(t, err)
	assert.Empty(t, route.Release.RenderID)
	gone, err = s.ExpireRenders(ctx)
	require.NoError(t, err)
	assert.Empty(t, gone, "a replica may still be answering from it")
	age()
	gone, err = s.ExpireRenders(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{st.ID}, gone)
	_, found, err = s.RenderState(ctx, "r1", &state)
	require.NoError(t, err)
	assert.False(t, found)
}

// Only files directly in a folder directly under the content folder are read.
func TestRealDB_ContentFiles(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	for i, p := range []string{"news/posts", "news/posts", "news", "news/posts/images", "newsletter/posts", "n_ws/posts"} {
		id := string(rune('a' + i))
		_, err := db.ExecContext(ctx, `
			INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			VALUES ($1, 'global', NULL, $2, $1 || '.json', $1, 'd', 'application/json', 5, 'k/' || $1, 'mcp://global/' || $1, 'u', 'u@example.com')`, id, p)
		require.NoError(t, err)
	}
	got, err := s.ContentFiles(ctx, site.Mount{Scope: "global", Folder: "news"})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "posts", got[0].Collection)
	assert.Equal(t, "a.json", got[0].Name)
	stamp := got[0].Stamp
	_, err = db.ExecContext(ctx, `UPDATE resources SET updated_at = $1 WHERE id = 'a'`, time.Now().Add(time.Minute))
	require.NoError(t, err)
	got, err = s.ContentFiles(ctx, site.Mount{Scope: "global", Folder: "news"})
	require.NoError(t, err)
	assert.NotEqual(t, stamp, got[0].Stamp)
}

// Which files are hidden, and when what is shown next changes, are read with
// the database's clock (#3253).
func TestRealDB_ContentTimes(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	for id, times := range map[string][2]any{
		"always": {nil, nil}, "later": {"1 hour", nil}, "now": {"-1 hour", "1 hour"}, "over": {nil, "-1 second"}, "early": {"1 hour", "2 hours"},
	} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO resources (id, scope, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email, visible_from, visible_until)
			VALUES ($1, 'global', 'news/posts', $1 || '.json', $1, 'd', 'application/json', 5, 'k/' || $1, 'mcp://global/' || $1, 'u', 'u@example.com',
			        now() + $2::interval, now() + $3::interval)`, id, times[0], times[1])
		require.NoError(t, err)
	}
	got, err := s.ContentFiles(ctx, site.Mount{Scope: "global", Folder: "news"})
	require.NoError(t, err)
	hidden, next := map[string]bool{}, map[string]float64{}
	for _, f := range got {
		hidden[f.Name] = f.Hidden
		if f.Next != nil {
			next[f.Name] = f.Next.Sub(f.At).Round(time.Minute).Hours()
		}
	}
	assert.Equal(t, map[string]bool{"always.json": false, "later.json": true, "now.json": false, "over.json": true, "early.json": true}, hidden)
	assert.Equal(t, map[string]float64{"later.json": 1, "now.json": 1, "early.json": 1}, next)

	_, err = db.ExecContext(ctx, `UPDATE resources SET visible_until = visible_from WHERE id = 'later'`)
	require.ErrorContains(t, err, "resources_visible_order_check")
	at, err := s.Now(ctx)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), at, time.Minute)
}

// An environment keeps when its pages next change, a route counts down to it,
// and a render that hid a record forgets the picture taken with it.
func TestRealDB_ARenderKeepsTheNextTimeAndForgetsTheTile(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := New(db)
	st := realSite(ctx, t, s, "timed")
	realRelease(ctx, t, s, st.ID, 1)
	setMounts(ctx, t, s, st.ID, []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "news", Content: true}})
	require.NoError(t, s.SetEnvironmentMedia(ctx, site.EnvironmentRef{SiteID: st.ID, Name: site.EnvProd}, []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "live", Content: true}}, nil, realOwner))
	for folder, want := range map[string][]string{"news": {st.ID}, "live": {st.ID}, "news/posts": {}} {
		got, err := s.ContentSites(ctx, site.Mount{Scope: "global", Folder: folder})
		require.NoError(t, err)
		assert.Equal(t, want, got, folder)
	}
	next := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	require.NoError(t, s.Point(ctx, site.Pointer{SiteID: st.ID, Environment: site.EnvDev, To: 1, Action: site.ActionPublish, Actor: realOwner, Render: site.Rendering{Stamp: "s0", Next: &next}}))
	_, err := db.ExecContext(ctx, `INSERT INTO site_tiles (site_id, environment, drawn_release, tile_key, attempts) VALUES ($1, 'dev', 1, 'tiles/1', 2)`, st.ID)
	require.NoError(t, err)
	tile := func() (key string, attempts int) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT tile_key, attempts FROM site_tiles WHERE site_id = $1`, st.ID).Scan(&key, &attempts))
		return key, attempts
	}
	env := func() ContentEnvironment {
		envs, err := s.ContentEnvironments(ctx)
		require.NoError(t, err)
		require.Len(t, envs, 1)
		return envs[0]
	}
	e := env()
	require.NotNil(t, e.Next)
	assert.True(t, next.Equal(*e.Next))
	route, err := s.RouteEnv(ctx, st.Name, site.EnvDev)
	require.NoError(t, err)
	assert.WithinDuration(t, next, route.ContentUntil, time.Minute)

	sooner := next.Add(-30 * time.Minute)
	require.NoError(t, s.SetContentNext(ctx, e, &sooner))
	assert.True(t, sooner.Equal(*env().Next))

	require.NoError(t, s.SaveRender(ctx, Render{ID: "r1", SiteID: st.ID, State: 1}))
	ok, err := s.SetRender(ctx, e, site.Rendering{ID: "r1", Stamp: "s1"})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Nil(t, env().Next)
	key, _ := tile()
	assert.Equal(t, "tiles/1", key, "a render that hid nothing leaves the picture")
	route, err = s.RouteEnv(ctx, st.Name, site.EnvDev)
	require.NoError(t, err)
	assert.True(t, route.ContentUntil.IsZero())

	ok, err = s.SetRender(ctx, env(), site.Rendering{Stamp: "s2", Hid: true})
	require.NoError(t, err)
	require.True(t, ok)
	key, attempts := tile()
	assert.Empty(t, key)
	assert.Zero(t, attempts)
}
