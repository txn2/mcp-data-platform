package applistpage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// apps keeps the applications of the list, none with a part.
type apps struct {
	application.Store

	all  []application.Application
	fail error
}

func (s *apps) List(context.Context) ([]application.Application, error) { return s.all, s.fail }

func (s *apps) Get(_ context.Context, id string) (*application.Application, error) {
	for i := range s.all {
		if s.all[i].ID == id {
			cp := s.all[i]
			return &cp, nil
		}
	}
	return nil, application.ErrNotFound
}

func (*apps) Release(_ context.Context, _ string, n int) (*application.Release, error) {
	return &application.Release{Number: n}, nil
}

type world struct {
	cfg   Config
	mock  sqlmock.Sqlmock
	store *apps
	// asked is how many addresses each question for names held.
	asked []int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	w := &world{mock: mock, store: &apps{all: []application.Application{
		{ID: "app_a", Name: "alpha", OwnerEmail: "Zoe@example.com", CurrentRelease: 2, UpdatedAt: at.Add(3 * time.Hour)},
		{ID: "app_b", Name: "billing", OwnerEmail: "dana@example.com", Description: "Invoices", CurrentRelease: 5, UpdatedAt: at},
		{ID: "app_c", Name: "cargo", OwnerEmail: "sam@example.com", UpdatedAt: at.Add(time.Hour)},
	}}}
	w.cfg = Config{
		DB: db, Service: &appsvc.Service{Store: w.store},
		Actor: func(r *http.Request) *application.Actor {
			if r.Header.Get("Who") == "" {
				return nil
			}
			return &application.Actor{Email: r.Header.Get("Who")}
		},
		Names: func(_ context.Context, emails []string) (map[string]string, error) {
			w.asked = append(w.asked, len(emails))
			return map[string]string{"zoe@example.com": "Ann Zoe"}, nil
		},
	}
	linkfilter.InstallRows(func(context.Context, string, []string) (map[string]linkfilter.Row, error) {
		return map[string]linkfilter.Row{"billing": {
			Projects:   []project.Ref{{ID: "prj_1", Name: "Finance"}},
			Attributes: []linkfilter.RowAttribute{{Filter: "attr.team.region", Label: "Region", Values: []string{"North"}}},
		}}, nil
	})
	t.Cleanup(func() { linkfilter.InstallRows(nil) })
	return w
}

// list asks for the list; the last migration of billing failed in prod.
func (w *world) list(t *testing.T, query string) (out listed, names []string) {
	t.Helper()
	w.mock.ExpectQuery("FROM appdb_migration_events").WillReturnRows(sqlmock.NewRows([]string{"id", "env", "version"}).AddRow("app_b", "prod", 54))
	rec := w.get(t, "dana@example.com", query)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	names = make([]string, 0, len(out.Items))
	for _, r := range out.Items {
		names = append(names, r.Name)
	}
	return out, names
}

func (w *world) get(t *testing.T, who, query string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/application-list?"+query, http.NoBody)
	if who != "" {
		r.Header.Set("Who", who)
	}
	rec := httptest.NewRecorder()
	w.cfg.List(rec, r)
	return rec
}

func TestListRows(t *testing.T) {
	w := newWorld(t)
	out, names := w.list(t, "")
	assert.Equal(t, []string{"alpha", "billing", "cargo"}, names)
	assert.Equal(t, 3, out.Total)
	assert.Zero(t, out.Reading)
	assert.Equal(t, noteReleased, out.Items[0].Notes[0].Kind)
	assert.Equal(t, Note{Kind: noteFailed, Environment: "prod", Version: 54}, out.Items[1].Notes[0])
	assert.Equal(t, noteNothing, out.Items[2].Notes[0].Kind)
	assert.NotNil(t, out.Items[0].Projects)
	assert.NotNil(t, out.Items[0].Attributes)
	projects := out.Filters["project"]
	require.Len(t, projects, 2)
	for _, v := range projects {
		if v.Value == "prj_1" {
			assert.Equal(t, "Finance", v.Label, "a project is offered by its name")
		}
	}
}

func TestListFiltersAndOrders(t *testing.T) {
	w := newWorld(t)
	for query, want := range map[string][]string{
		"q=invoices":                {"billing"},
		"q=ann":                     {"alpha"},
		"q=example":                 {},
		"q=sam@example.com":         {"cargo"},
		"f.project=prj_1":           {"billing"},
		"f.project=none":            {"alpha", "cargo"},
		"f.owner=zoe@example.com":   {"alpha"},
		"f.status=failed_migration": {"billing"},
		"f.attention=yes":           {"billing"},
		"f.status=problems&f.status=blocked&f.status=failed_migration&f.status=migrations&f.status=unreleased": {"billing"},
		"f.owner=zoe@example.com&sort=-updated&per_page=5":                                                     {"alpha"},
		"f.attention=no":              {"alpha", "cargo"},
		"f.schema=yes":                {},
		"f.attr.team.region=North":    {"billing"},
		"f.attr.team.region=South":    {},
		"f.attr.team.gone=x":          {},
		"sort=-name":                  {"cargo", "billing", "alpha"},
		"sort=status":                 {"billing", "alpha", "cargo"},
		"sort=release":                {"cargo", "alpha", "billing"},
		"sort=updated":                {"billing", "cargo", "alpha"},
		"sort=owner":                  {"alpha", "billing", "cargo"},
		"sort=name&per_page=1&page=2": {"billing"},
	} {
		_, names := w.list(t, query)
		assert.Equal(t, want, names, query)
	}
}

func TestListRefusals(t *testing.T) {
	w := newWorld(t)
	assert.Equal(t, http.StatusUnauthorized, w.get(t, "", "").Code)
	w.mock.ExpectQuery("FROM appdb_migration_events").WillReturnRows(sqlmock.NewRows([]string{"id", "env", "version"}))
	assert.Equal(t, http.StatusBadRequest, w.get(t, "dana@example.com", "f.color=red").Code)
}

// The page says that it could not be read; it does not leave out what failed.
func TestListThatCannotBeRead(t *testing.T) {
	lost := errors.New("connection lost")
	for name, spoil := range map[string]func(*world){
		"applications": func(w *world) { w.store.fail = lost },
		"names": func(w *world) {
			w.cfg.Names = func(context.Context, []string) (map[string]string, error) { return nil, lost }
		},
		"projects": func(*world) {
			linkfilter.InstallRows(func(context.Context, string, []string) (map[string]linkfilter.Row, error) { return nil, lost })
		},
		"migrations": func(w *world) { w.mock.ExpectQuery("FROM appdb_migration_events").WillReturnError(lost) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			spoil(w)
			assert.Equal(t, http.StatusInternalServerError, w.get(t, "dana@example.com", "").Code)
		})
	}
}

func TestNamesAreAskedInParts(t *testing.T) {
	w := newWorld(t)
	w.store.all = nil
	for i := range namesAtOnce + 1 {
		w.store.all = append(w.store.all, application.Application{ID: fmt.Sprintf("app_%d", i), Name: fmt.Sprintf("a%d", i), OwnerEmail: fmt.Sprintf("p%d@example.com", i)})
	}
	out, _ := w.list(t, "")
	assert.Equal(t, namesAtOnce+1, out.Total)
	assert.Equal(t, []int{namesAtOnce, 1}, w.asked)
}

// A row whose status is read for the first time does not need attention yet;
// one whose status could not be read does.
func TestAttentionOfUnread(t *testing.T) {
	reading := Row{Notes: notesOf(applisting.Listed{CountsState: applisting.StateReading}, nil)}
	unknown := Row{Notes: notesOf(applisting.Listed{CountsState: applisting.StateFailed}, nil)}
	assert.False(t, reading.needsAttention())
	assert.True(t, unknown.needsAttention())
}
