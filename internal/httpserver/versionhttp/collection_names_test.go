package versionhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The names of the groups are for everybody; how many prompts one holds is
// only told of those the caller sees (#3426).
func TestPortalListCollections_CountsWhatTheCallerSees(t *testing.T) {
	deps, cols := collectionFixture()
	cols.cols["col-1"].PromptCount = 9
	seen := map[string]int{"col-1": 2}
	var failed error
	deps.VisibleCounts = func(*http.Request) (map[string]int, error) { return seen, failed }
	mux := newTestMux(t, asUser(deps, "mike@example.com", false))
	count := func() int {
		rec := doReq(t, mux, http.MethodGet, "/api/v1/portal/prompt-collections")
		require.Equal(t, http.StatusOK, rec.Code)
		var out collectionListResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.Len(t, out.Data, 1)
		return out.Data[0].PromptCount
	}
	assert.Equal(t, 2, count())
	seen = nil
	assert.Zero(t, count(), "a group whose prompts the caller does not see holds none")

	failed = errors.New("down")
	rec := doReq(t, mux, http.MethodGet, "/api/v1/portal/prompt-collections")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "down")
	cols.listErr = failed
	assert.Equal(t, http.StatusInternalServerError, doReq(t, mux, http.MethodGet, "/api/v1/portal/prompt-collections").Code)
}

func TestCollectionNameAvailable(t *testing.T) {
	deps, cols := collectionFixture()
	mux := newTestMux(t, asUser(deps, "mike@example.com", false))
	ask := func(name, id string) nameAvailable {
		rec := doReq(t, mux, http.MethodGet, "/api/v1/portal/prompt-collections/name-available?name="+url.QueryEscape(name)+"&id="+id)
		require.Equal(t, http.StatusOK, rec.Code)
		var out nameAvailable
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		return out
	}
	assert.Equal(t, nameAvailable{Available: true}, ask("Stock", ""))
	assert.Equal(t, nameAvailable{Reason: "A collection with this name already exists. Enter another name."}, ask(" sales ", ""))
	assert.True(t, ask("Sales", "col-1").Available, "a group may keep its name")
	empty := ask("  ", "")
	assert.False(t, empty.Available)
	assert.NotEmpty(t, empty.Reason)

	cols.listErr = errors.New("down")
	assert.Equal(t, http.StatusInternalServerError, doReq(t, mux, http.MethodGet, "/api/v1/portal/prompt-collections/name-available?name=Stock").Code)
}
