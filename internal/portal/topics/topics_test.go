package topics

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

func status(err error) int {
	if no, ok := errors.AsType[*threads.RefusedError](err); ok {
		return no.Status
	}
	return 0
}

func TestTitleAndTags(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{" Which\t slate\n", "Which slate"},
		{"a\x00b", "a b"},
		{strings.Repeat("é", 200), strings.Repeat("é", 200)},
	} {
		got, err := titled(c.in)
		require.NoError(t, err)
		assert.Equal(t, c.want, got)
	}
	for _, in := range []string{"", " \n\x07", strings.Repeat("é", 201)} {
		_, err := titled(in)
		assert.Equal(t, http.StatusBadRequest, status(err), "%q", in)
	}
	got, err := tagged([]string{" Hero ", "hero", "", "Q3\nplan"})
	require.NoError(t, err)
	assert.Equal(t, []string{"hero", "q3 plan"}, got)
	got, err = tagged(nil)
	require.NoError(t, err)
	assert.Equal(t, []string{}, got, "no tag is an empty list, never null")
	for name, in := range map[string][]string{"long": {strings.Repeat("x", 51)}, "many": strings.Split("a b c d e f g h i j k", " ")} {
		_, err = tagged(in)
		assert.Equal(t, http.StatusBadRequest, status(err), name)
	}
}

// An answer that is null is none, and one that is left out changes nothing.
func TestChange_Reads(t *testing.T) {
	for in, want := range map[string]*string{`{}`: nil, `{"answer":null}`: new(string), `{"answer":""}`: new(string)} {
		var c Change
		require.NoError(t, json.Unmarshal([]byte(in), &c), in)
		assert.Equal(t, want, c.Answer, in)
		assert.Equal(t, want == nil, c.none(), in)
	}
	for _, in := range []string{`{"title":1}`, `[]`} {
		require.Error(t, json.Unmarshal([]byte(in), new(Change)), in)
	}
}

// Whoever started a topic changes it and does not pin it, a Lead does both, and
// anybody else neither.
func TestWhoChangesATopic(t *testing.T) {
	yes, title := true, "x"
	topic := &threads.Thread{AuthorID: "u1", AuthorEmail: "Ann@example.com"}
	starter, again := &access.User{UserID: "u1"}, &access.User{UserID: "u7", Email: "ann@example.com"}
	for name, c := range map[string]struct {
		who         *access.User
		leads       bool
		pin, change int
	}{
		"starter":                 {starter, false, http.StatusForbidden, 0},
		"starter, signed in anew": {again, false, http.StatusForbidden, 0},
		"another":                 {&access.User{UserID: "u2", Email: "bob@example.com"}, false, http.StatusForbidden, http.StatusForbidden},
		"nobody by name":          {&access.User{}, false, http.StatusForbidden, http.StatusForbidden},
		"a Lead":                  {&access.User{UserID: "u2"}, true, 0, 0},
	} {
		by := callerOf(c.who, "prj_1", c.leads)
		assert.Equal(t, c.pin, status(by.may(topic, Change{Pinned: &yes})), name)
		assert.Equal(t, c.pin, status(by.may(topic, Change{Pinned: &yes, Title: &title})), name)
		for _, to := range []Change{{Title: &title}, {Closed: &yes}, {Answer: &title}, {Tags: &[]string{}}} {
			assert.Equal(t, c.change, status(by.may(topic, to)), name)
		}
	}
	assert.False(t, callerOf(&access.User{}, "prj_1", false).started(&threads.Thread{}), "nobody started a topic of nobody")
}

func TestDiffering(t *testing.T) {
	str := func(s string) *string { return &s }
	yes, no := true, false
	is := Change{Title: str("Slate"), Tags: &[]string{"hero"}, Pinned: &no, Closed: &no, Answer: str("")}
	was, now := differing(is, Change{Title: str("Slate"), Tags: &[]string{"hero"}, Pinned: &no, Closed: &no, Answer: str("")})
	assert.True(t, was.none())
	assert.True(t, now.none())
	was, now = differing(is, Change{Title: str("Rent"), Tags: &[]string{}, Pinned: &yes, Closed: &yes, Answer: str("e1")})
	assert.Equal(t, is, was)
	assert.Equal(t, Change{Title: str("Rent"), Tags: &[]string{}, Pinned: &yes, Closed: &yes, Answer: str("e1")}, now)
}

// A refusal is said in its own words; what went wrong inside is not.
func TestFailed(t *testing.T) {
	for want, err := range map[int]error{
		http.StatusNotFound: refused(http.StatusNotFound, noTopic), http.StatusBadRequest: &listquery.RefusedError{Msg: "no such filter"},
		http.StatusConflict: threads.ErrTopicClosed, http.StatusInternalServerError: errors.New("password=hunter2"),
	} {
		rec := httptest.NewRecorder()
		failed(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", http.NoBody), "the topics could not be read"+tryAgain, err)
		assert.Equal(t, want, rec.Code)
		assert.NotContains(t, rec.Body.String(), "hunter2")
	}
}
