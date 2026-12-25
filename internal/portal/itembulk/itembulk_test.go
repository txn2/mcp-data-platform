package itembulk

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const things = "/api/v1/portal/things/"

// single is the routes of one item: ann may change a and b, sees c and does not
// see anything else.
type single struct {
	mu     sync.Mutex
	served []string
}

func (s *single) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.served = append(s.served, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+string(body)))
	s.mu.Unlock()
	where := r.URL.Path + string(body)
	switch {
	case strings.Contains(where, "hidden"):
		httpjson.WriteError(w, http.StatusNotFound, "no such thing")
	case strings.Contains(where, "readonly"):
		httpjson.WriteError(w, http.StatusForbidden, "only the owner can do that")
	case strings.HasSuffix(r.URL.Path, "/shares"):
		_, _ = io.WriteString(w, `{"share":{"id":"s-1"},"outcome":"created"}`)
	default:
		_, _ = io.WriteString(w, `{}`)
	}
}

func (s *single) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(slices.Values(s.served))
}

func bulk(t *testing.T) (*Bulk, *single, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	routes := &single{}
	return New(Bulk{
		Kind: "thing", Path: things, DB: db, Routes: routes,
		Revoke: func(id string) string { return things + id + "/shares/" },
	}, undo.New(db)), routes, mock
}

func post(t *testing.T, b *Bulk, user *access.User, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, things+"bulk", strings.NewReader(body))
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	b.ServeHTTP(w, r)
	return w
}

var ann = &access.User{UserID: "ann", Email: "ann@example.com"}

func done(t *testing.T, w *httptest.ResponseRecorder) Done {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out Done
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func TestBulkRefusesWhatItCannotDo(t *testing.T) {
	many := `"` + strings.Join(numbered(bulkroute.MaxItems+1), `","`) + `"`
	for name, tc := range map[string]struct {
		body, says string
	}{
		"not JSON":              {`{`, "invalid request body"},
		"unknown action":        {`{"action":"burn","ids":["a"]}`, `unknown action \"burn\": use share, add_to_project or trash`},
		"nobody to share with":  {`{"action":"share","ids":["a"]}`, "share needs exactly one of"},
		"no project":            {`{"action":"add_to_project","ids":["a"]}`, "add_to_project needs project_ids, from 1 to 50"},
		"no items":              {`{"action":"trash","ids":[" ",""]}`, "ids names from 1 to 500 items"},
		"more items than taken": {`{"action":"trash","ids":[` + many + `]}`, "ids names from 1 to 500 items"},
	} {
		t.Run(name, func(t *testing.T) {
			b, routes, _ := bulk(t)
			w := post(t, b, ann, tc.body)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Contains(t, w.Body.String(), tc.says)
			assert.Empty(t, routes.asked(), "nothing is changed by a request that is refused")
		})
	}
	b, routes, _ := bulk(t)
	assert.Equal(t, http.StatusUnauthorized, post(t, b, nil, `{"action":"trash","ids":["a"]}`).Code)
	assert.Empty(t, routes.asked())
}

func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "i" + strings.Repeat("x", i)
	}
	return out
}

func TestTrashAsksEachItemsOwnRoute(t *testing.T) {
	b, routes, mock := bulk(t)
	out := done(t, post(t, b, ann, `{"action":"trash","ids":["a"," a ","hidden","readonly"]}`))
	assert.Equal(t, 3, out.Requested, "an id named twice is one item")
	assert.Equal(t, []string{"a"}, out.Applied)
	assert.Equal(t, []bulkroute.Skipped{{ID: "hidden", Reason: bulkroute.ReasonHidden}, {ID: "readonly", Reason: "only the owner can do that"}}, out.Skipped)
	assert.Nil(t, out.Undo, "Trash gives it back")
	assert.Equal(t, []string{"DELETE " + things + "a", "DELETE " + things + "hidden", "DELETE " + things + "readonly"}, routes.asked())
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSharingSendsNothingAndCanBeTakenBack(t *testing.T) {
	b, routes, mock := bulk(t)
	kept := &captured{}
	mock.ExpectExec("INSERT INTO undo_steps").WithArgs(sqlmock.AnyArg(), "bulk.added.thing", "a", "ann@example.com", kept, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	out := done(t, post(t, b, ann, `{"action":"share","ids":["a"],"args":{"shares":[{"shared_with_email":"bob@example.com","permission":"editor"}]}}`))
	assert.Equal(t, []string{"a"}, out.Applied)
	require.NotNil(t, out.Undo)
	require.Len(t, routes.asked(), 1)
	assert.Contains(t, routes.asked()[0], "POST "+things+"a/shares ")
	assert.Contains(t, routes.asked()[0], `"notify":false`)
	assert.Contains(t, routes.asked()[0], `"permission":"editor"`)
	var back []bulkroute.Back
	require.NoError(t, json.Unmarshal([]byte(kept.text), &back))
	assert.Equal(t, []bulkroute.Back{{ID: "a", Calls: []bulkroute.Call{{Method: http.MethodDelete, Path: things + "a/shares/s-1"}}}}, back)
}

// captured keeps the text of an argument.
type captured struct{ text string }

func (c *captured) Match(v driver.Value) bool {
	switch v := v.(type) {
	case []byte:
		c.text = string(v)
	case string:
		c.text = v
	}
	return true
}

// What was in a project before stays there when the action is taken back.
func TestAddToProjectKeepsOnlyWhatItAdded(t *testing.T) {
	b, routes, mock := bulk(t)
	mock.ExpectQuery("FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"item_id", "project_id"}).AddRow("a", "p1"))
	kept := &captured{}
	mock.ExpectExec("INSERT INTO undo_steps").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "a", sqlmock.AnyArg(), kept, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	out := done(t, post(t, b, ann, `{"action":"add_to_project","ids":["a"],"args":{"project_ids":["p1","p2"]}}`))
	assert.Equal(t, []string{"a"}, out.Applied)
	assert.Equal(t, []string{
		`POST /api/v1/portal/projects/p1/links {"item":"a","kind":"thing"}`, `POST /api/v1/portal/projects/p2/links {"item":"a","kind":"thing"}`,
	}, routes.asked())
	assert.Contains(t, kept.text, "/projects/p2/links?item=a")
	assert.NotContains(t, kept.text, "p1")
}

// Without knowing what was in the projects before there is no way back, and
// the change stands.
func TestAddToProjectWithoutTheProjectsReadHasNoUndo(t *testing.T) {
	b, _, mock := bulk(t)
	mock.ExpectQuery("FROM project_links").WillReturnError(errors.New("down"))
	out := done(t, post(t, b, ann, `{"action":"add_to_project","ids":["a"],"args":{"project_ids":["p1"]}}`))
	assert.Equal(t, []string{"a"}, out.Applied)
	assert.Nil(t, out.Undo)
}

func TestCheckShares(t *testing.T) {
	bob := ShareSpec{SharedWithEmail: "bob@example.com"}
	require.NoError(t, CheckShares([]ShareSpec{bob, {SharedWithUserID: "u"}, {SharedWithPersona: "finance"}}))
	assert.ErrorContains(t, CheckShares(make([]ShareSpec, MaxTargets+1)), "at most 50 people and personas")
	for name, all := range map[string][]ShareSpec{
		"none": nil, "one without a name": {bob, {}}, "blank": {{SharedWithEmail: "  "}},
		"two at once": {{SharedWithEmail: "bob@example.com", SharedWithPersona: "finance"}},
	} {
		assert.ErrorContains(t, CheckShares(all), "exactly one of", name)
	}
	require.NoError(t, CheckProjects([]string{"p"}))
	assert.Error(t, CheckProjects(make([]string, MaxTargets+1)))
}

func TestUnshare(t *testing.T) {
	made := bulkroute.Call{Method: http.MethodPost, Path: things + "a/shares", Body: map[string]any{"shared_with_email": "bob@example.com", "permission": "editor"}}
	back := Unshare(made, []byte(`{"share":{"id":"s/1"},"outcome":"created"}`), "/shares/")
	assert.Equal(t, []bulkroute.Call{{Method: http.MethodDelete, Path: "/shares/s%2F1"}}, back)

	back = Unshare(made, []byte(`{"share":{"id":"s1"},"outcome":"changed","was":"viewer"}`), "/shares/")
	require.Len(t, back, 1)
	sent, err := json.Marshal(back[0].Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"shared_with_email":"bob@example.com","permission":"viewer"}`, string(sent))
	body, ok := made.Body.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "editor", body["permission"], "the call that was made is not touched")

	for name, answer := range map[string]string{"nothing changed": `{"share":{"id":"s1"},"outcome":"unchanged"}`, "no share": `{}`, "not JSON": `ok`} {
		assert.Empty(t, Unshare(made, []byte(answer), "/shares/"), name)
	}
}

func TestUnshareFile(t *testing.T) {
	made := bulkroute.Call{Method: http.MethodPost, Path: "/api/v1/resources/f/shares"}
	assert.Equal(t, []bulkroute.Call{{Method: http.MethodDelete, Path: "/api/v1/resources/f/shares/s1"}},
		UnshareFile("f", made, []byte(`{"id":"s1","outcome":"created"}`)))
	assert.Equal(t, []bulkroute.Call{{Method: http.MethodPatch, Path: "/api/v1/resources/f/shares/s1", Body: map[string]string{"permission": "viewer"}}},
		UnshareFile("f", made, []byte(`{"id":"s1","outcome":"changed","was":"viewer"}`)))
	assert.Empty(t, UnshareFile("f", made, []byte(`{"id":"s1","outcome":"unchanged"}`)))
	assert.Empty(t, UnshareFile("f", made, []byte(`{"outcome":"created"}`)))
}

func TestLinksOfAnswersNoHalfList(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	cols := []string{"item_id", "project_id"}
	mock.ExpectQuery("project_links").WillReturnRows(sqlmock.NewRows(cols).AddRow("a", "p").AddRow("b", "p").RowError(1, errors.New("cut")))
	_, err = LinksOf(context.Background(), db, "thing", []string{"a", "b"}, []string{"p"})
	assert.ErrorContains(t, err, "cut")
	mock.ExpectQuery("project_links").WillReturnRows(sqlmock.NewRows(cols).AddRow(nil, "p"))
	_, err = LinksOf(context.Background(), db, "thing", []string{"a"}, []string{"p"})
	assert.Error(t, err)
}

func TestRoutesSendsProjectsElsewhere(t *testing.T) {
	says := func(what string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, what) })
	}
	get := func(h http.Handler, path string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, http.NoBody))
		return w.Body.String()
	}
	both := Routes(says("here"), says("elsewhere"))
	assert.Equal(t, "elsewhere", get(both, "/api/v1/portal/projects/p/links"))
	assert.Equal(t, "here", get(both, things+"a"))
	assert.Equal(t, "here", get(Routes(says("here"), nil), "/api/v1/portal/projects/p/links"))
}

// An item without anything to ask is one the caller cannot see.
func TestRunSkipsAnItemThatIsNotThere(t *testing.T) {
	routes := &single{}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, things+"bulk", http.NoBody)
	reasons, backs := Run(r, routes, []string{"a", "gone"}, func(id string) []bulkroute.Call {
		if id == "gone" {
			return nil
		}
		return []bulkroute.Call{{Method: http.MethodPut, Path: things + id}, {Method: http.MethodPut, Path: things + "hidden"}}
	}, func(_ string, done bulkroute.Call, _ []byte) []bulkroute.Call {
		return []bulkroute.Call{{Method: http.MethodDelete, Path: done.Path}}
	})
	assert.Equal(t, []string{bulkroute.ReasonHidden, bulkroute.ReasonHidden}, reasons, "one call that was refused leaves the item among the skipped")
	assert.Equal(t, []bulkroute.Back{{ID: "a", Calls: []bulkroute.Call{{Method: http.MethodDelete, Path: things + "a"}}}}, backs, "what was done of it can be taken back")
}
