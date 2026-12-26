package releasehttp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitereleases"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
)

func newWorld(t *testing.T, exports bool) (*sitetest.World, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	w := sitetest.New()
	d := Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Objects: w.Objects, Bucket: "portal", Releases: &sitereleases.Service{
		DB: db, Store: w.Store, NextSweep: func(context.Context) (time.Time, error) { return time.Time{}, nil },
		Default: func(context.Context, *site.Site, *site.Environment) (int, error) { return 1, nil },
		Names:   func(context.Context, []string) (map[string]string, error) { return map[string]string{}, nil },
	}}
	if exports {
		d.Exports = &sitetool.Exports{Service: w.Service}
	}
	Register(w.Mux, d)
	for i, body := range []string{"1", "2"} {
		require.Equal(t, i+1, w.Publish(t.Context(), "", map[string]string{"index.html": body, "_redirects": "/a /b 301\n"}))
	}
	return w, mock
}

func TestReleases(t *testing.T) {
	w, mock := newWorld(t, true)
	ctx := t.Context()
	assert.Empty(t, w.Refuses(ctx, "GET /environments/dev/earlier", "GET /releases/1/changes/list", "GET /releases/1/files/list", "GET /releases/1/redirects/list", "GET /releases/1/gone", "GET /releases/1/download"))
	reads := func() {
		mock.ExpectQuery("SELECT to_release, environment").WillReturnRows(sqlmock.NewRows([]string{"to_release", "environment", "agent", "last"}))
		mock.ExpectQuery("array_agg").WillReturnRows(sqlmock.NewRows([]string{"release_number", "array_agg"}))
	}
	for _, c := range []struct {
		path, want string
		reads      bool
	}{
		{"/releases/list", `"total":2`, true},
		{"/releases/1/facts", `"position":2`, true},
		{"/releases/2/changes/list", `{"from":1,"to":2,`, false}, // published whole: against the one before
		{"/releases/1/changes/list", `{"from":0,"to":1,`, false},
		{"/releases/2/changes/list", `"change":"changed"`, false},
		{"/releases/2/changes/list?from=1", `"from":1`, false},
		{"/releases/2/files/list", `"total":1`, false},
		{"/releases/2/redirects/list", `"total":1`, false},
	} {
		if c.reads {
			reads()
		}
		status, body := w.Do(ctx, sitetest.Jane, http.MethodGet, c.path, nil)
		assert.Equal(t, http.StatusOK, status, body)
		assert.Contains(t, body, c.want, c.path)
	}
	reads()
	mock.ExpectQuery("SELECT to_release, MAX").WillReturnRows(sqlmock.NewRows([]string{"to_release", "at", "last"}).AddRow(1, time.Now(), 1))
	_, body := w.Do(ctx, sitetest.Jane, http.MethodGet, "/environments/dev/earlier?limit=900&offset=-1", nil)
	assert.Contains(t, body, `"files_back":1`)
	mock.ExpectQuery("SELECT f.release_id").WillReturnRows(sqlmock.NewRows([]string{"id", "there"}))
	_, body = w.Do(ctx, sitetest.Jane, http.MethodGet, "/releases/1/gone?path=old.html", nil)
	assert.Contains(t, body, `"last_in":0`)
	status, body := w.Do(ctx, sitetest.Jane, http.MethodGet, "/releases/1/download?source=true", nil)
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "index.html")

	for path, want := range map[string]int{
		"/releases/list?sort=none": http.StatusBadRequest, "/releases/x/facts": http.StatusBadRequest, "/releases/1/facts?sort=none": http.StatusBadRequest, "/releases/0/files/list": http.StatusBadRequest,
		"/releases/1/files/list?sort=none": http.StatusBadRequest, "/releases/1/changes/list?from=x": http.StatusBadRequest, "/releases/9/changes/list": http.StatusNotFound, "/releases/x/gone": http.StatusBadRequest,
		"/releases/x/download": http.StatusBadRequest, "/releases/9/download": http.StatusNotFound, "/environments/none/earlier": http.StatusNotFound, "/releases/x/redirects/list": http.StatusBadRequest,
	} {
		status, _ := w.Do(ctx, sitetest.Jane, http.MethodGet, path, nil)
		assert.Equal(t, want, status, path)
	}
}

func TestPicture(t *testing.T) {
	w, mock := newWorld(t, false)
	w.Objects.Put["tiles/a"] = []byte("png")
	get := func(query, key string) (int, string) {
		mock.ExpectQuery("SELECT ARRAY").WillReturnRows(sqlmock.NewRows([]string{"array"}).AddRow(key))
		return w.Do(t.Context(), sitetest.Vi, http.MethodGet, "/releases/1/picture"+query, nil)
	}
	status, _ := w.Do(t.Context(), sitetest.Vi, http.MethodGet, "/releases/1/picture?environment=dev", nil)
	assert.Equal(t, http.StatusNotFound, status, "dev is closed to them")
	status, body := get("?environment=prod", "{tiles/a}")
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, "png", body)
	for _, key := range []string{"{}", "{tiles/gone}"} {
		status, _ = get("?environment=prod", key)
		assert.Equal(t, http.StatusNotFound, status, key)
	}
	status, _ = w.Do(t.Context(), sitetest.Jane, http.MethodGet, "/releases/1/download", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, status, "no storage")
}
