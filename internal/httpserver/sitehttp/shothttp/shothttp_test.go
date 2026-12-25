package shothttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/capturehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/siteshots"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

type renderer struct{}

func (renderer) Capture(_ context.Context, _ sitesvc.Actor, req sitecapture.Request) (*sitecapture.Result, error) {
	if req.Path == "/down" {
		return nil, errors.New("down")
	}
	return &sitecapture.Result{Path: req.Path, Image: []byte("png"), ContentType: "image/png"}, nil
}

func TestCaptures(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	w := sitetest.New()
	require.Equal(t, 1, w.Publish(t.Context(), "", map[string]string{"index.html": "1"}))
	Register(w.Mux, Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Shots: &siteshots.Service{Sites: w.Service, Capture: renderer{}, DB: db}})
	ctx := t.Context()
	do := func(method, path string, body any) (int, string) { return w.Do(ctx, sitetest.Jane, method, path, body) }
	report, err := json.Marshal(siteshots.Shot{Path: "/opening hours", Pictures: []siteshots.Picture{{Size: "phone", ContentType: "image/png"}, {Size: "desktop", ContentType: "image/jpeg"}}})
	require.NoError(t, err)
	kept := func() {
		mock.ExpectQuery("SELECT id").WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "created_at", "report"}).AddRow("shot_a", "dev", time.Now(), report))
	}
	for _, n := range []string{"0", "1"} {
		w.Objects.Put["sites/"+sitetest.ShopID+"/captures/shot_a/"+n] = []byte("picture " + n)
	}
	kept()
	_, body := do(http.MethodGet, "/captures", nil)
	assert.Contains(t, body, `"days":7`)
	for path, want := range map[string]string{"/captures/shot_a": `"until"`, "/captures/shot_a/pictures/2": "picture 1", "/captures/shot_a/download": "opening-hours-desktop-2.jpg"} {
		kept()
		status, body := do(http.MethodGet, path, nil)
		assert.Equal(t, http.StatusOK, status, body)
		assert.Contains(t, body, want)
	}
	for _, path := range []string{"/captures/shot_a/pictures/3", "/captures/shot_a/pictures/x"} {
		kept()
		status, _ := do(http.MethodGet, path, nil)
		assert.Equal(t, http.StatusNotFound, status, path)
	}
	delete(w.Objects.Put, "sites/"+sitetest.ShopID+"/captures/shot_a/1")
	kept()
	status, _ := do(http.MethodGet, "/captures/shot_a/download", nil)
	assert.Equal(t, http.StatusInternalServerError, status, "no .zip without one of its pictures")
	for _, path := range []string{"/captures", "/captures/shot_a", "/captures/shot_a/download", "/captures/shot_a/pictures/1"} {
		status, _ = do(http.MethodGet, path, nil)
		assert.Equal(t, http.StatusInternalServerError, status, path)
		status, _ = w.Do(ctx, sitetest.Joe, http.MethodGet, path, nil)
		assert.Equal(t, http.StatusNotFound, status, path)
	}
	mock.ExpectExec("UPDATE site_captures").WillReturnResult(sqlmock.NewResult(0, 1))
	status, _ = do(http.MethodDelete, "/captures/shot_a", nil)
	assert.Equal(t, http.StatusNoContent, status)
	mock.ExpectExec("UPDATE site_captures").WillReturnResult(sqlmock.NewResult(0, 0))
	status, body = do(http.MethodPost, "/captures/shot_a/restore", nil)
	assert.Equal(t, http.StatusNotFound, status)
	assert.Contains(t, body, "deleted after 7 days")

	status, body = do(http.MethodPost, "/environments/dev/captures", capturehttp.Body{Path: "/", Size: "phone"})
	assert.Equal(t, http.StatusAccepted, status, body)
	status, _ = do(http.MethodPost, "/environments/dev/captures", "{")
	assert.Equal(t, http.StatusBadRequest, status)
	status, _ = do(http.MethodPost, "/environments/dev/captures", capturehttp.Body{Path: "/", Size: "watch"})
	assert.GreaterOrEqual(t, status, 400)
	_, body = do(http.MethodGet, "/environments/dev/page-elements?path=/", nil)
	assert.Contains(t, body, `"elements":[]`)
	status, _ = do(http.MethodGet, "/environments/dev/page-elements?path=/down", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
	status, _ = w.Do(ctx, sitetest.Vi, http.MethodGet, "/environments/dev/page-elements?path=/", nil)
	assert.Equal(t, http.StatusNotFound, status, "dev is closed to them")
	assert.Equal(t, "start-phone.png", fileName(&siteshots.Shot{Path: "/", Pictures: []siteshots.Picture{{Size: "phone", ContentType: "image/png"}}}, 0))
}
