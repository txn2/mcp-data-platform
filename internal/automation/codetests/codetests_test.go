package codetests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/testreport"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const code = `def main():
    """Adds."""
    return add(1, 2)


def add(a, b):
    """Adds two."""
    if a > 100:
        print(a)
        print(b)
    return a + b


def test_add():
    """One and two is three.

    More words.
    """
    assert.eq(add(1, 2), 3)
`

type store struct{ kept *testreport.Report }

func (store) GetByID(_ context.Context, id string) (*script.Script, error) {
	if id != "s1" {
		return nil, script.ErrNotFound
	}
	return &script.Script{ID: "s1", Name: "add", Source: code, Version: 4}, nil
}

func (s store) GetVersion(_ context.Context, _ string, v int) (*script.Version, error) {
	return &script.Version{Version: v, Source: code, Tests: s.kept}, nil
}

func serve(kept *testreport.Report, owner bool) http.Handler {
	mux := http.NewServeMux()
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{
		Scripts: store{}, Versions: store{kept}, Gate: &scriptsave.Gate{},
		SignedIn: func(*http.Request) bool { return true },
		Owned: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			if !owner {
				http.NotFound(w, r)
			}
			return r.PathValue("id"), "me@example.com", owner
		},
		Saver: func(*http.Request) scriptsave.Caller { return scriptsave.Caller{Email: "me@example.com"} },
	})
	return mux
}

func call(t *testing.T, h http.Handler, method, path, body string) (int, Results) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/portal/scripts/"+path, strings.NewReader(body)))
	var out Results
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	}
	return w.Code, out
}

func TestRun(t *testing.T) {
	status, got := call(t, serve(nil, true), "POST", "s1/tests", "")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []Test{{Name: "test_add", Text: "One and two is three.", Passed: true, Line: 14}}, got.Tests)
	assert.Equal(t, []Stretch{{3, 3, "return add(1, 2)"}, {9, 10, "print(a)"}}, got.Untested)
	assert.Equal(t, 3, got.Lines)
	assert.Equal(t, 80, got.Needed)
	assert.False(t, got.Yours)

	body, err := json.Marshal(runRequest{Source: strings.Replace(code, "2), 3", "2), 4", 1)})
	require.NoError(t, err)
	_, got = call(t, serve(nil, true), "POST", "s1/tests", string(body))
	assert.True(t, got.Yours)
	assert.Equal(t, 1, got.Failed)
	assert.NotEmpty(t, got.Tests[0].Failure)
	assert.Equal(t, 19, got.Tests[0].Line)

	status, _ = call(t, serve(nil, true), "POST", "s1/tests", `{"source":"def main("}`)
	assert.Equal(t, http.StatusBadRequest, status)
	status, _ = call(t, serve(nil, false), "POST", "s1/tests", "")
	assert.Equal(t, http.StatusNotFound, status, "only its owner runs the tests")
}

func TestSaved(t *testing.T) {
	_, got := call(t, serve(nil, false), "GET", "s1/tests", "")
	assert.False(t, got.Kept)
	assert.Equal(t, 4, got.Version)
	_, got = call(t, serve(&testreport.Report{
		Tests: []testreport.Outcome{{Name: "test_add", Passed: true}}, Passed: 1, Coverage: testreport.Coverage{Percent: 79.9},
	}, false), "GET", "s1/tests", "")
	assert.True(t, got.Kept)
	assert.Equal(t, 79, got.Percent, "never rounded up to what a save needs")
	assert.Equal(t, "One and two is three.", got.Tests[0].Text)
	status, _ := call(t, serve(nil, false), "GET", "s2/tests", "")
	assert.Equal(t, http.StatusNotFound, status)
}
