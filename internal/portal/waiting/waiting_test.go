package waiting

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
)

var t0 = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

func fixed(kind string, entries ...Entry) Source {
	return From(kind, func(*http.Request, *access.User) ([]Entry, error) { return entries, nil })
}

func failing(kind string) Source {
	return From(kind, func(*http.Request, *access.User) ([]Entry, error) { return nil, errors.New("down") })
}

func get(t *testing.T, s *Service, user *access.User, query string) (*httptest.ResponseRecorder, Result) {
	t.Helper()
	mux := http.NewServeMux()
	s.Register(mux)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, Route+query, http.NoBody)
	if user != nil {
		req = req.WithContext(access.ContextWithUser(req.Context(), user))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var res Result
	if rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	}
	return rec, res
}

var lee = &access.User{UserID: "u1", Email: "lee@example.com"}

// TestList_NewestFirstAcrossSources holds the one list: every source's
// entries together, newest first, ties broken by kind and id so a page never
// reorders between two reads.
func TestList_NewestFirstAcrossSources(t *testing.T) {
	s := New()
	s.Add(
		fixed(KindFeedback, Entry{Kind: KindFeedback, ID: "th1", Since: t0}, Entry{Kind: KindFeedback, ID: "th2", Since: t0.Add(time.Hour)}),
		fixed(KindApproval, Entry{Kind: KindApproval, ID: "apr1", Since: t0.Add(30 * time.Minute)}),
		fixed(KindMention, Entry{Kind: KindMention, ID: "9", Since: t0}),
		nil, // a feature that has no source adds nothing
	)
	rec, res := get(t, s, lee, "")
	require.Equal(t, http.StatusOK, rec.Code)
	order := make([]string, 0, len(res.Data))
	for _, e := range res.Data {
		order = append(order, e.Kind+":"+e.ID)
	}
	assert.Equal(t, []string{"feedback:th2", "approval:apr1", "feedback:th1", "mention:9"}, order)
	assert.Equal(t, 4, res.Total)
	assert.Equal(t, []string{}, res.Unavailable, "an empty list is [], never null")
	assert.Equal(t, DefaultLimit, res.Limit)
}

// TestList_AFailedSourceIsNamedAndTheRestServed holds the partial answer.
func TestList_AFailedSourceIsNamedAndTheRestServed(t *testing.T) {
	s := New()
	s.Add(failing(KindInsight), fixed(KindFeedback, Entry{Kind: KindFeedback, ID: "th1", Since: t0}), failing(KindApproval))
	rec, res := get(t, s, lee, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, res.Data, 1)
	assert.Equal(t, 1, res.Total)
	assert.Equal(t, []string{KindApproval, KindInsight}, res.Unavailable)
}

// TestList_PagesAndBounds covers the page window, the limit's bounds and an
// offset past the end.
func TestList_PagesAndBounds(t *testing.T) {
	const n = 5
	entries := make([]Entry, 0, n)
	for i := range n {
		entries = append(entries, Entry{Kind: KindFeedback, ID: fmt.Sprintf("th%d", i), Since: t0.Add(time.Duration(i) * time.Minute)})
	}
	s := New()
	s.Add(fixed(KindFeedback, entries...))

	_, res := get(t, s, lee, "?limit=2&offset=1")
	assert.Equal(t, 5, res.Total)
	require.Len(t, res.Data, 2)
	assert.Equal(t, "th3", res.Data[0].ID)
	assert.Equal(t, "th2", res.Data[1].ID)

	_, res = get(t, s, lee, "?offset=9")
	assert.Equal(t, []Entry{}, res.Data)
	assert.Equal(t, 5, res.Total, "the count is the whole list's, whatever the page")

	_, res = get(t, s, lee, "?limit=9999&offset=-3")
	assert.Equal(t, MaxLimit, res.Limit)
	assert.Equal(t, 0, res.Offset)
	assert.Len(t, res.Data, 5)

	_, res = get(t, s, lee, "?limit=x")
	assert.Equal(t, DefaultLimit, res.Limit)
}

// TestList_ASourceIsCapped holds PerSource: a deployment-wide queue does not
// make the list unbounded.
func TestList_ASourceIsCapped(t *testing.T) {
	entries := make([]Entry, PerSource+7)
	for i := range entries {
		entries[i] = Entry{Kind: KindInsight, ID: fmt.Sprintf("i%03d", i), Since: t0}
	}
	s := New()
	s.Add(fixed(KindInsight, entries...))
	entriesGot, _ := s.List(httptest.NewRequestWithContext(t.Context(), http.MethodGet, Route, http.NoBody), lee)
	assert.Len(t, entriesGot, PerSource)
}

// TestServe_RefusesASignedOutCaller answers 401 with no user on the request.
func TestServe_RefusesASignedOutCaller(t *testing.T) {
	rec, _ := get(t, New(), nil, "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// TestNilService adds nothing and mounts nothing.
func TestNilService(t *testing.T) {
	var s *Service
	s.Add(fixed(KindFeedback))
	mux := http.NewServeMux()
	s.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, Route, http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestList_EachSourceIsHandedTheCaller holds that a source reads the person
// asking, never another.
func TestList_EachSourceIsHandedTheCaller(t *testing.T) {
	var seen string
	s := New()
	s.Add(From(KindMention, func(_ *http.Request, u *access.User) ([]Entry, error) {
		seen = u.Email
		return nil, nil
	}))
	rec, res := get(t, s, lee, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "lee@example.com", seen)
	assert.Equal(t, []Entry{}, res.Data)
	assert.Equal(t, KindMention, s.sources[0].Kind())
}
