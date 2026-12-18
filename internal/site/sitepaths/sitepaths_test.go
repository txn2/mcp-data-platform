package sitepaths

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// store is the reads a check makes: one site, its grants and its route.
type store struct {
	site.Store
	st     *site.Site
	route  *site.Route
	levels map[string]string
}

func (s *store) GetByName(_ context.Context, name string) (*site.Site, error) {
	if name != s.st.Name {
		return nil, site.ErrNotFound
	}
	return s.st, nil
}

func (s *store) HeldLevel(_ context.Context, _, email string) (string, error) {
	return s.levels[email], nil
}

func (s *store) SiteAccess(_ context.Context, _, _, email, _ string) (*site.Access, error) {
	return &site.Access{ByEmail: s.levels[email] != "", OwnerEmail: s.st.OwnerEmail}, nil
}

func (s *store) RouteEnv(context.Context, string, string) (*site.Route, error) { return s.route, nil }

// routing answers each path from a table, as the gateway's routing would.
type routing struct {
	mu      sync.Mutex
	served  map[string]Served
	hidden  map[string]bool
	failing map[string]bool
}

func (r *routing) router(_ context.Context, route *site.Route) (Resolve, error) {
	if route.Release == nil {
		return nil, ErrNoRelease
	}
	return func(_ context.Context, p string, _, hidden bool) (Served, error) {
		r.mu.Lock()
		r.hidden[p] = hidden
		r.mu.Unlock()
		if r.failing[p] {
			return Served{}, errors.New("the mount did not answer")
		}
		if s, ok := r.served[p]; ok {
			return s, nil
		}
		return Served{Status: http.StatusOK, ContentType: "text/html; charset=utf-8", From: "release"}, nil
	}, nil
}

const owner = "owner@example.com"

func fixture() (*Checker, *store, *routing) {
	st := &site.Site{ID: "site_1", Name: "marketing", OwnerEmail: owner, Environments: []site.Environment{{Name: site.EnvDev}, {Name: site.EnvProd}}}
	s := &store{st: st, levels: map[string]string{"viewer@example.com": site.LevelView}, route: &site.Route{
		SiteID: st.ID, Environment: site.EnvDev, Release: &site.Release{Number: 4, PrivateMaps: true},
	}}
	r := &routing{hidden: map[string]bool{}, failing: map[string]bool{}, served: map[string]Served{
		"/old":         {Status: http.StatusMovedPermanently, Redirect: true, Target: "/new/"},
		"/gone":        {Status: http.StatusNotFound, ContentType: "text/html", From: "release"},
		"/app.js.map":  {Status: http.StatusOK, ContentType: "application/json", From: "release"},
		"/endpoints/x": {Endpoint: true},
	}}
	return &Checker{Sites: &sitesvc.Service{Store: s}, Router: r.router}, s, r
}

// TestCheck_CountsAndListsWhatIsNotAPage holds #3150: the counts of each
// result, every path that is not a page in the order given, and the lines read
// as paths, a URL as its path.
func TestCheck_CountsAndListsWhatIsNotAPage(t *testing.T) {
	c, _, r := fixture()
	got, err := c.Check(context.Background(), sitesvc.Actor{Email: owner}, "marketing", "", []string{
		"/", " /old ", "", "# a comment", "/gone\r\n/about/", "https://www.example.com/app.js.map?x=1", "/endpoints/x", "no-slash", "%zz", "https://www.example.com",
	})
	require.NoError(t, err)
	assert.Equal(t, site.EnvDev, got.Environment)
	assert.Equal(t, 4, got.Release)
	assert.Equal(t, 9, got.Checked)
	assert.Equal(t, map[string]int{Page: 3, Redirect: 1, NotFound: 1, File: 1, Endpoint: 1, Invalid: 2}, got.Counts)
	require.Len(t, got.NotPages, 6)
	assert.Equal(t, Answer{Path: "/old", Result: Redirect, Status: http.StatusMovedPermanently, Target: "/new/"}, got.NotPages[0])
	assert.Equal(t, Answer{Path: "/gone", Result: NotFound, Status: http.StatusNotFound, From: "release"}, got.NotPages[1])
	assert.Equal(t, File, got.NotPages[2].Result)
	assert.False(t, r.hidden["/app.js.map"], "the owner manages the site and is served its map")
	assert.Empty(t, got.Note)
}

// TestCheck_AViewerIsNotServedAPrivateMap: someone the site is shared with to
// view checks it, and a private map answers what it answers them.
func TestCheck_AViewerIsNotServedAPrivateMap(t *testing.T) {
	c, _, r := fixture()
	_, err := c.Check(context.Background(), sitesvc.Actor{Email: "viewer@example.com"}, "marketing", site.EnvDev, []string{"/app.js.map"})
	require.NoError(t, err)
	assert.True(t, r.hidden["/app.js.map"])
}

// TestCheck_StatusAndUnreadable: an offline environment answers 503 for every
// path, a redirecting one its target (offline when the target is no https
// address), and a mount that does not answer is unreadable.
func TestCheck_StatusAndUnreadable(t *testing.T) {
	c, s, r := fixture()
	ctx, actor := context.Background(), sitesvc.Actor{Email: owner}
	r.failing["/media/a.png"] = true
	got, err := c.Check(ctx, actor, "marketing", "", []string{"/media/a.png"})
	require.NoError(t, err)
	assert.Equal(t, Answer{Path: "/media/a.png", Result: Unreadable, Status: http.StatusServiceUnavailable}, got.NotPages[0])

	s.route.Status = site.EnvironmentStatus{Status: site.StatusOffline}
	got, err = c.Check(ctx, actor, "marketing", "", []string{"/"})
	require.NoError(t, err)
	assert.Equal(t, Answer{Path: "/", Result: Offline, Status: http.StatusServiceUnavailable}, got.NotPages[0])
	assert.Contains(t, got.Note, "offline")

	s.route.Status = site.EnvironmentStatus{Status: site.StatusRedirect, RedirectTo: "https://status.example.com", KeepPath: true}
	got, err = c.Check(ctx, actor, "marketing", "", []string{"/a/"})
	require.NoError(t, err)
	assert.Equal(t, "https://status.example.com/a/", got.NotPages[0].Target)
	assert.Contains(t, got.Note, "redirects")

	s.route.Status = site.EnvironmentStatus{Status: site.StatusRedirect, RedirectTo: "::"}
	got, err = c.Check(ctx, actor, "marketing", "", []string{"/a/"})
	require.NoError(t, err)
	assert.Equal(t, Offline, got.NotPages[0].Result)
}

// TestCheck_Refusals: no routing, an empty or too long list, a site the caller
// cannot see, an environment it does not have, and one with nothing
// published.
func TestCheck_Refusals(t *testing.T) {
	ctx, actor := context.Background(), sitesvc.Actor{Email: owner}
	var refused *sitesvc.RefusedError

	_, err := (&Checker{}).Check(ctx, actor, "marketing", "", []string{"/"})
	require.ErrorAs(t, err, &refused)
	assert.Contains(t, refused.Msg, "serves no sites")

	c, s, _ := fixture()
	_, err = c.Check(ctx, actor, "marketing", "", []string{"", "# only a comment"})
	require.ErrorAs(t, err, &refused)
	assert.Contains(t, refused.Msg, "empty")

	many := make([]string, MaxPaths+1)
	for i := range many {
		many[i] = "/p"
	}
	_, err = c.Check(ctx, actor, "marketing", "", many)
	require.ErrorAs(t, err, &refused)
	assert.Contains(t, refused.Msg, "5001 paths")

	_, err = c.Check(ctx, sitesvc.Actor{Email: "stranger@example.com"}, "marketing", "", []string{"/"})
	require.ErrorIs(t, err, site.ErrNotFound)
	_, err = c.Check(ctx, actor, "nope", "", []string{"/"})
	require.ErrorIs(t, err, site.ErrNotFound)
	_, err = c.Check(ctx, actor, "marketing", "stage", []string{"/"})
	require.ErrorIs(t, err, site.ErrNoEnvironment)

	s.route.Release = nil
	_, err = c.Check(ctx, actor, "marketing", "", []string{"/"})
	require.ErrorAs(t, err, &refused)
	assert.Contains(t, refused.Msg, "serves nothing yet")
}
