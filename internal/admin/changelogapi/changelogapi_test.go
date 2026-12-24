package changelogapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/configstore"
)

type fakeStore struct {
	entries []configstore.ChangelogEntry
	err     error
	asked   []configstore.ChangelogQuery
}

func (f *fakeStore) Changelog(_ context.Context, q configstore.ChangelogQuery) ([]configstore.ChangelogEntry, int, error) {
	f.asked = append(f.asked, q)
	return f.entries, 137, f.err
}

func get(t *testing.T, s *fakeStore, query string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, s)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/config/changelog"+query, http.NoBody))
	return w
}

func TestList_AsksForThePageRequested(t *testing.T) {
	for query, want := range map[string]configstore.ChangelogQuery{
		"":                               {Limit: 50},
		"?limit=25&offset=50":            {Limit: 25, Offset: 50},
		"?limit=0":                       {Limit: 50},
		"?limit=-3&offset=-1":            {Limit: 50},
		"?limit=100000000":               {Limit: 200},
		"?limit=200&offset=400":          {Limit: 200, Offset: 400},
		"?kind=persona&limit=5&offset=5": {Kind: "persona", Limit: 5, Offset: 5},
	} {
		s := &fakeStore{}
		require.Equal(t, http.StatusOK, get(t, s, query).Code, query)
		assert.Equal(t, []configstore.ChangelogQuery{want}, s.asked, query)
	}
}

func TestList_AnswersEntriesAndTheTotal(t *testing.T) {
	w := get(t, &fakeStore{entries: []configstore.ChangelogEntry{{ID: 1, Kind: "setting", Key: "smtp", Action: "update", Fields: []string{"host"}}}}, "")
	var got List
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, 137, got.Total)
	require.Len(t, got.Entries, 1)
	assert.Equal(t, []string{"host"}, got.Entries[0].Fields)

	assert.Contains(t, get(t, &fakeStore{}, "").Body.String(), `"entries":[]`)
}

func TestList_Refusals(t *testing.T) {
	s := &fakeStore{}
	w := get(t, s, "?kind=personas")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "platform, setting, connection, persona")
	assert.Empty(t, s.asked, "an unknown kind reads nothing")

	w = get(t, &fakeStore{err: errors.New("dsn postgres://secret")}, "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}
