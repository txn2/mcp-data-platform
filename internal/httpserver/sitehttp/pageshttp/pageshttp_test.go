package pageshttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/sitemounts"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

func newDeps(t *testing.T) (*sitetest.World, Deps, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	w := sitetest.New()
	off := false
	cfg := siteconfig.Config{}
	cfg.Traffic.Enabled = &off
	return w, Deps{
		Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail,
		Runtime: &sitewire.Runtime{
			Service: w.Service, Store: sitestore.New(db), Live: siteconfig.NewLive(cfg), TrafficStore: &sitetraffic.Store{DB: db},
			Domains: &sitedomain.Service{}, Undo: &siteundo.Service{}, Folders: &sitemounts.Service{},
		},
		DB: db, Steps: undo.New(db),
		Undoer: func(ctx context.Context) (context.Context, sitesvc.Actor, bool) { return ctx, sitesvc.Actor{}, false },
	}, mock
}

func TestRegister(t *testing.T) {
	w, d, _ := newDeps(t)
	Register(w.Mux, d)
	const one = "/api/v1/portal/sites/shop"
	for _, route := range [][2]string{
		{"GET", "/api/v1/portal/sites/list"},
		{"GET", one + "/history/list"},
		{"GET", one + "/facts"},
		{"GET", one + "/access/list"},
		{"GET", one + "/traffic/figures"},
		{"GET", one + "/releases/list"},
		{"GET", one + "/files/folder"},
		{"POST", one + "/addresses/redirects"},
		{"GET", one + "/sources/connections"},
		{"GET", one + "/folders"},
		{"GET", one + "/domains/list"},
		{"GET", one + "/requests"},
		{"GET", one + "/captures"},
	} {
		_, pattern := w.Mux.Handler(httptest.NewRequestWithContext(t.Context(), route[0], route[1], http.NoBody))
		assert.NotEmpty(t, pattern, "%s %s", route[0], route[1])
	}
	assert.NotNil(t, d.Runtime.Domains.Keep)
	assert.NotNil(t, d.Runtime.Undo.Keep)
	assert.NotNil(t, d.ops())

	d.Runtime.Domains = nil
	empty := http.NewServeMux()
	Register(empty, d)
	_, pattern := empty.Handler(httptest.NewRequestWithContext(t.Context(), http.MethodGet, one+"/facts", http.NoBody))
	assert.Empty(t, pattern, "a deployment with no database has none of the pages")
}

// A change is taken back only for somebody who is signed in.
func TestUndoable(t *testing.T) {
	_, d, mock := newDeps(t)
	d.undoable()
	for _, kind := range []string{siteundo.Kind, sitedomain.UndoKind} {
		mock.ExpectQuery("SELECT kind, subject, before FROM undo_steps").
			WillReturnRows(sqlmock.NewRows([]string{"kind", "subject", "before"}).AddRow(kind, sitetest.ShopID, []byte(`{}`)))
		require.ErrorIs(t, undotest.TakeOn(t.Context(), d.Steps, "step_1", "jane@example.com"), undo.ErrNotAllowed, kind)
	}
	require.NoError(t, mock.ExpectationsWereMet())

	d.Steps = nil
	d.Runtime.Domains.Keep = nil
	d.undoable()
	assert.Nil(t, d.Runtime.Domains.Keep, "nothing keeps a step here")
}

func TestInternalPeople(t *testing.T) {
	_, d, _ := newDeps(t)
	d.Directory = func(context.Context) ([]roster.Person, error) {
		return []roster.Person{
			{Email: "jane@example.com", Personas: []string{"analyst"}},
			{Email: "mo@example.com", Personas: []string{"analyst"}},
			{Email: "vi@client.example", Personas: []string{"guest"}, Out: true},
			{Email: "new@example.com"},
		}, nil
	}
	n, err := d.internalPeople(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	d.Directory = func(context.Context) ([]roster.Person, error) { return nil, errors.New("down") }
	_, err = d.internalPeople(t.Context())
	assert.Error(t, err)
}

func TestLister_Traffic(t *testing.T) {
	_, d, mock := newDeps(t)
	l := d.lister()
	got, err := l.Traffic(t.Context(), sitetraffic.KindSite, time.Now())
	require.NoError(t, err)
	assert.Nil(t, got, "nothing is read where traffic is not recorded")
	d.Runtime.Live.Set(siteconfig.Config{})
	mock.ExpectQuery("GROUP BY subject").WillReturnError(errors.New("down"))
	_, err = l.Traffic(t.Context(), sitetraffic.KindSite, time.Now())
	assert.Error(t, err)
}
