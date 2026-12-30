package tilehttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile"
)

const stage = "stage"

type objects map[string]string

func (o objects) GetObject(_ context.Context, _, key string) (body []byte, contentType string, err error) {
	if b, ok := o[key]; ok {
		return []byte(b), "image/png", nil
	}
	return nil, "", errors.New("connection refused")
}

// world is one site, dev on release 4, stage and prod on release 3, asked for by
// someone who sees the environments in sees.
type world struct {
	deps    Deps
	mock    sqlmock.Sqlmock
	site    *site.Site
	sees    map[string]bool
	manages bool
	draws   bool
	noted   []string
}

func newWorld(t *testing.T, stored objects) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	tiles := sitetile.NewStore(db)
	w := &world{
		mock: mock, manages: true, draws: true, sees: map[string]bool{site.EnvDev: true, stage: true, site.EnvProd: true},
		site: &site.Site{ID: "s1", Name: "web", Environments: []site.Environment{{Name: site.EnvDev, Release: 4}, {Name: stage, Release: 3}, {Name: site.EnvProd, Release: 3}}},
	}
	w.deps = Deps{
		Look: func(_ http.ResponseWriter, r *http.Request) (*Looked, *http.Request, bool) {
			return &Looked{
				Site: w.site, Sees: func(e string) bool { return w.sees[e] }, Manages: w.manages,
				Record: func(_ context.Context, e string, err error) {
					w.noted = append(w.noted, e)
					if err != nil {
						w.noted = append(w.noted, err.Error())
					}
				},
			}, r, true
		},
		Fail: func(rw http.ResponseWriter, _ *http.Request, err error) {
			switch {
			case errors.Is(err, site.ErrNoEnvironment):
				rw.WriteHeader(http.StatusNotFound)
			case errors.Is(err, site.ErrNotAllowed):
				rw.WriteHeader(http.StatusForbidden)
			default:
				rw.WriteHeader(http.StatusInternalServerError)
			}
		},
		Tiles: func() *sitetile.Store { return tiles }, Objects: stored, Bucket: "portal", Draws: func() bool { return w.draws },
	}
	return w
}

func (w *world) ask(method, environment string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	Register(mux, w.deps)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, "/api/v1/portal/sites/web/environments/"+environment+"/tile", http.NoBody))
	return rec
}

func (w *world) stored(rows ...[]any) {
	out := sqlmock.NewRows([]string{"environment", "drawn_release", "tile_key"})
	for _, r := range rows {
		out.AddRow(r[0], r[1], r[2])
	}
	w.mock.ExpectQuery(regexp.QuoteMeta("SELECT environment, drawn_release, tile_key FROM site_tiles")).WillReturnRows(out)
}

// An environment that has no picture yet shows the one another environment has
// of the same release (#3706), its own once it has one, and never the picture of
// an environment the caller may not open or of another release.
func TestTile_ThePictureOfTheSameReleaseElsewhere(t *testing.T) {
	w := newWorld(t, objects{"dev4": "DEV4", "stage3": "STAGE3", "prod3": "PROD3"})
	w.stored([]any{site.EnvDev, 4, "dev4"}, []any{stage, 3, "stage3"})
	rec := w.ask(http.MethodGet, site.EnvProd)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "STAGE3", rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))

	w.stored([]any{stage, 3, "stage3"}, []any{site.EnvProd, 3, "prod3"})
	assert.Equal(t, "PROD3", w.ask(http.MethodGet, site.EnvProd).Body.String(), "its own comes first")

	w.sees = map[string]bool{site.EnvProd: true}
	w.stored([]any{stage, 3, "stage3"})
	assert.Equal(t, http.StatusNotFound, w.ask(http.MethodGet, site.EnvProd).Code, "not from an environment the caller may not open")
	assert.Equal(t, http.StatusNotFound, w.ask(http.MethodGet, stage).Code)

	w.sees[site.EnvDev] = true
	w.stored([]any{stage, 3, "stage3"}, []any{site.EnvProd, 3, "prod3"})
	assert.Equal(t, http.StatusNotFound, w.ask(http.MethodGet, site.EnvDev).Code, "never the picture of another release")

	w.mock.ExpectQuery("SELECT environment").WillReturnError(errors.New("db down"))
	assert.Equal(t, http.StatusNotFound, w.ask(http.MethodGet, site.EnvProd).Code)
	require.NoError(t, w.mock.ExpectationsWereMet())
}

// A new picture is asked for by whoever manages the site, for an environment
// that shows a release, where something draws; each request is recorded.
func TestAsk(t *testing.T) {
	w := newWorld(t, nil)
	insert := func() *sqlmock.ExpectedExec {
		return w.mock.ExpectExec("INSERT INTO site_tiles").WithArgs("s1", site.EnvProd)
	}
	insert().WillReturnResult(sqlmock.NewResult(0, 1))
	assert.Equal(t, http.StatusNoContent, w.ask(http.MethodPost, site.EnvProd).Code)
	insert().WillReturnError(errors.New("db down"))
	assert.Equal(t, http.StatusInternalServerError, w.ask(http.MethodPost, site.EnvProd).Code)
	require.Len(t, w.noted, 3)
	assert.Equal(t, []string{site.EnvProd, site.EnvProd}, w.noted[:2])
	assert.Contains(t, w.noted[2], "db down")

	assert.Equal(t, http.StatusNotFound, w.ask(http.MethodPost, "qa").Code)
	w.site.Environments[2].Status = site.StatusOffline
	rec := w.ask(http.MethodPost, site.EnvProd)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "not online with a release")
	w.site.Environments[2].Status = ""
	w.draws = false
	rec = w.ask(http.MethodPost, site.EnvProd)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "no renderer running")
	w.manages = false
	assert.Equal(t, http.StatusForbidden, w.ask(http.MethodPost, site.EnvProd).Code)
	w.sees[site.EnvProd] = false
	assert.Equal(t, http.StatusNotFound, w.ask(http.MethodPost, site.EnvProd).Code, "one they may not open is not said to exist")
	require.NoError(t, w.mock.ExpectationsWereMet())
}
