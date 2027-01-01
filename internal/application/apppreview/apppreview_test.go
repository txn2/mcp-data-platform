package apppreview_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apppreview"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
)

// moves answers from a list of versions, and records where it was asked.
type moves struct {
	all     []appschema.Named
	kept    string
	applied []string
	err     error
}

func (m *moves) WouldApply(_ context.Context, at appschema.Target, upTo int) ([]appschema.Named, error) {
	m.applied = append(m.applied, at.Schema)
	out := []appschema.Named{}
	for _, n := range m.all {
		if upTo == appschema.AllVersions || n.Version <= upTo {
			out = append(out, n)
		}
	}
	return out, m.err
}

func (m *moves) WouldRevert(_ context.Context, _ appschema.Target, back appschema.Back) (*appschema.WouldRevert, error) {
	out := &appschema.WouldRevert{Kept: m.kept}
	for _, n := range m.all {
		if n.Version > back.To {
			out.Revert = append(out.Revert, n)
		}
		if n.Version > back.From {
			out.Others = append(out.Others, n)
		}
	}
	return out, m.err
}

func script(id string, version int) application.Pin {
	return application.Pin{Kind: application.KindScript, PartID: id, Version: version}
}

// shop has a dev environment at release 3 and prod at release 2; release 3
// moved orders to version 5, added the page and migration 2.
func shop() (*application.Application, apppreview.Deps, *moves) {
	a := &application.Application{
		ID: "app-1", Name: "shop", Connection: "appdb", Schema: "shop", CurrentRelease: 3,
		Environments: []application.Environment{{Name: "dev", Release: 3, Schema: "shop_dev"}, {Name: "prod", Release: 2, Schema: "shop"}},
	}
	releases := map[int]*application.Release{
		1: {Number: 1, Pins: []application.Pin{script("orders", 4)}},
		2: {Number: 2, Pins: []application.Pin{script("orders", 4), script("mail", 1)}, MigrationVersion: 1},
		3: {Number: 3, Pins: []application.Pin{script("orders", 5), script("mail", 1), {Kind: application.KindAsset, PartID: "page", Version: 7}}, MigrationVersion: 2},
	}
	m := &moves{all: []appschema.Named{{Version: 2, Name: "add_totals", Reversible: true}}}
	return a, apppreview.Deps{
		Release: func(_ context.Context, _ string, n int) (*application.Release, error) {
			if r, ok := releases[n]; ok {
				return r, nil
			}
			return nil, application.ErrNotFound
		},
		Schema: m,
		Names: func(_ context.Context, ids []string) (map[string]string, error) {
			out := map[string]string{}
			for _, id := range ids {
				out[id] = "Name of " + id
			}
			return out, nil
		},
		Next: func(context.Context, string) (int, error) { return 4, nil },
	}, m
}

// Promoting dev shows what prod would run: the script's new version, the page
// without its name, and the migration in prod's own schema.
func TestPromote(t *testing.T) {
	a, d, m := shop()
	got, err := apppreview.Promote(context.Background(), d, a, "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, "prod", got.Environment)
	assert.Equal(t, "dev", got.From)
	assert.Equal(t, []int{3, 2}, []int{got.Release, got.Running})
	assert.Equal(t, []string{"shop"}, m.applied, "the tables of the environment that changes")
	assert.Equal(t, m.all, got.Migrations.Apply)
	assert.ElementsMatch(t, []apppreview.Change{
		{Kind: "script", ID: "orders", Name: "Name of orders", From: 4, To: 5}, {Kind: "asset", ID: "page", To: 7},
	}, got.Parts)
	assert.False(t, got.Same)
	assert.Zero(t, got.RecordedAs)

	_, err = apppreview.Promote(context.Background(), d, a, "prod", 0)
	assert.Error(t, err, "nothing comes after the last environment")
}

// Rolling prod back shows the release it would run, the migration it takes
// back and the number it is recorded as.
func TestRollback(t *testing.T) {
	a, d, m := shop()
	a.Environments[1] = application.Environment{Name: "prod", Release: 3, Schema: "shop"}
	got, err := apppreview.Rollback(context.Background(), d, a, "prod", 0)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 3, 4}, []int{got.Release, got.Running, got.RecordedAs})
	assert.Equal(t, m.all, got.Migrations.Revert)
	assert.Contains(t, got.Parts, apppreview.Change{Kind: "script", ID: "orders", Name: "Name of orders", From: 5, To: 4})

	// Tables another environment uses stay as they are.
	a.Environments[0].Schema = "shop"
	got, err = apppreview.Rollback(context.Background(), d, a, "prod", 2)
	require.NoError(t, err)
	assert.Empty(t, got.Migrations.Revert)
	assert.Equal(t, []string{"dev"}, got.Migrations.SharedWith)
}

// Two releases that run the same versions differ only in their number.
func TestPromote_Same(t *testing.T) {
	a, d, m := shop()
	m.all = nil
	a.Environments[0].Release = 2
	a.Environments[1].Release = 0
	first, err := apppreview.Promote(context.Background(), d, a, "dev", 0)
	require.NoError(t, err)
	assert.False(t, first.Same, "an environment that runs nothing gets every part")
	assert.Len(t, first.Parts, 2)
}

// A database that cannot be read is told in words of ours; its own stay in
// the cause.
func TestPromote_Unread(t *testing.T) {
	a, d, m := shop()
	m.err = errors.New("host db.internal refused")
	_, err := apppreview.Promote(context.Background(), d, a, "dev", 0)
	var unread *apppreview.UnreadError
	require.ErrorAs(t, err, &unread)
	assert.NotContains(t, err.Error(), "db.internal")
	assert.ErrorIs(t, err, m.err)
}

// The next release names its migrations only to who may read them, and lists
// the sites it can move without counting them as changes.
func TestRelease(t *testing.T) {
	a, d, _ := shop()
	pending := []application.PinChange{{Kind: "script", PartID: "orders", From: 5, To: 6}, {Kind: "site", PartID: "web/dev", From: 1, To: 2}}
	choice := []apppreview.Change{{Kind: "site", ID: "docs/dev", From: 3, To: 4}}
	got, err := d.NextRelease(context.Background(), a, pending, choice, true)
	require.NoError(t, err)
	assert.Equal(t, 4, got.Number)
	assert.Equal(t, "dev", got.Environment)
	assert.Equal(t, 3, got.Since)
	assert.Equal(t, "add_totals", got.Migrations[0].Name)
	assert.Equal(t, 3, got.Total)
	assert.Equal(t, choice, got.Sites)

	hidden, err := d.NextRelease(context.Background(), a, nil, nil, false)
	require.NoError(t, err)
	assert.Empty(t, hidden.Migrations[0].Name)
	assert.Equal(t, 2, hidden.Migrations[0].Version, "that one waits is told, as the status tells it")
}

// An application without environments is rolled back as a whole.
func TestRollback_NoEnvironments(t *testing.T) {
	a, d, _ := shop()
	a.Environments = nil
	got, err := apppreview.Rollback(context.Background(), d, a, "", 0)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 3, 4}, []int{got.Release, got.Running, got.RecordedAs})
	assert.Equal(t, "shop", got.Migrations.Schema)
	assert.Len(t, got.Migrations.Revert, 1)
	assert.Empty(t, a.Environments, "the application read is not changed")
}

func site(id string, version int) application.Pin {
	return application.Pin{Kind: application.KindSite, PartID: id, Version: version}
}

// sited adds to release 3 the site of each environment, and says what they
// serve.
func sited(d *apppreview.Deps, serves map[string]int) (asked func() []string) {
	releases, seen, mu := d.Release, []string{}, sync.Mutex{}
	d.Release = func(ctx context.Context, id string, n int) (*application.Release, error) {
		r, err := releases(ctx, id, n)
		if err != nil || n != 3 {
			return r, err
		}
		with := *r
		with.Pins = append([]application.Pin{site("web/dev", 9), site("web/prod", 9), site("docs/prod", 4)}, r.Pins...)
		return &with, nil
	}
	d.Serves = func(_ context.Context, name, env string) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, name+"/"+env)
		n, ok := serves[name+"/"+env]
		if !ok {
			return 0, errors.New("site store db.internal is down")
		}
		return n, nil
	}
	return func() []string { slices.Sort(seen); return seen }
}

// A promotion lists the sites of the environment that changes, and of them the
// ones that serve another release; no site of another environment is looked at.
func TestPromote_Sites(t *testing.T) {
	a, d, _ := shop()
	asked := sited(&d, map[string]int{"web/prod": 7, "docs/prod": 4})
	got, err := apppreview.Promote(context.Background(), d, a, "dev", 0)
	require.NoError(t, err)
	assert.Equal(t, []apppreview.Change{{Kind: "site", ID: "web/prod", From: 7, To: 9}}, got.Sites)
	assert.Equal(t, []string{"docs/prod", "web/prod"}, asked())
	for _, p := range got.Parts {
		assert.NotEqual(t, "site", p.Kind, "a site is told once, among the sites")
	}

	sited(&d, map[string]int{"web/prod": 7})
	_, err = apppreview.Promote(context.Background(), d, a, "dev", 0)
	assert.ErrorContains(t, err, "what the sites serve", "a site that cannot be read is no site that stays")
}

// A site a release moved with it goes back to what it served before.
func TestRollback_Sites(t *testing.T) {
	a, d, _ := shop()
	a.Environments[1].Release = 3
	a.Parts = []application.Part{{Kind: application.KindSite, ID: "web/prod", ReleaseMode: application.ModeLinked}}
	sited(&d, map[string]int{"web/prod": 9})
	releases := d.Release
	d.Release = func(ctx context.Context, id string, n int) (*application.Release, error) {
		r, err := releases(ctx, id, n)
		if n == 3 {
			r.Changes.Parts = []application.PinChange{{Kind: application.KindSite, PartID: "web/prod", From: 7, To: 9}}
		}
		return r, err
	}
	got, err := apppreview.Rollback(context.Background(), d, a, "prod", 0)
	require.NoError(t, err)
	assert.Equal(t, []apppreview.Change{{Kind: "site", ID: "web/prod", From: 9, To: 7}}, got.Sites)
}

// A rollback says why it takes nothing back, and one to a release that is not
// there, or over a database that does not answer, is refused.
func TestRollback_Refusals(t *testing.T) {
	a, d, m := shop()
	a.Environments[1].Release = 3
	m.kept = "no release recorded what it applied"
	got, err := apppreview.Rollback(context.Background(), d, a, "prod", 2)
	require.NoError(t, err)
	assert.Equal(t, m.kept, got.Migrations.Kept)

	_, err = apppreview.Rollback(context.Background(), d, a, "qa", 2)
	assert.Error(t, err)
	_, err = apppreview.Rollback(context.Background(), d, a, "prod", 9)
	assert.Error(t, err)

	m.err = errors.New("host db.internal refused")
	_, err = apppreview.Rollback(context.Background(), d, a, "prod", 2)
	var unread *apppreview.UnreadError
	require.ErrorAs(t, err, &unread)
	assert.NotContains(t, err.Error(), "db.internal")
	_, err = d.NextRelease(context.Background(), a, nil, nil, true)
	require.ErrorAs(t, err, &unread)
}

// An application without tables has no migrations to tell, and none is asked
// for; the first release into an environment brings every part.
func TestMoves_WithoutTables(t *testing.T) {
	a, d, m := shop()
	a.Schema, a.Environments[1].Release = "", 0
	got, err := apppreview.Promote(context.Background(), d, a, "dev", 0)
	require.NoError(t, err)
	assert.Empty(t, got.Migrations.Schema)
	assert.Equal(t, []appschema.Named{}, got.Migrations.Apply)
	assert.Len(t, got.Parts, 3)
	next, err := d.NextRelease(context.Background(), a, nil, nil, true)
	require.NoError(t, err)
	assert.Equal(t, []appschema.Named{}, next.Migrations)
	assert.Zero(t, next.Total)
	assert.Empty(t, m.applied)

	d.Names = func(context.Context, []string) (map[string]string, error) { return nil, errors.New("down") }
	_, err = apppreview.Promote(context.Background(), d, a, "dev", 0)
	assert.ErrorContains(t, err, "names of the automations")
}
