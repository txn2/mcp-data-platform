package bulkroute

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

func things(calls *atomic.Int32) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /things/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct {
			Note string `json:"note"`
		}
		_ = httpjson.DecodeBody(w, r, &in, 100)
		switch {
		case r.Header.Get("X-API-Key") != "dana" || r.Header.Get("If-Match") != "":
			httpjson.WriteError(w, http.StatusUnauthorized, "sign in")
		case r.PathValue("id") == "gone":
			httpjson.WriteError(w, http.StatusNotFound, "thing gone is Sam's secret plan")
		case r.PathValue("id") == "running":
			httpjson.WriteError(w, http.StatusConflict, "it is running")
		case r.PathValue("id") == "broken":
			w.WriteHeader(http.StatusBadGateway)
		default:
			httpjson.WriteJSON(w, http.StatusOK, in)
		}
	})
	return mux
}

var actions = map[string]Action{
	"pause": func(id string, args json.RawMessage) (Call, error) {
		var in struct {
			Note string `json:"note"`
		}
		if json.Unmarshal(args, &in) != nil || in.Note == "" {
			return Call{}, errors.New("pause needs a note")
		}
		return Call{Method: http.MethodPut, Path: "/things/" + id + "/pause", Body: in}, nil
	},
}

func post(t *testing.T, body string) (w *httptest.ResponseRecorder, calls int32) {
	t.Helper()
	var made atomic.Int32
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/things/bulk", strings.NewReader(body))
	r.Header.Set("X-API-Key", "dana")
	r.Header.Set("If-Match", "7")
	w = httptest.NewRecorder()
	Handler(things(&made), actions).ServeHTTP(w, r)
	return w, made.Load()
}

func TestEachItemIsAnsweredByItsOwnRoute(t *testing.T) {
	w, calls := post(t, `{"action":"pause","ids":["a"," b ","a","gone","running","broken",""],"args":{"note":"holiday"}}`)
	require.Equal(t, http.StatusOK, w.Code)
	var got Result
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, Result{Action: "pause", Requested: 5, Applied: []string{"a", "b"}, Skipped: []Skipped{
		{"gone", ReasonHidden}, {"running", "it is running"}, {"broken", "bad gateway"},
	}}, got)
	assert.EqualValues(t, 5, calls)
	assert.NotContains(t, w.Body.String(), "secret plan")
}

func TestARequestThatIsWrongDoesNothing(t *testing.T) {
	for body, says := range map[string]string{
		`{"action":"pause","ids":["a"]}`:                     "needs a note",
		`{"action":"drop","ids":["a"]}`:                      "use pause",
		`{"action":"pause","ids":[" "],"args":{"note":"x"}}`: "from 1 to 500",
		`{`: "invalid request body",
		`{"action":"pause","args":{"note":"x"},"ids":["` + strings.Join(numbers(MaxItems+1), `","`) + `"]}`: "from 1 to 500",
	} {
		w, calls := post(t, body)
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Body.String(), says)
		assert.Zero(t, calls)
	}
}

func numbers(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = strings.Repeat("x", i%7+1) + string(rune('a'+i%26)) + http.StatusText(200) + strings.Repeat("y", i/7)
	}
	return out
}

func TestReasonReadsEachFormOfARefusal(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{http.StatusOK, `{"detail":"no"}`, ""},
		{http.StatusNotFound, `{"detail":"asset not found"}`, ReasonHidden},
		{http.StatusGone, "", ReasonHidden},
		{http.StatusForbidden, `{"detail":"Only the owner can."}`, "Only the owner can."},
		{http.StatusForbidden, `{"error":"insufficient permissions"}`, "insufficient permissions"},
		{http.StatusConflict, `<html>`, "conflict"},
	} {
		assert.Equal(t, tc.want, Reason(tc.status, []byte(tc.body)), tc.body)
	}
}

// Ask gives each call its own answer, in the order asked, whatever finishes
// first, and leaves out what described the request for several.
func TestAskAnswersInOrder(t *testing.T) {
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-Match") != "" || r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		_, _ = w.Write([]byte(r.URL.Path))
	})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/bulk", http.NoBody)
	r.Header.Set("If-Match", `"1"`)
	r.Header.Set("Authorization", "Bearer k")
	calls := make([]Call, 40)
	for i := range calls {
		calls[i] = Call{Method: http.MethodGet, Path: "/" + strings.Repeat("a", i+1)}
	}
	for i, got := range Ask(r, routes, calls) {
		assert.Equal(t, Answer{Status: http.StatusOK, Body: []byte(calls[i].Path)}, got)
	}
}

// Calls of one lane are made one after another and in their order, so what
// takes one change at a time refuses none of them (#3373); the others run
// beside them.
func TestAskKeepsALaneInOrder(t *testing.T) {
	var mu sync.Mutex
	busy, order := false, []string{}
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/app/") {
			return
		}
		mu.Lock()
		if busy {
			mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		busy = true
		order = append(order, r.URL.Path)
		mu.Unlock()
		runtime.Gosched()
		mu.Lock()
		busy = false
		mu.Unlock()
	})
	const paths = 30
	calls, want := make([]Call, 0, 2*paths), make([]string, 0, paths)
	for i := range paths {
		path := "/app/" + strconv.Itoa(i)
		want = append(want, path)
		calls = append(calls, Call{Method: http.MethodDelete, Path: path, Lane: "app"}, Call{Method: http.MethodGet, Path: "/other"})
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/bulk", http.NoBody)
	for _, reason := range Run(r, routes, calls) {
		assert.Empty(t, reason)
	}
	assert.Equal(t, want, order)
}
