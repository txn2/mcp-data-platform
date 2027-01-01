package apppages

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	owner    = "dana@example.com"
	stranger = "sam@example.com"
	shopPath = "/api/v1/portal/applications/shop"
)

var errLost = errors.New("connection lost")

// apps keeps one application and its releases. What a page does not read is
// left to the embedded nil, so that a new read shows itself.
type apps struct {
	application.Store

	app      *application.Application
	releases map[int]*application.Release
}

func (s *apps) GetByName(_ context.Context, name string) (*application.Application, error) {
	if name != s.app.Name {
		return nil, application.ErrNotFound
	}
	cp := *s.app
	return &cp, nil
}

func (s *apps) Get(ctx context.Context, id string) (*application.Application, error) {
	if id != s.app.ID {
		return nil, application.ErrNotFound
	}
	return s.GetByName(ctx, s.app.Name)
}

func (s *apps) Release(_ context.Context, _ string, n int) (*application.Release, error) {
	if r := s.releases[n]; r != nil {
		return r, nil
	}
	return nil, application.ErrNoRelease
}

func (*apps) RunRoleOf(context.Context, string) (*application.RunRole, error) {
	return nil, application.ErrNoRunRole
}

func (*apps) RunRoleIn(context.Context, string, string) (*application.RunRole, error) {
	return nil, application.ErrNoRunRole
}

// variables keeps the variables as the table does, one row for each
// environment.
type variables struct {
	application.EnvironmentStore

	rows []application.Variable
	fail error
}

func (v *variables) Variables(context.Context, string) ([]application.Variable, error) {
	return slices.Clone(v.rows), v.fail
}

func (v *variables) SaveVariable(_ context.Context, _ string, c application.VariableChange) error {
	v.rows = slices.DeleteFunc(v.rows, func(r application.Variable) bool {
		_, set := c.Set[r.Environment]
		return r.Name == c.Name && (set || slices.Contains(c.Remove, r.Environment))
	})
	for env, value := range c.Set {
		v.rows = append(v.rows, application.Variable{Name: c.Name, Environment: env, Value: value, UpdatedBy: c.By})
	}
	return nil
}

// schema says that each migration up to the one asked would be applied.
type schema struct{ err error }

func (s *schema) WouldApply(_ context.Context, _ appschema.Target, upTo int) ([]appschema.Named, error) {
	return []appschema.Named{{Version: min(upTo, 7), Name: "add_notes"}}, s.err
}

func (s *schema) WouldRevert(_ context.Context, _ appschema.Target, back appschema.Back) (*appschema.WouldRevert, error) {
	return &appschema.WouldRevert{Revert: []appschema.Named{{Version: back.From, Name: "add_notes"}}}, s.err
}

type audit struct{ events []middleware.AuditEvent }

func (a *audit) Log(_ context.Context, e middleware.AuditEvent) error {
	a.events = append(a.events, e)
	return nil
}

type world struct {
	mux    *http.ServeMux
	mock   sqlmock.Sqlmock
	store  *apps
	vars   *variables
	schema *schema
	audit  *audit
	// service is the one the pages ask.
	service *appsvc.Service
}

// newWorld is the pages over the application shop: dev runs release 3 in a
// schema of its own and prod release 2. The header Who names the caller, and
// admin@example.com is an administrator.
func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	w := &world{mux: http.NewServeMux(), mock: mock, vars: &variables{}, schema: &schema{}, audit: &audit{}}
	script := func(v int) []application.Pin {
		return []application.Pin{{Kind: application.KindScript, PartID: "s1", Version: v}}
	}
	w.store = &apps{
		app: &application.Application{
			ID: "app_1", Name: "shop", OwnerEmail: owner, Connection: "orders", Schema: "shop", CurrentRelease: 3,
			Environments: []application.Environment{{Name: "dev", Release: 3, Schema: "shop_dev"}, {Name: "prod", Release: 2}},
		},
		releases: map[int]*application.Release{
			1: {Number: 1, Pins: script(1), MigrationVersion: 4}, 2: {Number: 2, Pins: script(2), MigrationVersion: 5}, 3: {Number: 3, Pins: script(3), MigrationVersion: 6},
		},
	}
	w.service = &appsvc.Service{Store: w.store, Environments: w.vars}
	cfg := Config{
		DB: db, Service: w.service, Schema: w.schema, Audit: w.audit,
		Actor: func(r *http.Request) *application.Actor {
			who := r.Header.Get("Who")
			if who == "" {
				return nil
			}
			return &application.Actor{Email: who, Admin: strings.HasPrefix(who, "admin@")}
		},
		NameHeld: func(_ context.Context, name string) (app, site bool, err error) {
			if name == "broken" {
				return false, false, errLost
			}
			return name == "shop", name == "web", nil
		},
		Names:   func(context.Context, []string) (map[string]string, error) { return map[string]string{}, nil },
		Reaches: func(context.Context, application.Actor) []string { return []string{"supplier"} },
		Origins: func(_ context.Context, a *application.Application, env string) []string {
			return []string{"https://" + a.Name + "--" + env + ".pages.example.com"}
		},
	}
	Mount(w.mux, func(h http.Handler) http.Handler { return h }, cfg)
	return w
}

// ask sends a request as who and reads its answer into out.
func (w *world) ask(t *testing.T, who, call, body string, out any) (status int, text string) {
	t.Helper()
	method, path, _ := strings.Cut(call, " ")
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if who != "" {
		r.Header.Set("Who", who)
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	if out != nil {
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), out))
	}
	return rec.Code, rec.Body.String()
}

// counted expects the statements that count a list: how many match with its
// filters, and how many once more for each that is chosen and without any.
func (w *world) counted(numbers ...int) {
	for i, n := range numbers {
		if i == len(numbers)-1 && i > 0 {
			w.mock.ExpectQuery(`^SELECT count\(\*\) FROM`).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(n))
			continue
		}
		w.mock.ExpectQuery(`GROUPING SETS`).WillReturnRows(sqlmock.NewRows([]string{"part", "value", "n"}).AddRow(-1, "", n))
	}
}
