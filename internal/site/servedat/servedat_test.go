package servedat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

var errDown = errors.New("down")

// someSites opens the environments in opens, "<site>/<environment>".
type someSites struct {
	sites            map[string]*site.Site
	opens            map[string]bool
	who              sitesvc.Actor
	findErr, openErr error
}

func (s *someSites) Find(_ context.Context, id string) (*site.Site, error) {
	if s.findErr != nil {
		return nil, s.findErr
	}
	if st := s.sites[id]; st != nil {
		return st, nil
	}
	return nil, site.ErrNotFound
}

func (s *someSites) OpenableEnvironments(_ context.Context, who sitesvc.Actor, st *site.Site) ([]site.Environment, error) {
	s.who = who
	out := []site.Environment{}
	for _, e := range st.Environments {
		if s.opens[st.Name+"/"+e.Name] {
			out = append(out, e)
		}
	}
	return out, s.openErr
}

func (*someSites) Address(_ context.Context, st *site.Site, env string) string {
	if env == "nowhere" {
		return ""
	}
	return "https://" + st.Name + "--" + env + ".pages.test"
}

func global(prefix, folder string, content bool) site.Mount {
	return site.Mount{Prefix: prefix, Scope: "global", Folder: folder, Content: content}
}

// TestPathsOn: a file answers under each folder that holds it, never where a
// longer prefix answers, never as a content record, and never from another
// library or a folder that only starts with the same letters.
func TestPathsOn(t *testing.T) {
	st := &site.Site{
		Media: []site.Mount{
			global("/media/", "harbor/media", false), global("/media/docs/", "harbor/other", false),
			global("/all/", "harbor", false), global("/news/", "harbor/news", true), global("/med/", "harbor/med", false),
		},
		Environments: []site.Environment{{Name: "dev"}, {Name: "prod", Media: []site.Mount{global("/media/", "elsewhere", false)}}},
	}
	at := func(env, scope, path, name string) []string {
		return pathsOn(st, env, &resource.Resource{Scope: resource.Scope(scope), Path: path, Filename: name})
	}
	assert.Equal(t, []string{"/media/team/a.png", "/all/media/team/a.png"}, at("dev", "global", "harbor/media/team", "a.png"))
	assert.Equal(t, []string{"/all/media/team/a.png"}, at("prod", "global", "harbor/media/team", "a.png"), "prod serves its own folder at /media/")
	assert.Equal(t, []string{"/all/media/docs/a.png"}, at("dev", "global", "harbor/media/docs", "a.png"), "/media/docs/ is another folder")
	assert.Equal(t, []string{"/all/news/posts/a.json"}, at("dev", "global", "harbor/news/posts", "a.json"), "a record is a page, not a file")
	assert.Empty(t, at("dev", "user", "harbor/media/team", "a.png"))
	assert.Empty(t, at("dev", "global", "elsewhere/x", "a.png"))
}

func finder(t *testing.T, sites Sites, ids ...string) *Finder {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	rows := sqlmock.NewRows([]string{"id", "name"})
	for _, id := range ids {
		rows.AddRow(id, id)
	}
	mock.ExpectQuery("FROM site_mounted_folders").WithArgs("global", "", `{"harbor","harbor/media"}`, maxSites+1).WillReturnRows(rows)
	return &Finder{DB: db, Sites: sites}
}

var (
	lobby  = &resource.Resource{ID: "r1", Scope: "global", Path: "harbor/media", Filename: "lobby front.png"}
	reader = &resource.Claims{Email: "pat@example.com", Personas: []string{"analyst"}, EmailUnverified: true}
)

func harbor(name string) *site.Site {
	return &site.Site{Name: name, Media: []site.Mount{global("/media/", "harbor/media", false)}, Environments: []site.Environment{
		{Name: "dev", Release: 2}, {Name: "nowhere", Release: 1}, {Name: "stage"}, {Name: "prod", Release: 1},
	}}
}

// TestOf: the environments the reader opens are given with their address, one
// they cannot open is only said to be there, and one with no release or no
// address answers nothing.
func TestOf(t *testing.T) {
	sites := &someSites{
		sites: map[string]*site.Site{"s1": harbor("harbor"), "s2": harbor("secret")},
		opens: map[string]bool{"harbor/dev": true, "harbor/nowhere": true, "harbor/prod": true},
	}
	got, err := finder(t, sites, "s1", "gone").Of(t.Context(), reader, lobby)
	require.NoError(t, err)
	assert.Equal(t, &Places{Addresses: []Place{
		{Site: "harbor", Environment: "dev", Address: "https://harbor--dev.pages.test/media/lobby%20front.png"},
		{Site: "harbor", Environment: "prod", Address: "https://harbor--prod.pages.test/media/lobby%20front.png"},
	}}, got)
	assert.Equal(t, "pat@example.com", sites.who.Email)
	assert.True(t, sites.who.EmailUnverified)

	got, err = finder(t, sites, "s2").Of(t.Context(), reader, lobby)
	require.NoError(t, err)
	assert.Equal(t, &Places{Addresses: []Place{}, Others: true}, got, "a site they cannot open is not named")

	many := make([]string, maxSites+1)
	for i := range many {
		many[i] = "gone"
	}
	got, err = finder(t, sites, many...).Of(t.Context(), reader, lobby)
	require.NoError(t, err)
	assert.True(t, got.Others)
}

func TestOf_Failures(t *testing.T) {
	for _, sites := range []*someSites{{findErr: errDown}, {sites: map[string]*site.Site{"s1": harbor("harbor")}, openErr: errDown}} {
		_, err := finder(t, sites, "s1").Of(t.Context(), reader, lobby)
		require.ErrorIs(t, err, errDown)
	}
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("FROM site_mounted_folders").WillReturnError(errDown)
	_, err = (&Finder{DB: db}).Of(t.Context(), reader, lobby)
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery("FROM site_mounted_folders").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("s1"))
	_, err = (&Finder{DB: db}).Of(t.Context(), reader, lobby)
	require.Error(t, err)
	mock.ExpectQuery("FROM site_mounted_folders").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("s1", "s1").RowError(0, errDown))
	_, err = (&Finder{DB: db}).Of(t.Context(), reader, lobby)
	require.ErrorIs(t, err, errDown)
}

type files struct {
	res *resource.Resource
	err error
}

func (f files) Get(context.Context, string) (*resource.Resource, error) { return f.res, f.err }

type found struct {
	places *Places
	err    error
}

func (f found) Of(context.Context, *resource.Claims, *resource.Resource) (*Places, error) {
	return f.places, f.err
}

// TestHandler: a file the caller may not read answers as one that is not there.
func TestHandler(t *testing.T) {
	mine := &resource.Resource{ID: "r1", Scope: resource.ScopeUser, ScopeID: "sub-pat"}
	pat := func(*http.Request) (*resource.Claims, error) { return &resource.Claims{Sub: "sub-pat"}, nil }
	sam := func(*http.Request) (*resource.Claims, error) { return &resource.Claims{Sub: "sub-sam"}, nil }
	for name, tt := range map[string]struct {
		files  files
		finder found
		claims func(*http.Request) (*resource.Claims, error)
		want   int
	}{
		"read":             {files{res: mine}, found{places: &Places{Addresses: []Place{}}}, pat, http.StatusOK},
		"someone else's":   {files{res: mine}, found{}, sam, http.StatusNotFound},
		"none":             {files{err: sql.ErrNoRows}, found{}, pat, http.StatusNotFound},
		"not signed in":    {files{}, found{}, func(*http.Request) (*resource.Claims, error) { return nil, errDown }, http.StatusUnauthorized},
		"refused":          {files{}, found{}, func(*http.Request) (*resource.Claims, error) { return nil, resource.ErrForbidden }, http.StatusForbidden},
		"files down":       {files{err: errDown}, found{}, pat, http.StatusInternalServerError},
		"addresses failed": {files{res: mine}, found{err: errDown}, pat, http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			Handler{Files: tt.files, Finder: tt.finder, Claims: tt.claims}.Register(mux)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/resources/r1/site-addresses", http.NoBody))
			assert.Equal(t, tt.want, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "down")
			if tt.want == http.StatusOK {
				var body map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
				assert.Equal(t, "[]", string(body["addresses"]), "an empty list is [] never null")
			}
		})
	}
}

// TestHolding: a file is served by a mount of its own folder and of each one
// above it, by whole names.
func TestHolding(t *testing.T) {
	assert.Equal(t, []string{"a", "a/b", "a/b/c"}, holding("a/b/c"))
	assert.Equal(t, []string{"media"}, holding("media"))
}
