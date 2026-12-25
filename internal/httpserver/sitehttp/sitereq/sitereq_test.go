package sitereq

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

func TestScope(t *testing.T) {
	w := sitetest.New()
	d := Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail}
	const at = "/api/v1/portal/sites/{site}"
	w.Mux.HandleFunc("GET "+at+"/open", func(rw http.ResponseWriter, r *http.Request) {
		if s, _, ok := d.Scope(rw, r); ok {
			assert.False(t, s.Sees("none"))
			WriteJSON(rw, http.StatusOK, s.Open)
		}
	})
	w.Mux.HandleFunc("GET "+at+"/managed", func(rw http.ResponseWriter, r *http.Request) {
		if s, _, ok := d.Managed(rw, r); ok {
			WriteJSON(rw, http.StatusOK, s.Sees(site.EnvDev))
		}
	})
	ctx := t.Context()
	assert.Empty(t, w.Refuses(ctx, "GET /managed"))
	_, body := w.Do(ctx, sitetest.Vi, http.MethodGet, "/open", nil)
	assert.JSONEq(t, `["prod"]`, body)
	status, _ := w.Do(ctx, sitetest.Joe, http.MethodGet, "/open", nil)
	assert.Equal(t, http.StatusNotFound, status)
	_, body = w.Do(ctx, sitetest.Mo, http.MethodGet, "/managed", nil)
	assert.JSONEq(t, `true`, body)
	w.Store.Err = errors.New("down")
	status, _ = w.Do(ctx, sitetest.Mo, http.MethodGet, "/open", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
}

func TestRefuseDecodeAndCheckText(t *testing.T) {
	d := Deps{Fail: sitetest.Fail}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader("{"))
	for want, err := range map[int]error{
		http.StatusBadRequest: &listquery.RefusedError{Msg: "sort"}, http.StatusConflict: &basedon.StaleError{By: "mo@example.com", At: time.Now()}, http.StatusForbidden: site.ErrNotAllowed,
	} {
		rec := httptest.NewRecorder()
		d.Refuse(rec, r, err)
		assert.Equal(t, want, rec.Code)
	}
	rec := httptest.NewRecorder()
	d.Refuse(rec, r, &sitedomain.TakenError{})
	assert.Equal(t, http.StatusConflict, rec.Code)
	rec = httptest.NewRecorder()
	assert.False(t, Decode(rec, r, &struct{}{}))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	require.NoError(t, CheckText("The note", strings.Repeat("é", 5), 5))
	assert.EqualError(t, CheckText("The note", strings.Repeat("é", 6), 5), "The note has 6 characters. It can have at most 5.")
}
