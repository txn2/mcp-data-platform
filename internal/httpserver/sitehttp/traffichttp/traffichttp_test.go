package traffichttp

import (
	"net/http"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

func TestFigures(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	w := sitetest.New()
	Register(w.Mux, Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Store: &sitetraffic.Store{DB: db}, Recording: func() bool { return true }})
	mock.ExpectQuery("date_bin").WithArgs(sitetest.ShopID, `{"prod"}`, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"at"}))
	mock.ExpectQuery("SELECT 'before'").WillReturnRows(sqlmock.NewRows([]string{"before"}))
	mock.ExpectQuery("SELECT MIN").WillReturnRows(sqlmock.NewRows([]string{"min"}).AddRow(nil))
	status, body := w.Do(t.Context(), sitetest.Vi, http.MethodGet, "/traffic/figures", nil)
	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, body, `"range":"24h"`)
	assert.Contains(t, body, `"recording":true`)
	for query, want := range map[string]int{
		"?environment=dev": http.StatusNotFound, "?range=2h": http.StatusBadRequest, "?tz=Nowhere/None": http.StatusBadRequest, "?from=2026-01-02": http.StatusBadRequest, "?range=1h": http.StatusInternalServerError,
	} {
		status, _ = w.Do(t.Context(), sitetest.Vi, http.MethodGet, "/traffic/figures"+query, nil)
		assert.Equal(t, want, status, query)
	}
	status, _ = w.Do(t.Context(), sitetest.Joe, http.MethodGet, "/traffic/figures", nil)
	assert.Equal(t, http.StatusNotFound, status)
}
