package historyhttp

import (
	"net/http"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitehistory"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

func TestHistory(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	w := sitetest.New()
	d := Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, History: &sitehistory.Store{DB: db}}
	Register(w.Mux, d)
	for query, want := range map[string]int{"?sort=none": http.StatusBadRequest, "": http.StatusInternalServerError} {
		status, _ := w.Do(t.Context(), sitetest.Vi, http.MethodGet, "/history/list"+query, nil)
		assert.Equal(t, want, status, query)
	}
	status, _ := w.Do(t.Context(), sitetest.Joe, http.MethodGet, "/history/list", nil)
	assert.Equal(t, http.StatusNotFound, status)

	entries := []sitehistory.Entry{{Subject: "prj_a", SubjectKind: site.SubjectTeam}, {Subject: "jo@example.com", SubjectKind: "person"}}
	d.name(t.Context(), sitetest.Jane, w.Site(), entries)
	assert.Empty(t, entries[0].Subject, "a project the reader does not see is not told, its id neither")
	assert.Equal(t, "jo@example.com", entries[1].Subject)
}
