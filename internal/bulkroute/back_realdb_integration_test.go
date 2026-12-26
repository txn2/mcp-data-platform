//go:build integration

package bulkroute

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

// labels is a store of labels whose routes can be made to answer a status.
type labels struct {
	mu     sync.Mutex
	values map[string]string
	answer map[string]int // by path, once each
	calls  []string
}

func (l *labels) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, r.URL.Path)
	if status, ok := l.answer[r.URL.Path]; ok {
		w.WriteHeader(status)
		return
	}
	id, to := r.URL.Path[1:2], r.URL.Path[3:]
	l.values[id] = to
}

func (l *labels) now(_ context.Context, ids []string) (map[string]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]string{}
	for _, id := range ids {
		out[id] = l.values[id]
	}
	return out, nil
}

// A bulk change is taken back item by item. Items that failed for a reason
// that passes can be taken back again with the same id, only those and only
// with what they still need; the answer counts the ones that stay.
func TestRealDB_ABulkChangeIsTakenBack(t *testing.T) {
	db := testdb.New(t)
	l := &labels{values: map[string]string{}, answer: map[string]int{}}
	steps := undo.New(db)
	u := Undoer{Steps: steps, DB: db, Kind: "bulk.label", Path: "/bulk", Routes: l, Now: l.now}
	u.Register()
	mux := http.NewServeMux()
	steps.Mount(mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(*http.Request) string { return "ann@example.com" }})
	put := func(id, to string) Call { return Call{Method: http.MethodPut, Path: "/" + id + "/" + to} }
	keep := func(ids ...string) string {
		var items []Back
		for _, id := range ids {
			l.values[id] = "new"
			items = append(items, Back{ID: id, Calls: []Call{put(id, "first"), put(id, "old")}})
		}
		l.calls = nil
		ticket := u.Keep(context.Background(), "ann@example.com", items)
		require.NotNil(t, ticket)
		return ticket.ID
	}
	take := func(id string) (int, undo.Answer) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/undo/"+id, http.NoBody))
		var out undo.Answer
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	id := keep("a", "b")
	code, out := take(id)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, undo.Answer{Status: "ok"}, out)
	assert.Equal(t, map[string]string{"a": "old", "b": "old"}, l.values)
	assert.Less(t, slices.Index(l.calls, "/a/first"), slices.Index(l.calls, "/a/old"), "the calls of one item go in their order")

	id = keep("a", "b", "c", "d")
	l.values["d"] = "someone else's"
	l.answer = map[string]int{"/b/old": http.StatusBadGateway, "/c/first": http.StatusForbidden}
	code, out = take(id)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, undo.Answer{Status: "ok", NotRestored: 3, Again: true}, out)
	assert.Equal(t, map[string]string{"a": "old", "b": "first", "c": "new", "d": "someone else's"}, l.values)
	l.answer, l.calls = nil, nil
	code, out = take(id)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, undo.Answer{Status: "ok"}, out)
	assert.Equal(t, []string{"/b/old"}, l.calls)
	code, _ = take(id)
	assert.Equal(t, http.StatusNotFound, code, "once all is back the step is used")

	id = keep("a", "b")
	l.answer = map[string]int{"/a/first": http.StatusForbidden}
	_, out = take(id)
	assert.Equal(t, undo.Answer{Status: "ok", NotRestored: 1}, out)

	id = keep("a")
	l.answer = map[string]int{"/a/first": http.StatusUnprocessableEntity}
	code, _ = take(id)
	assert.Equal(t, http.StatusConflict, code, "nothing goes back when every route refuses")

	// Somebody who may not open the items any more is told so, and takes the
	// change back once they may.
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		id = keep("a", "b")
		l.answer = map[string]int{"/a/first": status, "/b/first": status}
		code, _ = take(id)
		assert.Equal(t, http.StatusForbidden, code, status)
		assert.Equal(t, "new", l.values["a"])
		l.answer = nil
		code, _ = take(id)
		assert.Equal(t, http.StatusOK, code, status)
		assert.Equal(t, "old", l.values["b"])
	}
}
