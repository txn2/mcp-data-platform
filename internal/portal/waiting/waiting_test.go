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
	return From(kind, func(*http.Request, *access.User, int) (Found, error) {
		return Found{Entries: entries, Total: len(entries)}, nil
	})
}

func failing(kind string) Source {
	return From(kind, func(*http.Request, *access.User, int) (Found, error) { return Found{}, errors.New("down") })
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
	s.Add(failing(KindValidation), fixed(KindFeedback, Entry{Kind: KindFeedback, ID: "th1", Since: t0}), failing(KindApproval))
	rec, res := get(t, s, lee, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, res.Data, 1)
	assert.Equal(t, 1, res.Total)
	assert.Equal(t, []string{KindApproval, KindValidation}, res.Unavailable)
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

// TestList_CountsEveryKindBeyondThePage holds the numbers (#3306): a source
// is asked for no more entries than the page needs and still counts them all,
// and one kind's entries are listed without changing the numbers.
func TestList_CountsEveryKindBeyondThePage(t *testing.T) {
	var asked int
	s := New()
	s.Add(
		From(KindValidation, func(_ *http.Request, _ *access.User, most int) (Found, error) {
			asked = most
			out := Found{Total: 240}
			for i := range most {
				out.Entries = append(out.Entries, Entry{Kind: KindValidation, ID: fmt.Sprintf("i%03d", i), Since: t0})
			}
			return out, nil
		}),
		fixed(KindMention, Entry{Kind: KindMention, ID: "9", Since: t0.Add(-time.Hour)}),
		fixed(KindFeedback),
	)
	_, res := get(t, s, lee, "?limit=50&offset=200")
	assert.Equal(t, 250, asked)
	assert.Equal(t, 241, res.Total)
	assert.Equal(t, map[string]int{KindValidation: 240, KindMention: 1}, res.Kinds)
	require.NotEmpty(t, res.Data)
	assert.Equal(t, "i200", res.Data[0].ID)

	_, res = get(t, s, lee, "?kind=mention")
	require.Len(t, res.Data, 1)
	assert.Equal(t, KindMention, res.Data[0].Kind)
	assert.Equal(t, 241, res.Total)
}

// Several kinds count and name those alone, and a source that was left out is
// not read (#3655).
func TestList_SeveralKindsLeaveTheOthersOut(t *testing.T) {
	s := New()
	s.Add(
		From(KindValidation, func(*http.Request, *access.User, int) (Found, error) {
			t.Error("a kind that was not chosen was read")
			return Found{}, nil
		}),
		failing(KindApproval),
		fixed(KindMention, Entry{Kind: KindMention, ID: "9", Since: t0}),
		fixed(KindFeedback, Entry{Kind: KindFeedback, ID: "a", Since: t0.Add(time.Hour)}, Entry{Kind: KindFeedback, ID: "b", Since: t0.Add(-time.Hour)}),
	)
	_, res := get(t, s, lee, "?kind=feedback&kind=mention&limit=1")
	require.Len(t, res.Data, 1)
	assert.Equal(t, "a", res.Data[0].ID)
	assert.Equal(t, 3, res.Total)
	assert.Equal(t, map[string]int{KindFeedback: 2, KindMention: 1}, res.Kinds)
	assert.Empty(t, res.Unavailable)

	_, res = get(t, s, lee, "?kind=feedback&kind=approval")
	assert.Equal(t, 2, res.Total)
	assert.Equal(t, []string{KindApproval}, res.Unavailable, "a chosen kind that failed is named")
}

// A queue is counted apart from what waits on the reader (#3600): one of each
// name across the sources, its entries newest first and no more than a page
// has, and only of the kinds asked for.
func TestList_QueuesAreCountedApart(t *testing.T) {
	queued := func(kind string, total int, queues ...Queue) Source {
		return From(kind, func(*http.Request, *access.User, int) (Found, error) { return Found{Total: total, Queues: queues}, nil })
	}
	s := New()
	s.Add(
		queued(KindApproval, 0,
			Queue{Name: "finance", Total: 1, Entries: []Entry{{Kind: KindApproval, ID: "apr2", Since: t0}}},
			Queue{Name: "administrators", Total: 7, Entries: []Entry{{Kind: KindApproval, ID: "apr1", Since: t0}}}),
		queued(KindAccessRequest, 0,
			Queue{Name: "administrators", Total: 2, Entries: []Entry{{Kind: KindAccessRequest, ID: "ar1", Since: t0.Add(time.Hour)}}},
			Queue{Name: "sales"}),
	)
	_, res := get(t, s, lee, "")
	assert.Zero(t, res.Total, "no number of the reader's holds a queue")
	assert.Empty(t, res.Kinds)
	assert.Empty(t, res.Data)
	require.Len(t, res.Queues, 2, "a queue that is empty is not named")
	assert.Equal(t, []any{"administrators", 9, "ar1", "finance", 1}, []any{res.Queues[0].Name, res.Queues[0].Total, res.Queues[0].Entries[0].ID, res.Queues[1].Name, res.Queues[1].Total})
	assert.Len(t, res.Queues[0].Entries, 2)

	_, res = get(t, s, lee, "?limit=1")
	assert.Len(t, res.Queues[0].Entries, 1)
	_, res = get(t, s, lee, "?kind=access_request")
	require.Len(t, res.Queues, 1)
	assert.Equal(t, 2, res.Queues[0].Total)
	rec, res := get(t, s, lee, "?kind=insight")
	assert.Equal(t, http.StatusOK, rec.Code, "a client of the last release still asks for insights")
	assert.Empty(t, res.Data)
	assert.Contains(t, rec.Body.String(), `"queues":[]`)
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
	s.Add(From(KindMention, func(_ *http.Request, u *access.User, _ int) (Found, error) {
		seen = u.Email
		return Found{}, nil
	}))
	rec, res := get(t, s, lee, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "lee@example.com", seen)
	assert.Equal(t, []Entry{}, res.Data)
	assert.Equal(t, KindMention, s.sources[0].Kind())
}

// TestAPageIsServedWithoutItsConversations: a page whose conversations cannot
// be read still lists what waits, and only the entries of the page are read.
func TestAPageIsServedWithoutItsConversations(t *testing.T) {
	s := New()
	s.Add(fixed(KindMention, Entry{Kind: KindMention, ID: "1", Since: t0, Thread: "a"}, Entry{Kind: KindMention, ID: "2", Since: t0.Add(-time.Hour), Thread: "b"}))
	asked := 0
	s.Describe(func(_ *http.Request, u *access.User, entries []Entry) error {
		asked += len(entries)
		assert.Equal(t, lee, u)
		entries[0].Conversation = map[string]string{"said": "hello"}
		return nil
	})
	_, res := get(t, s, lee, "?limit=1")
	require.Len(t, res.Data, 1)
	assert.Equal(t, 1, asked)
	assert.Equal(t, map[string]any{"said": "hello"}, res.Data[0].Conversation)
	s.Describe(func(*http.Request, *access.User, []Entry) error { return errors.New("down") })
	rec, res := get(t, s, lee, "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, res.Data, 2)
	(*Service)(nil).Describe(nil)
}
